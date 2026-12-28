package iosvpn

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/core"
)

// The extension's Mihomo, the desktop's pinned core and this constant
// move together.
func TestCoreVersionPinned(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	mod, err := os.ReadFile(filepath.Join(root, "mobile", "ios", "tunnelcore", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\s*github\.com/metacubex/mihomo ` + regexp.QuoteMeta(CoreVersion) + `\b`).Match(mod) {
		t.Errorf("tunnelcore/go.mod does not require mihomo %s", CoreVersion)
	}
	fetch, err := os.ReadFile(filepath.Join(root, "scripts", "fetch-core.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fetch), `PINNED_VERSION="`+CoreVersion+`"`) {
		t.Errorf("scripts/fetch-core.sh pins another Mihomo than %s", CoreVersion)
	}
}

func TestHandOver(t *testing.T) {
	work := t.TempDir()
	group := t.TempDir()
	p := PathsIn(group)
	config := filepath.Join(work, "runtime.yaml")
	src := "rule-providers:\n  a:\n    path: " + filepath.Join(work, "providers", "a.yaml") + "\n"
	if err := os.WriteFile(config, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"geoip.metadb": "geo", "GeoSite.dat": "site", "cache.db": "no", "runtime.yaml.tmp": "no"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := handOver(p, work, config); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(p.Home, sourceName))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(p.Home, "providers", "a.yaml"); !strings.Contains(string(got), want) || strings.Contains(string(got), work) {
		t.Errorf("source.yaml = %q, want paths under %s", got, p.Home)
	}
	for name, want := range map[string]bool{"geoip.metadb": true, "GeoSite.dat": true, "cache.db": false, "runtime.yaml.tmp": false} {
		if _, err := os.Stat(filepath.Join(p.Home, name)); (err == nil) != want {
			t.Errorf("%s copied = %v, want %v", name, err == nil, want)
		}
	}

	// A newer geodata file replaces the copy; an unchanged one is kept.
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(filepath.Join(work, "geoip.metadb"), []byte("geo2"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(work, "geoip.metadb"), later, later)
	if err := handOver(p, work, config); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Home, "geoip.metadb")); string(b) != "geo2" {
		t.Errorf("geoip.metadb = %q after update", b)
	}

	// What the core downloaded itself since is not taken back.
	newest := later.Add(time.Hour)
	if err := os.WriteFile(filepath.Join(p.Home, "geoip.metadb"), []byte("downloaded"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(p.Home, "geoip.metadb"), newest, newest)
	if err := handOver(p, work, config); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(p.Home, "geoip.metadb")); string(b) != "downloaded" {
		t.Errorf("geoip.metadb = %q, the core's own update is lost", b)
	}

	// StageConfig before a start returns source.yaml, which Start then
	// hands over again: the file stays as it is.
	staged := filepath.Join(p.Home, sourceName)
	before, _ := os.ReadFile(staged)
	if err := handOver(p, work, staged); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(staged); string(after) != string(before) {
		t.Errorf("handing source.yaml over again changed it: %q", after)
	}
}

// What the extension runs comes back as the app had it, and only once the
// extension has taken it.
func TestKept(t *testing.T) {
	root := t.TempDir()
	work, p := filepath.Join(root, "work"), PathsIn(filepath.Join(root, "group"))
	config := filepath.Join(root, "runtime.yaml")
	want := "mode: rule\npath: " + filepath.Join(work, "providers", "a.yaml") + "\n"
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := kept(p, work); err == nil {
		t.Error("a config that was never handed over")
	}
	if err := handOver(p, work, config); err != nil {
		t.Fatal(err)
	}
	if _, err := kept(p, work); err == nil {
		t.Error("a config that was never loaded")
	}
	staged, now := filepath.Join(p.Home, stagedName), time.Now()
	if err := os.WriteFile(staged, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	at := func(source, loaded time.Duration) {
		_ = os.Chtimes(filepath.Join(p.Home, sourceName), now.Add(source), now.Add(source))
		_ = os.Chtimes(staged, now.Add(loaded), now.Add(loaded))
	}
	at(0, time.Second)
	if got, err := kept(p, work); err != nil || string(got) != want {
		t.Errorf("kept = %q, %v", got, err)
	}
	at(2*time.Second, time.Second)
	if _, err := kept(p, work); err == nil {
		t.Error("a config handed over since the extension last loaded one")
	}
}

func TestRebaseLeavesOtherPaths(t *testing.T) {
	f := filepath.FromSlash // the separator is the platform's, as in handOver
	in := "a: " + f("/data/core/x") + "\nb: " + f("/data/core2/y") + "\nc: " + f("/data/core") + "\n"
	want := "a: " + f("/g/core/x") + "\nb: " + f("/data/core2/y") + "\nc: " + f("/data/core") + "\n"
	if got := string(rebase([]byte(in), f("/data/core"), f("/g/core"))); got != want {
		t.Errorf("rebase = %q, want %q", got, want)
	}
	if got := string(rebase([]byte(f("/x/y")), "/", f("/g"))); got != f("/x/y") {
		t.Errorf("rebase from / = %q", got)
	}
}

func TestCheckSocket(t *testing.T) {
	device := PathsIn("/private/var/mobile/Containers/Shared/AppGroup/0A1B2C3D-4E5F-6071-8293-A4B5C6D7E8F9").Controller
	if err := checkSocket(device); err != nil {
		t.Errorf("a device's path: %v", err)
	}
	if err := checkSocket("/" + strings.Repeat("x", 120)); err == nil {
		t.Error("an overlong path passed")
	}
}

func TestValidate(t *testing.T) {
	dir := t.TempDir()
	for src, ok := range map[string]bool{"mixed-port: 7890\n": true, "a: [": false, "": false, "- 1\n": false} {
		p := filepath.Join(dir, "c.yaml")
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Validate(p); (err == nil) != ok {
			t.Errorf("Validate(%q) = %v", src, err)
		}
	}
	if Validate(filepath.Join(dir, "missing.yaml")) == nil {
		t.Error("a missing file validated")
	}
}

func TestTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(p, []byte("1\n2\n3\n4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tail(p, 2); got != "3\n4" {
		t.Errorf("tail = %q", got)
	}
	if tail(p+"x", 2) != "" {
		t.Error("tail of a missing file")
	}
}

// Only the two states in which no traffic can go through the tunnel count
// as down; an empty or unknown answer does not.
func TestConfirmedDown(t *testing.T) {
	for status, want := range map[string]bool{
		"disconnected": true, "invalid": true,
		"connecting": false, "connected": false, "reasserting": false, "disconnecting": false,
		"unknown": false, "": false,
	} {
		if got := confirmedDown(status); got != want {
			t.Errorf("confirmedDown(%q) = %v", status, got)
		}
	}
}

// iOS asks for the VPN as a configuration is saved: only "allow", for the
// user who connects, and "enable" do that. A start with none says so
// (specs/permission-on-use §3.2).
func TestPluginAsksOnlyWhenTold(t *testing.T) {
	data, err := os.ReadFile("ios/LanflowTunnelPlugin.swift")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	if n := strings.Count(src, "saveToPreferences"); n != 1 {
		t.Errorf("saveToPreferences %d times: only save has it", n)
	}
	parts := regexp.MustCompile(`\n        case "`).Split(src, -1)
	saves := map[string]bool{}
	for _, p := range parts[1:] {
		name, body, _ := strings.Cut(p, `":`)
		body, _, _ = strings.Cut(body, "\n    }\n")
		saves[name] = strings.Contains(body, "save(")
		if name == "start" && !strings.Contains(body, `"`+"NoVPN"+`"`) {
			t.Error("start does not tell that the VPN is missing")
		}
	}
	for _, name := range []string{"state", "allow", "enable", "start", "stop", "status"} {
		got, ok := saves[name]
		if want := name == "allow" || name == "enable"; !ok || got != want {
			t.Errorf("%s: there %v, saves %v", name, ok, got)
		}
	}
}

// stagedTUN is what tunnelcore's stage.Apply writes and drops, no more: a key
// left out would start the VPN again for nothing, one too many would leave it
// up with a TUN that Mihomo has closed.
func TestStagedTUNKeys(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "mobile", "ios", "tunnelcore", "stage", "stage.go"))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, m := range regexp.MustCompile(`(?m)^\s*(?:tun\["([a-z0-9-]+)"\] = |delete\(tun, "([a-z0-9-]+)"\))`).FindAllStringSubmatch(string(src), -1) {
		keys = append(keys, m[1]+m[2])
	}
	want := slices.Sorted(slices.Values(stagedTUN))
	if slices.Sort(keys); !slices.Equal(keys, want) {
		t.Errorf("stage.Apply sets %q, stagedTUN has %q", keys, want)
	}
}

