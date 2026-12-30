package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysproxy"
	"lanflow/internal/profile"
)

const (
	settingsFile    = "settings.json"
	markerFile      = "sysproxy-set" // exists while Lanflow has the system proxy pointed at itself
	settingsAuthAAD = "local-store/v1/settings/advanced/authentication"
)

const geoBase = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/"

// DefaultSettings returns the settings of a fresh installation: what a
// lanflow.yaml that leaves a setting out loads for it (rpc checks what an
// agent's ApplyConfigFile would change with it).
func DefaultSettings() model.Settings { return defaultSettings() }

// defaultSettings returns the settings of a fresh installation.
func defaultSettings() model.Settings {
	return model.Settings{
		CloseToTray: true,
		Appearance:  "system",
		Language:    "zh",

		MixedPort:       7890,
		Bypass:          append([]string(nil), sysproxy.DefaultBypass...),
		TUNStack:        "mixed",
		TUNSetDNS:       true,
		ATrustCompat:    false,
		TailscaleCompat: true,
		ProbeExits:      true,
		Mode:            model.ModeRule,

		GlobalShortcut: "CmdOrCtrl+Shift+S",
		TraySpeed:      model.TraySpeedBoth,

		LogLevel:      "info",
		CoreChannel:   model.CoreChannelStable,
		CoreAutoCheck: true,

		DelayURL:       defaultDelayURL,
		DelayTimeoutMs: int(defaultDelayTimeout / time.Millisecond),
		// unified-delay on: without it Mihomo's delay counts the TCP, proxy
		// and TLS handshakes too, about twice what other Clash clients show.
		// tcp-concurrent on: races resolved IPs in parallel to cut handshake latency.
		Advanced: model.AdvancedSettings{UnifiedDelay: true, TCPConcurrent: true},

		DNS: model.DNSSettings{
			EnhancedMode:          "fake-ip",
			Nameserver:            []string{"https://doh.pub/dns-query", "https://dns.alidns.com/dns-query"},
			ProxyServerNameserver: []string{"https://doh.pub/dns-query"},
			DirectNameserver:      []string{"system"},
			Policy:                []model.KV{{Key: "geosite:geolocation-!cn", Value: "https://1.1.1.1/dns-query"}},
			FakeIPFilter:          append([]string(nil), profile.DefaultFakeIPFilter...),
			UseSystemHosts:        true,
		},
		Sniffer: model.SnifferSettings{
			Enable: true, HTTP: true, TLS: true, QUIC: true,
			HTTPPorts: "80, 8080-8880", TLSPorts: "443, 8443", QUICPorts: "443, 8443",
			OverrideDestination: true,
			SkipDomain:          append([]string(nil), profile.DefaultSnifferSkipDomains...),
		},
		Geo: model.GeoSettings{
			GeoIP:         geoBase + "geoip.dat",
			GeoSite:       geoBase + "geosite.dat",
			MMDB:          geoBase + "geoip.metadb",
			ASN:           geoBase + "GeoLite2-ASN.mmdb",
			Mode:          "db",
			IntervalHours: 24,
		},
		Sites: []model.Site{
			{Name: "Google", URL: "https://www.google.com"},
			{Name: "YouTube", URL: "https://www.youtube.com"},
			{Name: "GitHub", URL: "https://github.com"},
			{Name: "OpenAI", URL: "https://api.openai.com"},
			{Name: "Cloudflare", URL: "https://www.cloudflare.com"},
			{Name: "Apple", URL: "https://www.apple.com"},
			{Name: "百度", URL: "https://www.baidu.com"},
		},
		Android: model.AndroidSettings{
			AppProxyMode: model.AndroidAppProxyAll,
			NotifySpeed:  true,
			BatteryMode:  model.AndroidBatteryBalanced,
		},
		// all on; nothing is downloaded or recorded before the first check
		Probe: model.ProbeSettings{IPQuery: true, IPPure: true, Registry: true, DualStack: true,
			NetworkLists: true, AppleRelay: true, SpamhausDROP: true, MoreServices: true, History: true},
	}
}

