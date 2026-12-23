package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The bundled copies keep the bundle's time and count as shipped; a file
// the core downloaded (newer, different) makes the set a real update and
// its time the 上次更新 value.
func TestGeoDataInfoBundledAndUpdated(t *testing.T) {
	res := t.TempDir()
	bundle := filepath.Join(res, "geo")
	work := t.TempDir()
	if err := os.MkdirAll(bundle, 0o700); err != nil {
		t.Fatal(err)
	}
	built := time.Date(2025, 10, 1, 12, 0, 0, 0, time.Local)
	for _, name := range []string{"geoip.metadb", "geosite.dat"} {
		p := filepath.Join(bundle, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, built, built); err != nil {
			t.Fatal(err)
		}
	}
	if info := readGeoInfo(work, bundle); info.Files != 0 || info.Bundled || !info.UpdatedAt.IsZero() {
		t.Fatalf("empty work dir = %+v", info)
	}

	copyBundledGeo(bundle, work)
	info := readGeoInfo(work, bundle)
	if info.Files != 2 || !info.Bundled || !info.UpdatedAt.Equal(built) {
		t.Fatalf("after copy = %+v", info)
	}

	// The core's auto-update rewrote geosite.dat.
	later := built.Add(30 * 24 * time.Hour)
	p := filepath.Join(work, "geosite.dat")
	if err := os.WriteFile(p, []byte("new geosite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	info = readGeoInfo(work, bundle)
	if info.Bundled || !info.UpdatedAt.Equal(later) || info.Files != 2 {
		t.Fatalf("after update = %+v", info)
	}
}

// tinyMMDB is a database without records that readers open; typ tells one
// from another.
func tinyMMDB(typ string) string {
	str := func(s string) string { return string([]byte{0x40 | byte(len(s))}) + s }
	u16 := func(v byte) string { return string([]byte{0xa1, v}) }
	meta := string([]byte{0xe0 | 6}) +
		str("binary_format_major_version") + u16(2) +
		str("binary_format_minor_version") + u16(0) +
		str("database_type") + str(typ) +
		str("ip_version") + u16(4) +
		str("node_count") + string([]byte{0xc1, 1}) +
		str("record_size") + u16(24)
	node := string([]byte{0, 0, 1, 0, 0, 1}) // both sides: nothing found
	return node + strings.Repeat("\x00", 16) + "\xab\xcd\xefMaxMind.com" + meta
}

// The bundled ASN database gets the name the core opens, once: a copy that an
// earlier version made under the bundle's name is renamed, and one the core
// downloaded stays, unless the download was cut off.
func TestBundledASNForCore(t *testing.T) {
	bundle := t.TempDir()
	built := time.Date(2025, 10, 1, 12, 0, 0, 0, time.Local)
	write := func(dir, name, data string, at time.Time) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	bundled, earlier, downloaded := tinyMMDB("bundled"), tinyMMDB("earlier"), tinyMMDB("downloaded")
	const partial = "part of a database"
	write(bundle, "GeoLite2-ASN.mmdb", bundled, built)
	for _, tc := range []struct {
		name     string
		old, asn string // in the work directory before
		want     string
	}{
		{"new", "", "", bundled},
		{"from an earlier version", earlier, "", earlier},
		{"downloaded", "", downloaded, downloaded},
		{"cut off", "", partial, bundled},
		{"cut off beside an earlier copy", earlier, partial, earlier},
		{"both cut off", partial, partial, bundled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			for name, data := range map[string]string{"GeoLite2-ASN.mmdb": tc.old, "ASN.mmdb": tc.asn} {
				if data != "" {
					write(work, name, data, built.Add(-time.Hour))
				}
			}
			for range 2 { // every start copies
				copyBundledGeo(bundle, work)
			}
			if b, _ := os.ReadFile(filepath.Join(work, "ASN.mmdb")); string(b) != tc.want {
				t.Errorf("ASN.mmdb = %q, want %q", b, tc.want)
			}
			if tc.old == partial {
				return // of no use, and in nobody's way
			}
			if entries, err := os.ReadDir(work); err != nil || len(entries) != 1 {
				t.Errorf("work dir = %v, %v", entries, err)
			}
			if info := readGeoInfo(work, bundle); info.Files != 1 || info.Bundled != (tc.want == bundled) {
				t.Errorf("info = %+v", info)
			}
		})
	}
}

// A geoip.metadb cut off is replaced as well.
func TestPartialGeoIPReplaced(t *testing.T) {
	bundle, work := t.TempDir(), t.TempDir()
	want := tinyMMDB("bundled")
	for dir, data := range map[string]string{bundle: want, work: want[:20]} {
		if err := os.WriteFile(filepath.Join(dir, "geoip.metadb"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	copyBundledGeo(bundle, work)
	if b, _ := os.ReadFile(filepath.Join(work, "geoip.metadb")); string(b) != want {
		t.Errorf("geoip.metadb = %q", b)
	}
}

// The real core accepts rules of every geo database with the bundled files
// alone, nothing to download them from.
func TestCoreRunsOnBundledGeo(t *testing.T) {
	root := filepath.Join("..", "..")
	name := "mihomo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin, err := filepath.Abs(filepath.Join(root, "bin", name))
	if err != nil {
		t.Fatal(err)
	}
	geo := filepath.Join(root, "bin", "geo")
	for _, p := range []string{bin, filepath.Join(geo, "geoip.metadb"), filepath.Join(geo, "geosite.dat"), filepath.Join(geo, "GeoLite2-ASN.mmdb")} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("run scripts/fetch-core.sh first: %v", err)
		}
	}
	work := t.TempDir()
	// As a download cut off leaves it.
	full, err := os.ReadFile(filepath.Join(geo, "GeoLite2-ASN.mmdb"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "ASN.mmdb"), full[:len(full)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	copyBundledGeo(geo, work)
	const none = `"http://127.0.0.1:9/none"`
	config := "geox-url: {geoip: " + none + ", geosite: " + none + ", mmdb: " + none + ", asn: " + none + "}\n" +
		"rules:\n  - GEOIP,CN,DIRECT\n  - GEOSITE,cn,DIRECT\n  - IP-ASN,13335,DIRECT\n  - MATCH,DIRECT\n"
	if err := os.WriteFile(filepath.Join(work, "config.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, "-t", "-d", work).CombinedOutput(); err != nil {
		t.Fatalf("mihomo -t: %v\n%s", err, out)
	}
}

// The service caches the answer briefly and re-reads after a manual update.
func TestGeoDataInfoCaching(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	h := newHarness(t, nil)
	h.s.d.now = func() time.Time { return now }
	if info := h.s.GeoDataInfo(); info.Files != 0 {
		t.Fatalf("no files yet: %+v", info)
	}
	p := filepath.Join(h.s.workDir, "geoip.metadb")
	if err := os.MkdirAll(h.s.workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if info := h.s.GeoDataInfo(); info.Files != 0 {
		t.Fatalf("cached answer expected, got %+v", info)
	}
	now = now.Add(geoInfoTTL + time.Second)
	if info := h.s.GeoDataInfo(); info.Files != 1 || info.Bundled {
		t.Fatalf("after TTL = %+v", info)
	}
	// 立即更新 invalidates at once.
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.s.workDir, "geosite.dat"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.s.UpdateGeoData(); err != nil {
		t.Fatal(err)
	}
	if info := h.s.GeoDataInfo(); info.Files != 2 {
		t.Fatalf("after UpdateGeoData = %+v", info)
	}
}
