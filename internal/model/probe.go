package model

import "time"

// 检测 page (API.Probe*): what an exit looks like from the outside (IP
// 纯净度) and which services it unlocks (解锁检测). Every probe runs on
// demand only; results are snapshots the UI reads from ProbeState.

// ProbeDirect is the ProbeTarget of the direct connection (no node).
const ProbeDirect = "DIRECT"

// IP kinds beyond IPKindDatacenter / IPKindResidential / IPKindUnknown
// (checks.go).
const (
	IPKindMobile = "mobile" // a cellular carrier, as an online source reports it
	// IPKindISP is a network operator's address: the organisation name
	// says who runs it, not that the line is a home connection.
	IPKindISP = "isp"
	// IPKindConflict: the evidence says both datacenter and one of
	// mobile, residential or ISP.
	IPKindConflict = "conflict"
)

// Sources of the 出口 IP check (SourceFact.Source). The values are the
// displayed names.
const (
	SourceCloudflare  = "Cloudflare"
	SourceIpify       = "ipify"
	SourceIPQuery     = "IPQuery"
	SourceIPPure      = "IPPure"
	SourceCloudflare4 = "Cloudflare IPv4" // dual-stack test
	SourceCloudflare6 = "Cloudflare IPv6"
	SourceRegistry    = "RDAP"
	SourceRIPEstat    = "RIPEstat"
	SourcePTR         = "PTR"
)

// Source statuses (SourceFact.Status, Registry.*Status, ProbeList.Error).
const (
	SourcePending  = "pending"
	SourceOK       = "ok"
	SourceTimeout  = "timeout"
	SourceLimited  = "limited"  // HTTP 429
	SourceRefused  = "refused"  // HTTP 401 / 403
	SourceInvalid  = "invalid"  // empty body, HTML, broken JSON, no valid public address
	SourceFailed   = "failed"   // any other network error or HTTP status
	SourceCanceled = "canceled" // the run was stopped before the source answered
	SourceOff      = "off"      // the user turned the source off
	SourceSkipped  = "skipped"  // not applicable this run, e.g. no address to ask about
	SourceMismatch = "mismatch" // the returned block does not contain the queried address: rejected
	SourcePaused   = "paused"   // failed repeatedly, not asked until RetryAt
)

// Whether the evidence agrees on the country of an address
// (ExitAddress.Region).
const (
	RegionMatch   = "match"   // at least two pieces of evidence, all the same
	RegionDiffer  = "differ"  // at least two, not all the same
	RegionUnknown = "unknown" // fewer than two
)

// Weak clues found in PTR and organisation names (ExitAddress.Hints).
// They are shown as such and never change the Kind.
const (
	HintEducation = "education"
	HintSatellite = "satellite"
	HintStatic    = "static"
	HintDynamic   = "dynamic"
)

// Native-IP verdicts (IPReport.Native): is the address used where its
// block is registered, or announced somewhere else (广播 IP)?
const (
	NativeYes       = "native"
	NativeBroadcast = "broadcast"
	NativeUnknown   = ""
)

// RiskInfo is what a free online IP-reputation source said about an
// address. Source names the site ("ip-api.com", "ippure.com"); a field
// is only meaningful when the source reports it (Has*).
type RiskInfo struct {
	Source string
	// ip-api.com flags
	HasFlags               bool
	Proxy, Hosting, Mobile bool
	// ippure.com: fraud score 0-100 (higher = riskier), residential and
	// broadcast verdicts
	HasScore      bool
	Score         int
	Residential   bool
	Broadcast     bool
	HasBroadcast  bool
	RegionOfBlock string // ISO country the block is registered in, when told
}

// SourceFact is what one source said in this run, as it said it. A nil
// pointer means the source did not give the field (or gave an invalid
// value): it is unknown, never "no" or 0.
type SourceFact struct {
	Source  string // Source*
	Status  string // Source* status
	Detail  string // more about a status other than SourceOK; "" when there is nothing to add
	IP      string // the address the source actually saw, normalised; "" when it gave none
	Country string // ISO country the source gave, "" when it gave none
	Colo    string // Cloudflare only, "" otherwise
	// The fine-grained location the source gave, shown only under its own
	// name; each is "" when not given.
	City, Subdivision, Postal, TimeZone string
	Timing                              *Timing // nil when the request was not timed
	Millis                              int     // duration of this run's request, 0 = no request was made
	// Successes and total of the last (at most 20) real requests to this
	// source since the program started; RecentTotal 0 = none yet.
	RecentOK, RecentTotal int
	RetryAt               time.Time // when it will be tried again; zero unless limited or paused
	Score                 *int      // 0–100, higher is riskier; scales differ between sources, never combine them
	// Flags as the source reports them; nil = not reported.
	Datacenter, Residential, Mobile, VPN, Proxy, Tor, Broadcast *bool
}

