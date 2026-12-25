// Package profile stores subscriptions and overrides, downloads
// subscriptions, and composes the runtime config handed to Mihomo.
//
// Exported signatures are a stable contract; bodies live in the other files
// of this package. See docs/advanced.md §0 for the composition order.
//
// On-disk layout under Store.Dir (created 0700, files 0600):
//
//	profiles.json            index: []model.Subscription without runtime flags
//	profiles/<id>.yaml       latest downloaded/imported content (raw)
//	profiles/<id>.aggregate.json  model.AggregateSpec of an aggregate subscription (aggregate.go)
//	overrides.json           []model.Override, the ordered override list (overrides.go)
//	overrides/*.yaml         the former single texts, migrated into overrides.json on first open
//	custom-rules.json        []model.CustomRule
//	manual-nodes.json        []model.ManualNode
//	proxy-chains.json        []model.ProxyChain (chains.go)
//	aggregate-templates.json []model.AggregateTemplate, the user's aggregate templates
package profile

import (
	"context"
	"net/http"
	"time"

	"lanflow/internal/model"
)

// Store persists subscriptions, overrides and custom rules. All methods are
// safe for concurrent use. Writes are atomic (temp file + rename).
type Store struct{ s *store }

// Open opens (creating if needed) a store rooted at dir.
func Open(dir string) (*Store, error) { s, err := openStore(dir); return &Store{s}, err }

func (s *Store) Dir() string                              { return s.s.dir }
func (s *Store) List() []model.Subscription               { return s.s.list() }
func (s *Store) Get(id string) (model.Subscription, bool) { return s.s.get(id) }
func (s *Store) Current() (model.Subscription, bool)      { return s.s.current() }
func (s *Store) SetCurrent(id string) error               { return s.s.setCurrent(id) }

// Put inserts or updates the index entry (by ID; empty ID assigns a new one) and returns it.
func (s *Store) Put(sub model.Subscription) (model.Subscription, error) { return s.s.put(sub) }

// Update atomically reads the subscription id, applies fn under the store write
// lock, and persists it so concurrent updates never clobber each other.
func (s *Store) Update(id string, fn func(*model.Subscription)) (model.Subscription, error) {
	return s.s.update(id, fn)
}

// Delete removes the subscription, its content and its override.
func (s *Store) Delete(id string) error { return s.s.delete(id) }

// Content returns the stored raw YAML of a subscription.
func (s *Store) Content(id string) ([]byte, error) { return s.s.content(id) }

// SetContent stores raw YAML for a subscription.
func (s *Store) SetContent(id string, data []byte) error { return s.s.setContent(id, data) }

// Override returns the override text for key ("global" or a subscription ID), "" if none.
func (s *Store) Override(key string) string { return s.s.override(key) }

// SetOverride stores the type and text of an override ("" text deletes it).
// An empty typ means model.OverrideYAML.
func (s *Store) SetOverride(key, typ, text string) error { return s.s.setOverride(key, typ, text) }

// CustomRules returns the custom rules in order.
func (s *Store) CustomRules() []model.CustomRule { return s.s.customRules() }

// SetCustomRules replaces the custom rules (IDs assigned to empty ones).
func (s *Store) SetCustomRules(r []model.CustomRule) ([]model.CustomRule, error) {
	return s.s.setCustomRules(r)
}

// ManualNodes returns the user-defined proxy nodes in order.
func (s *Store) ManualNodes() []model.ManualNode { return s.s.manualNodesList() }

// SetManualNodes replaces the user-defined proxy nodes (IDs assigned to empty ones).
func (s *Store) SetManualNodes(nodes []model.ManualNode) ([]model.ManualNode, error) {
	return s.s.setManualNodes(nodes)
}

// AggregateSpec returns how the aggregate subscription id is built.
func (s *Store) AggregateSpec(id string) (model.AggregateSpec, bool) { return s.s.aggregateSpec(id) }

// AggregateTemplates returns the user's aggregate templates (我的模板).
func (s *Store) AggregateTemplates() ([]model.AggregateTemplate, error) {
	return s.s.aggregateTemplates()
}