// loadSettings reads settings.json from dir on top of the defaults, so
// fields missing from an older file keep their default values. A missing
// file yields the defaults; a corrupt file yields the defaults and an error.
func loadSettings(dir string) (model.Settings, error) {
	return loadSettingsWithVault(dir, nil)
}

// loadSettingsWithVault reads settings.json from dir and transparently opens
// any vault-sealed Advanced.Authentication entries when vault is non-nil.
func loadSettingsWithVault(dir string, vault *profile.Vault) (model.Settings, error) {
	s, _, err := readSettings(dir, vault)
	return s, err
}

// readSettings is loadSettingsWithVault that also returns the entries of
// Advanced.Authentication vault does not open, as they are on the disk:
// they are not in the settings, and every save has to keep them
// (vaultlock.go).
func readSettings(dir string, vault *profile.Vault) (model.Settings, []profile.Stored, error) {
	s := defaultSettings()
	data, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		if os.IsNotExist(err) {
			if u, ok := loadUIStateFile(dir); ok {
				s.UI = u
			}
			return s, nil, nil
		}
		return s, nil, fmt.Errorf(i18n.T("读取设置失败：%v"), err)
	}
	disk := diskSettings{Settings: s, Advanced: diskAdvanced{AdvancedSettings: s.Advanced}}
	if err := json.Unmarshal(data, &disk); err != nil {
		return defaultSettings(), nil, fmt.Errorf(i18n.T("设置文件损坏，已使用默认设置：%v"), err)
	}
	s, s.Advanced = disk.Settings, disk.Advanced.AdvancedSettings
	opened, sealed, authErr := openSettingsAuth(disk.Advanced.Authentication, vault)
	s.Advanced.Authentication = opened
	if u, ok := loadUIStateFile(dir); ok {
		s.UI = u
	}
	s = normalizeSettings(s)
	if authErr != nil {
		return s, sealed, fmt.Errorf(strings.Replace(i18n.T("读取设置失败：%v"), "%v", "%w", 1), authErr)
	}
	return s, nil, nil
}

// diskSettings is settings.json: model.Settings with the proxy
// authentication as it is stored.
type diskSettings struct {
	model.Settings
	Advanced diskAdvanced
}

type diskAdvanced struct {
	model.AdvancedSettings
	Authentication []profile.Stored `json:"authentication,omitempty"`
}