// ExitAddress is one address observed in this run and the conclusions
// about it.
type ExitAddress struct {
	IP     string
	SeenBy []string // the sources that saw this address
	// Local holds only what the local databases say; online sources never
	// fill it. Fields the databases do not know stay empty.
	Local     EndpointInfo
	Place     *Place   // the location to show, nil when unknown
	PlaceFrom string   // where Place comes from: SourceCloudflare or "GeoIP"; "" when Place is nil
	Kind      string   // IPKind*; IPKindUnknown when there is no positive evidence
	KindFrom  []string // the sources backing Kind ("ASN" for the local guess); empty when unknown
	Region    string   // RegionMatch, RegionDiffer or RegionUnknown
	Hints     []string // weak clues, Hint*
	Lists     []ListHit
	// ListsChecked are the IDs of the lists the address was actually
	// compared with (not expired, covering its address family). Empty =
	// none was, so an empty Lists says nothing.
	ListsChecked []string
	Registry     *Registry // nil = not queried
}

// Timing is the breakdown of one HTTPS request, in milliseconds. A part
// that was not measured is 0.
type Timing struct {
	ViaNode          bool // through a node: Setup covers reaching the node, the target's TCP and TLS, inseparably
	TCP, TLS         int  // direct requests only
	Setup, FirstByte int
	Total            int
}

// ListHit is a network list that contains the address.
type ListHit struct {
	List   string   // ProbeList.ID
	Prefix string   // the matching block, "" when the match is not by prefix
	Tags   []string // service, region or SBL number; empty when the list gives none
}

// Registry is what the registry, routing and reverse DNS say about an
// address. Empty fields mean "not given" (or the query did not succeed,
// see the statuses); nothing is inferred to fill them.
type Registry struct {
	// Source* statuses. RoutingStatus is of the prefix and its origins,
	// RPKIStatus of the validation of the origins.
	RDAPStatus, RoutingStatus, RPKIStatus, PTRStatus string
	// When the registry and the routing were really asked: before this run
	// when the answer came from the cache; zero when never answered.
	RDAPAt, RoutingAt      time.Time
	RIR, Name, Handle, Org string
	Country                string // the registered country, often missing; not evidence of location
	Range                  string
	Registered, Updated    time.Time // zero when not given
	Prefix                 string    // announced prefix
	Origins                []Origin  // each origin ASN validated on its own
	PTR                    []string
}

// Origin is one ASN announcing the prefix.
type Origin struct {
	ASN string
	// RPKI is "valid", "invalid_asn", "invalid_length", "unknown" (no
	// authorisation record) or "" (the validation was not obtained).
	RPKI string
}

// IPReport is the IP 纯净度 result of one exit.
type IPReport struct {
	Target  string // node name or ProbeDirect
	Running bool
	Error   string // set only when no source gave an address
	// LastKnown is set only when this run got no address and the exit
	// cache holds one; it carries local evidence only.
	LastKnown    *ExitAddress
	LastKnownAt  time.Time     // zero when LastKnown is nil
	GeoAt, ASNAt time.Time     // age of the local databases, zero = not installed
	Addresses    []ExitAddress // the first one is the primary address; empty when none was obtained
	Sources      []SourceFact  // what each source said in this run
	SameExit     []string      // other nodes checked since the program started with the same primary address
	// DirectSame says whether the primary address equals the direct one;
	// nil = the direct connection has not been checked in this network (a
	// network change or a wake clears it), or this is the direct connection.
	DirectSame     *bool
	PathNote       string // locate.Analyze's remark about the path, "" when there is none
	Valid, Planned int    // completeness: pieces of evidence obtained / planned; Planned 0 = not shown

	// The single-address fields below describe the primary address.
	IP        string
	Place     *Place // where the address is seen from (Cloudflare trace loc + colo, else the local database)
	ASN       string // "AS13335"
	Org       string // organisation (short name)
	Kind      string // IPKind*
	Native    string // NativeYes, NativeBroadcast or NativeUnknown
	NativeWhy string // the comparison the verdict rests on, translated
	Colo      string // Cloudflare colo that answered
	DBCountry string // the local database's country for the IP ("" when unknown)
	Risk      []RiskInfo
	RiskError string // why the online sources could not be read, "" when they were not asked or answered
	// SourceNames holds the names of the sources consulted, in order.
	SourceNames []string
	CheckedAt   time.Time
}