// SetAggregateTemplates replaces the user's aggregate templates.
func (s *Store) SetAggregateTemplates(list []model.AggregateTemplate) error {
	return s.s.setAggregateTemplates(list)
}

// SetAggregateSpec stores how the aggregate subscription id is built.
func (s *Store) SetAggregateSpec(id string, spec model.AggregateSpec) error {
	return s.s.setAggregateSpec(id, spec)
}

// ProxyChains returns the user-defined proxy chains in order.
func (s *Store) ProxyChains() []model.ProxyChain { return s.s.proxyChainsList() }

// SetProxyChains replaces the proxy chains (IDs assigned to empty ones).
func (s *Store) SetProxyChains(chains []model.ProxyChain) ([]model.ProxyChain, error) {
	return s.s.setProxyChains(chains)
}

// ---- data bundle (bundle.go) ----

// BundleItems exports the data items of the data bundle.
func (s *Store) BundleItems(includeContent bool) ([]BundleItem, error) {
	return s.bundleItems(includeContent)
}

// ApplyBundleItem writes a data item; newID != "" stores it as a copy.
func (s *Store) ApplyBundleItem(it BundleItem, newID string) error {
	return s.applyBundleItem(it, newID)
}

// DeleteBundleItem removes a data item.
func (s *Store) DeleteBundleItem(kind, id string) error { return s.deleteBundleItem(kind, id) }

// SetSubscriptionUpdatedAt moves a subscription's UpdatedAt forward to t
// (never back): the time content written from the data bundle was saved.
func (s *Store) SetSubscriptionUpdatedAt(id string, t time.Time) error {
	return s.setSubscriptionUpdatedAt(id, t)
}

// ---- download ----

// Fetched is a downloaded subscription.
type Fetched struct {
	Data           []byte
	Name           string // from Content-Disposition (filename / filename*), "" if absent
	Upload         int64  // subscription-userinfo
	Download       int64
	Total          int64
	Expire         time.Time
	HasUserInfo    bool   // true when Subscription-Userinfo response header was present
	UpdateInterval int    // profile-update-interval header, hours; 0 if absent
	HomePage       string // profile-web-page-url header, "" if absent
	ETag           string // ETag response header, "" if absent
	LastModified   string // Last-Modified response header, "" if absent
	NotModified    bool   // true on HTTP 304 Not Modified (Data is nil)
}

// FetchOptions customizes a conditional subscription download.
type FetchOptions struct {
	UserAgent    string
	ETag         string // sent as If-None-Match when non-empty
	LastModified string // sent as If-Modified-Since when non-empty
}

// Fetch downloads url with userAgent (netx.UserAgent if empty) using client
// (netx.Direct or netx.ViaPort), checks the result parses as Clash/Mihomo
// YAML with at least one of proxies / proxy-providers, and returns it.
// Errors are user-facing Chinese: HTTP status, timeout, "不是 Clash/Mihomo 格式的订阅".
func Fetch(ctx context.Context, client *http.Client, url, userAgent string) (Fetched, error) {
	return fetch(ctx, client, url, userAgent)
}

// FetchConditional downloads url with conditional request headers (ETag /
// Last-Modified). On HTTP 304 Not Modified it returns Fetched{NotModified: true}
// (plus any updated response headers) without validating a body; on HTTP 200
// it validates YAML like Fetch.
func FetchConditional(ctx context.Context, client *http.Client, url string, opts FetchOptions) (Fetched, error) {
	return fetchConditional(ctx, client, url, opts)
}

// FetchRaw downloads url like Fetch but accepts any body: the sources
// of an aggregate subscription may be share links (BuildAggregate).
func FetchRaw(ctx context.Context, client *http.Client, url, userAgent string) (Fetched, error) {
	return download(ctx, client, url, userAgent)
}

// CheckYAML verifies data is a Clash/Mihomo profile (YAML map with proxies or proxy-providers).
func CheckYAML(data []byte) error { return checkYAML(data) }

// ---- composition ----

// Managed are the fields Lanflow always controls (applied last).
type Managed struct {
	MixedPort int
	AllowLAN  bool
	Mode      model.Mode
	LogLevel  string
	TUN       bool
	TUNStack  string // "mixed" | "system" | "gvisor" | "mips"
	ProbePort int    // 0 = no probe listener; else adds listener "lanflow-probe" (http, 127.0.0.1) bound to hidden select group "LANFLOW-PROBE" containing every proxy
	IPv6      bool
}