// openSettingsAuth opens the authentication entries read from the disk.
// Those vault does not open are returned apart, with the first error.
func openSettingsAuth(disk []profile.Stored, vault *profile.Vault) (opened []string, sealed []profile.Stored, firstErr error) {
	for _, entry := range disk {
		plain, err := vault.OpenString(settingsAuthAAD, entry)
		if err != nil {
			sealed = append(sealed, entry)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		opened = append(opened, plain)
	}
	return opened, sealed, firstErr
}

// normalizeSettings fills invalid values with defaults.
func normalizeSettings(s model.Settings) model.Settings {
	d := defaultSettings()
	if s.MixedPort <= 0 || s.MixedPort > 65535 {
		s.MixedPort = d.MixedPort
	}
	switch s.Mode {
	case model.ModeRule, model.ModeGlobal, model.ModeDirect:
	default:
		s.Mode = d.Mode
	}
	switch s.LogLevel {
	case "debug", "info", "warning", "error", "silent":
	default:
		s.LogLevel = d.LogLevel
	}
	switch s.TraySpeed {
	case model.TraySpeedBoth, model.TraySpeedDown, model.TraySpeedOff:
	default: // settings from before TraySpeed
		s.TraySpeed = model.TraySpeedBoth
		if s.HideTraySpeed {
			s.TraySpeed = model.TraySpeedOff
		}
	}
	s.HideTraySpeed = s.TraySpeed == model.TraySpeedOff
	switch s.CloseWindow {
	case model.CloseHides, model.CloseQuits:
	default: // not chosen; 退出 was, in settings from before CloseWindow
		s.CloseWindow = ""
		if !s.CloseToTray {
			s.CloseWindow = model.CloseQuits
		}
	}
	s.CloseToTray = s.CloseWindow != model.CloseQuits
	switch s.TUNStack {
	case "mixed", "system", "gvisor", "mips":
	default:
		s.TUNStack = d.TUNStack
	}
	switch s.CoreChannel {
	case model.CoreChannelStable, model.CoreChannelAlpha:
	default:
		s.CoreChannel = d.CoreChannel
	}
	if s.Geo.Mode != "db" && s.Geo.Mode != "dat" {
		s.Geo.Mode = d.Geo.Mode
	}
	if s.Geo.IntervalHours <= 0 {
		s.Geo.IntervalHours = d.Geo.IntervalHours
	}
	if s.Geo.GeoIP == "" {
		s.Geo.GeoIP = d.Geo.GeoIP
	}
	if s.Geo.GeoSite == "" {
		s.Geo.GeoSite = d.Geo.GeoSite
	}
	if s.Geo.MMDB == "" {
		s.Geo.MMDB = d.Geo.MMDB
	}
	if s.Geo.ASN == "" {
		s.Geo.ASN = d.Geo.ASN
	}
	if s.DNS.EnhancedMode != "fake-ip" && s.DNS.EnhancedMode != "redir-host" {
		s.DNS.EnhancedMode = d.DNS.EnhancedMode
	}
	if !validDelayURL(s.DelayURL) {
		s.DelayURL = d.DelayURL
	}
	if !validDelayTimeout(s.DelayTimeoutMs) {
		s.DelayTimeoutMs = d.DelayTimeoutMs
	}
	if s.Appearance == "" {
		s.Appearance = d.Appearance
	}
	if s.Language == "" {
		s.Language = d.Language
	}
	s.Advanced = normalizeAdvanced(s.Advanced, s.MixedPort)
	s.Tailscale = cleanTailscaleConfig(s.Tailscale)
	s.TailscaleBuiltin, _ = CheckTailscaleBuiltin(s.TailscaleBuiltin)
	s.Android = normalizeAndroidSettings(s.Android)
	return s
}

func normalizeAndroidSettings(a model.AndroidSettings) model.AndroidSettings {
	switch a.AppProxyMode {
	case model.AndroidAppProxyAll, model.AndroidAppProxyAllowlist, model.AndroidAppProxyBlocklist:
	default:
		a.AppProxyMode = model.AndroidAppProxyAll
	}
	switch a.BatteryMode {
	case model.AndroidBatteryBalanced, model.AndroidBatteryPerformance, model.AndroidBatteryPowerSaver:
	default:
		a.BatteryMode = model.AndroidBatteryBalanced
	}
	if len(a.AppProxyPackages) > 0 {
		seen := make(map[string]bool, len(a.AppProxyPackages))
		cleaned := make([]string, 0, len(a.AppProxyPackages))
		for _, pkg := range a.AppProxyPackages {
			pkg = strings.TrimSpace(pkg)
			if pkg == "" || seen[pkg] {
				continue
			}
			seen[pkg] = true
			cleaned = append(cleaned, pkg)
		}
		a.AppProxyPackages = cleaned
	}
	return a
}

// saveSettings writes settings.json atomically with mode 0600.
func saveSettings(dir string, s model.Settings) error {
	return saveSettingsWithVault(dir, s, nil)
}

// saveSettingsWithVault writes settings.json atomically with mode 0600,
// with Advanced.Authentication sealed by vault (nil: in the clear).
// kept are the sealed entries that could not be opened (readSettings),
// written back as they are.
func saveSettingsWithVault(dir string, s model.Settings, vault *profile.Vault, kept ...profile.Stored) error {
	was, _ := storedAuth(dir) // a file that cannot be read has nothing to keep
	return saveSettingsSealed(dir, s, vault, was, kept)
}

// saveSettingsSealed is saveSettingsWithVault; was are the entries that stay as
// they are sealed there (sealAuth).
func saveSettingsSealed(dir string, s model.Settings, vault *profile.Vault, was, kept []profile.Stored) error {
	disk := diskSettings{Settings: s, Advanced: diskAdvanced{AdvancedSettings: s.Advanced, Authentication: slices.Clone(kept)}}
	for _, entry := range s.Advanced.Authentication {
		v, err := sealAuth(vault, entry, was)
		if err != nil {
			return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
		}
		disk.Advanced.Authentication = append(disk.Advanced.Authentication, v)
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
	}
	if err := writeFileAtomic(filepath.Join(dir, settingsFile), data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
	}
	return nil
}

// storedAuth are the entries of Advanced.Authentication as settings.json has
// them.
func storedAuth(dir string) ([]profile.Stored, error) {
	data, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	var disk struct {
		Advanced struct {
			Authentication []profile.Stored `json:"authentication"`
		}
	}
	if err == nil {
		err = json.Unmarshal(data, &disk)
	}
	return disk.Advanced.Authentication, err
}

// sealAuth seals an entry of Advanced.Authentication. One that is among was,
// what the disk has or had, stays as it is there: runtimeFits goes by that.
func sealAuth(vault *profile.Vault, entry string, was []profile.Stored) (profile.Stored, error) {
	for _, w := range was {
		if v, err := vault.SealStringAs(w, settingsAuthAAD, entry); err != nil || v == w {
			return v, err
		}
	}
	return vault.SealString(settingsAuthAAD, entry)
}

// persistSettings writes the in-memory settings to settings.json.
// settingsMu serializes "snapshot + write", so concurrent callers can never
// write an older snapshot after a newer one: the file always ends up with
// the latest state. Call without mu held.
func (s *Service) persistSettings() error {
	defer s.lookHeldAgain()
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.mu.Lock()
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	return s.writeSettings(set)
}

// sealSettings saves the settings when settings.json has an authentication in
// the clear, from before there was a vault.
func (s *Service) sealSettings() error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if s.settingsUnread {
		return nil // not what the settings are
	}
	data, err := os.ReadFile(filepath.Join(s.opt.DataDir, settingsFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf(i18n.T("读取设置失败：%v"), err)
	}
	var disk diskSettings
	if err := json.Unmarshal(data, &disk); err != nil {
		return fmt.Errorf(i18n.T("读取设置失败：%v"), err)
	}
	if !slices.ContainsFunc(disk.Advanced.Authentication, profile.Stored.InTheClear) {
		return nil
	}
	s.mu.Lock()
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	return s.writeSettings(set)
}

// updateSettings applies fn to the in-memory settings under mu and persists
// the result; fn must not block. It is the read-modify-write form of
// persistSettings for changes that do not need the core.
func (s *Service) updateSettings(fn func(*model.Settings)) error {
	s.settingsMu.Lock()
	s.mu.Lock()
	hadTUN := s.state.settings.TUN
	fn(&s.state.settings)
	set := copySettings(s.state.settings)
	s.mu.Unlock()
	err := s.writeSettings(set)
	s.settingsMu.Unlock()
	s.settleBySettings(set, hadTUN && !set.TUN)
	s.lookHeldAgain()
	s.keyEntered()
	return err
}

// maxSealedAuth is how many entries Service.sealedAuth has at most.
const maxSealedAuth = 32

// writeSettings writes set to settings.json with the authentication that
// cannot be read; settingsMu held.
func (s *Service) writeSettings(set model.Settings) error {
	if s.settingsUnread {
		// The defaults must not take its place: it may hold sealed values.
		// It stays where it is too until the new file replaces it.
		aside, err := keepAside(filepath.Join(s.opt.DataDir, settingsFile), s.d.now())
		if err != nil {
			return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
		}
		if aside != "" {
			s.alog.Warnf("settings file: the one that could not be read is kept as %s", filepath.Base(aside))
		}
	}
	was, _ := storedAuth(s.opt.DataDir) // a file that cannot be read has nothing to keep
	for _, v := range was {
		if v.Sealed() && !slices.Contains(s.sealedAuth, v) {
			s.sealedAuth = append(s.sealedAuth, v)
		}
	}
	s.sealedAuth = s.sealedAuth[max(0, len(s.sealedAuth)-maxSealedAuth):]
	s.mu.RLock()
	kept := s.lockedAuth.kept(set.Advanced.Authentication)
	s.mu.RUnlock()
	err := saveSettingsSealed(s.opt.DataDir, set, s.localVault(), append(was, s.sealedAuth...), kept)
	if err == nil {
		s.settingsUnread = false
	}
	return err
}

// keepAside gives the file at path a second name, path.unread-<time>, and
// returns it: the one it was given before, if any, and "" without a file.
func keepAside(path string, now time.Time) (string, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), filepath.Base(path)+".unread-") {
			continue
		}
		if fi, err := e.Info(); err == nil && os.SameFile(fi, info) {
			return e.Name(), nil // a save before did not get further
		}
	}
	aside := path + ".unread-" + now.Format("20060102-150405.000")
	err = os.Link(path, aside)
	if err == nil || errors.Is(err, os.ErrExist) {
		return aside, err // the link is also there for a file Lanflow may not read
	}
	data, err := os.ReadFile(path) // no links on this file system
	if err != nil {
		return "", err
	}
	return aside, writeFileAtomic(aside, data, 0o600)
}