// Unlock statuses (UnlockResult.Status).
const (
	UnlockPending = "pending" // not checked yet / running
	UnlockYes     = "yes"     // 可用
	UnlockNo      = "no"      // 不可用
	UnlockPartial = "partial" // Netflix: 仅自制剧
	UnlockError   = "error"   // the check itself failed (timeout…)
	// Only for 更多服务 (ProbeState.Reach), which asks no more than
	// whether a service can be reached.
	UnlockReachable = "reachable" // 可达
	UnlockChallenge = "challenge" // 需要验证
)

// UnlockResult is one service's verdict through an exit.
type UnlockResult struct {
	Service string // "Netflix", "ChatGPT"…
	Status  string // UnlockYes…
	Region  string // ISO country the service places the exit in, "" when it did not say
	Note    string // short explanation, translated
	Millis  int    // how long the check took, 0 when it did not run
}

// UnlockReport is the 解锁检测 result of one exit.
type UnlockReport struct {
	Target    string
	Running   bool
	Done      int // results in
	Results   []UnlockResult
	Error     string
	CheckedAt time.Time
}

// ProbeState is everything the 检测 page reads (API.Probe, TopicProbe).
type ProbeState struct {
	IP        map[string]IPReport        // by target
	Unlock    map[string]UnlockReport    // by target
	Run       ProbeRun                   // the ProbeAll or ProbeStability in progress
	Stability map[string]StabilityReport // by target; no entry = not run
	Reach     map[string]UnlockReport    // 更多服务, by target; no entry = not run
}

// ProbeRun is the current run. Running false = nothing is running.
type ProbeRun struct {
	Target  string // node name or ProbeDirect
	Running bool
}

// StabilityReport is the three-round re-test of one exit.
type StabilityReport struct {
	Target    string
	Running   bool
	Error     string
	Samples   []StabilitySample // one per round, failed rounds included
	CheckedAt time.Time         // zero until there is a result
}

// StabilitySample is one round.
type StabilitySample struct {
	At     time.Time
	OK     bool     // false = the round failed; it does not count as a change of address
	IPs    []string // addresses seen, empty when the round failed
	Millis int
}

// ProbeList is the state of one network list (API.ProbeLists).
type ProbeList struct {
	ID, Group                  string // Group: "network" (clouds, CDN, Tor), "relay" (Apple), "drop" (Spamhaus)
	Enabled, Updating, Expired bool
	Entries                    int       // 0 = no usable copy
	Size                       int64     // bytes on disk
	PublishedAt, UpdatedAt     time.Time // zero when unknown / never downloaded
	Error                      string    // Source* status of the last failed update, "" when it did not fail
	Copyright                  string    // the publisher's notice, "" when the list carries none
}

// ProbeHistory sums up the history of one exit (API.ProbeHistory). It
// holds no addresses.
type ProbeHistory struct {
	Enabled        bool // recording is on; records may exist even when it is off
	Samples, Valid int
	// DistinctIPv4 and DistinctIPv6 count the addresses seen. An exit with
	// one of each has not changed: a check records the primary address only,
	// which can be of either family.
	DistinctIPv4, DistinctIPv6 int
	// Changes are counted within one address family, and the type's only
	// between records whose type was judged from the same sources, those on
	// this machine included.
	IPChanges, ASNChanges, KindChanges int
	// Networks is how many network environments the records of the direct
	// connection come from (changes are only counted within one); 0 for a
	// node.
	Networks    int
	First, Last time.Time      // zero when there are no samples
	Recent      []HistoryPoint // at most 20, newest first
}

// HistoryPoint is one recorded check.
type HistoryPoint struct {
	At   time.Time
	OK   bool
	Addr int // the same address gets the same number, from 1; 0 = none. The address itself is not kept
	// Family is the address's, 4 or 6; 0 = none.
	Family int
	// ASN, Country and Kind are "" when unknown.
	ASN, Country, Kind string
	IPPure, IPQuery    *int // scores, nil = not obtained
}