// Input is everything Compose needs.
type Input struct {
	Subscription []byte // raw subscription YAML
	// SubName is the subscription's name, handed to script overrides as
	// profileName ("" when there is none).
	SubName string
	// ScriptLog, when not nil, receives what a script override prints: the
	// layer's name and one line per console call (nil discards it, as tests
	// and previews do).
	ScriptLog      func(layer, line string)
	SubOverride    string
	GlobalOverride string
	// Overrides are the override-list layers (Layers), applied in order
	// after SubOverride and GlobalOverride, each attributed by its Name.
	Overrides   []Layer
	CustomRules []model.CustomRule
	ManualNodes []model.ManualNode
	// LockedNodes are the IDs of the ManualNodes with a credential that
	// cannot be read (locked.go): they refuse every connection.
	LockedNodes map[string]bool
	// ProxyChains are composed after the manual nodes and before the
	// custom rules, which may target a chain (chains.go).
	ProxyChains []model.ProxyChain
	DNS         model.DNSSettings     // applied when DNS.TakeOver; when TUN is on and the result has no dns section, a default fake-ip DNS is added
	Sniffer     model.SnifferSettings // Enable always applied; full section when TakeOver
	Geo         model.GeoSettings     // geox-url, geodata-mode, geo-auto-update, geo-update-interval
	Managed     Managed
	Coexist     Coexist // a VPN (aTrust) running beside Lanflow; zero = none
	// Tailscale is the Tailscale 兼容 layer (tailscale.go); zero = none.
	Tailscale Tailscale
	// Advanced are the 高级 options (model/advanced.go), written in the
	// Lanflow layer only where set; see advanced.go.
	Advanced model.AdvancedSettings
	// Capture is the HTTPS 选择性解密 layer (capture.go); zero = none.
	Capture Capture
	// SkipLines omits per-line layer attribution (Output.Lines) and encodes
	// the YAML in one pass, used by core start/reload where Lines are unused.
	SkipLines bool
}

// Output is a composed runtime config.
type Output struct {
	YAML   []byte
	Lines  []model.RuntimeLine // the YAML annotated by source layer (see model.RuntimeLine)
	Groups []string            // proxy-group names in order (for rule targets)
	// Warnings lists what composition removed on its own, e.g. a
	// subscription's references to the decrypting outbound (capture.go).
	Warnings []string
	// CustomIndex is the position of each Input.CustomRules entry in the
	// final rules (what the core reports as the rule's index), -1 for one
	// that is not there. Other layers put rules in front of the custom ones,
	// so their number says nothing about where they are.
	CustomIndex []int
	// ChainNotes are the chain warnings (also in Warnings, in Chinese)
	// for the interface to translate.
	ChainNotes []ChainNote
}

// Compose merges, in order: subscription → SubOverride → GlobalOverride →
// Lanflow settings (DNS/sniffer/geo when taken over, custom rules prepended
// to rules) → Managed fields. It strips external-controller*, secret and
// external-ui from the subscription (the controller is passed on the
// command line). It returns an error (Chinese, with the override layer and
// line when possible) for invalid override YAML or a custom rule whose
// target group does not exist.
func Compose(in Input) (Output, error) { return compose(in) }

// ApplyOverride merges override YAML text into base YAML and returns the result.
// Semantics (the common Clash override syntax): `key: v` replaces; `+key: [..]` prepends
// to a list; `key+: [..]` appends to a list; nested maps merge recursively;
// `key!: v` replaces a map without merging. Comments in override are ignored.
func ApplyOverride(base []byte, override string) ([]byte, error) {
	return applyOverride(base, override)
}

// ApplyOverrides merges multiple override YAML texts into base in one parse
// and one encode pass, skipping empty or invalid overrides when bestEffort.
func ApplyOverrides(base []byte, overrides []string) []byte {
	return applyOverridesBestEffort(base, overrides)
}

// Diff returns a line diff between two texts (for override preview).
func Diff(a, b []byte) []model.DiffLine { return diff(a, b) }