// writeFileAtomic writes data atomically and durably (fsx.WriteFile).
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	return fsx.WriteFile(path, data, perm)
}

// marker file: records that Lanflow set the system proxy, so a later start
// can tell its own leftover setting from one made by the user or another app.

func (s *Service) markerPath() string { return filepath.Join(s.opt.DataDir, markerFile) }

// proxyMarker is what Lanflow remembers while it owns the system proxy:
// the port it pointed the proxy at and the settings that were there before
// (restored when Lanflow lets go, so another app's proxy is not lost).
type proxyMarker struct {
	Port  int            `json:"port"`
	Saved sysproxy.Saved `json:"saved,omitempty"`
	// PAC is the PAC URL Lanflow set when the PAC mode is on ("" = a
	// manual proxy at 127.0.0.1:Port was set).
	PAC string `json:"pac,omitempty"`
}

func (s *Service) writeMarker(port int, saved sysproxy.Saved) {
	s.writeMarkerPAC(port, saved, "")
}

func (s *Service) writeMarkerPAC(port int, saved sysproxy.Saved, pac string) {
	data, _ := json.Marshal(proxyMarker{Port: port, Saved: saved, PAC: pac})
	_ = writeFileAtomic(s.markerPath(), data, 0o600)
}

// readMarker returns the marker; ok is false when there is none. Markers
// written by older builds ("127.0.0.1:<port>") carry no snapshot.
func (s *Service) readMarker() (proxyMarker, bool) {
	data, err := os.ReadFile(s.markerPath())
	if err != nil {
		return proxyMarker{}, false
	}
	var m proxyMarker
	if json.Unmarshal(data, &m) == nil && m.Port > 0 {
		return m, true
	}
	if _, p, ok := strings.Cut(strings.TrimSpace(string(data)), ":"); ok {
		m.Port, _ = strconv.Atoi(p)
	}
	return m, true
}

func (s *Service) removeMarker() { _ = os.Remove(s.markerPath()) }

func (s *Service) markerExists() bool {
	_, err := os.Stat(s.markerPath())
	return err == nil
}

// mipsSince is the first Mihomo release that accepts `stack: mips`; an
// older core refuses the whole config ("invalid tun stack").
const mipsSince = "v1.19.31"

// composeTUNStack is the stack written into the config: mips falls back
// to mixed when the core in use (coreVersion, "" = the bundled one) is a
// release older than mipsSince. Alpha builds are newer than any release.
func composeTUNStack(stack, coreVersion string) string {
	if stack != "mips" {
		return stack
	}
	v := coreVersion
	if v == "" {
		v = pinnedCoreVersion
	}
	if _, ok := semverParts(v); ok && compareSemver(v, mipsSince) < 0 {
		return "mixed"
	}
	return stack
}
