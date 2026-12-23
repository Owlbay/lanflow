package iosvpn

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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