func TestKeepsTUN(t *testing.T) {
	const runs = "ipv6: true\ntun: {enable: false, mtu: 9000, inet6-address: ['fdfe:dcba:9876::1/126']}\n"
	for name, c := range map[string]struct {
		runs, next string
		want       bool
	}{
		"nothing of the TUN": {runs, "mode: global\n" + runs, true},
		"what stage writes":  {runs, "ipv6: true\ntun: {enable: true, device: x, stack: gvisor, inet6-address: ['fdfe:dcba:9876::1/126']}\n", true},
		"address":            {runs, runs + "dns: {fake-ip-range: 10.7.0.1/16}\n", false},
		"IPv6 address":       {runs, "ipv6: true\ntun: {inet6-address: ['fdfe::1/126']}\n", false},
		"another key":        {runs, "ipv6: true\ntun: {endpoint-independent-nat: true, inet6-address: ['fdfe:dcba:9876::1/126']}\n", false},
		"not known":          {"", runs, false},
		// The extension refuses it, and the VPN stays up.
		"no tunnel for it": {runs, "dns: {fake-ip-range: x}\n", true},
	} {
		if got := KeepsTUN([]byte(c.runs), []byte(c.next)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// TestCoded: what the plugin fails with is known by its code, which the plugin
// gives for that, and iOS's own text of it is kept.
func TestCoded(t *testing.T) {
	src, err := os.ReadFile("ios/LanflowTunnelPlugin.swift")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{codeNoVPN, codeConfig} {
		if !strings.Contains(string(src), `PluginFailure("`+code+`"`) {
			t.Errorf("the plugin gives no error the code %q", code)
		}
	}
	said := errors.New("Config: IPC failed")
	if got := coded(codeConfig, said); !errors.As(got, new(*core.VPNConfigError)) || got.Error() != said.Error() || !errors.Is(got, said) {
		t.Errorf("%s: %#v", codeConfig, got)
	}
	if got := coded(codeNoVPN, said); got != core.ErrVPNMissing {
		t.Errorf("%s: %v", codeNoVPN, got)
	}
	if got := coded("Start", said); got != said {
		t.Errorf("Start: %#v", got)
	}
}
