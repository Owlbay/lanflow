package sysproxy

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func fakeLookPath(available ...string) pathFinder {
	set := make(map[string]bool, len(available))
	for _, a := range available {
		set[a] = true
	}
	return func(name string) (string, error) {
		if set[name] {
			return "/usr/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
}

// fakeKDE simulates kreadconfig6/5, kwriteconfig6/5, dbus-send and qdbus.
type fakeKDE struct {
	keys     map[string]string
	writes   []string
	notifies []string
	fail     error
}

func newFakeKDE() *fakeKDE {
	return &fakeKDE{keys: map[string]string{
		kdeKeyType: kdeTypeNone,
	}}
}

func (f *fakeKDE) run(_ context.Context, name string, args ...string) (string, error) {
	if f.fail != nil {
		return "", f.fail
	}
	switch name {
	case "dbus-send", "qdbus6", "qdbus":
		f.notifies = append(f.notifies, name+" "+strings.Join(args, " "))
		return "", nil
	case "kreadconfig6", "kreadconfig5":
		// --file kioslaverc --group "Proxy Settings" --key <key>
		if len(args) != 6 || args[0] != "--file" || args[1] != kdeConfigFile || args[2] != "--group" || args[3] != kdeGroup || args[4] != "--key" {
			return "", errors.New("unexpected kreadconfig args")
		}
		return f.keys[args[5]] + "\n", nil
	case "kwriteconfig6", "kwriteconfig5":
		// --file kioslaverc --group "Proxy Settings" --key <key> <val>
		if len(args) != 7 || args[0] != "--file" || args[1] != kdeConfigFile || args[2] != "--group" || args[3] != kdeGroup || args[4] != "--key" {
			return "", errors.New("unexpected kwriteconfig args")
		}
		f.keys[args[5]] = args[6]
		f.writes = append(f.writes, name+" "+args[5]+"="+args[6])
		return "", nil
	}
	return "", errors.New("unexpected command " + name)
}

func TestKDESetGetClear(t *testing.T) {
	ctx := context.Background()
	f := newFakeKDE()
	look := fakeLookPath("kreadconfig6", "kwriteconfig6", "dbus-send")

	if err := kdeSet(ctx, f.run, look, "127.0.0.1", 7890, DefaultBypass); err != nil {
		t.Fatal(err)
	}
	if last := f.writes[len(f.writes)-1]; last != "kwriteconfig6 ProxyType=1" {
		t.Fatalf("ProxyType not written last: %q", last)
	}
	if got := f.keys[kdeKeyHTTP]; got != "http://127.0.0.1:7890" {
		t.Fatalf("httpProxy = %q", got)
	}
	if got := f.keys[kdeKeySOCKS]; got != "socks://127.0.0.1:7890" {
		t.Fatalf("socksProxy = %q", got)
	}
	if got := f.keys[kdeKeyNoProxy]; strings.Contains(got, "<local>") || !strings.Contains(got, "192.168.0.0/16") {
		t.Fatalf("NoProxyFor = %q", got)
	}
	if len(f.notifies) != 1 || !strings.Contains(f.notifies[0], "org.kde.KIO.Scheduler.reparseSlaveConfiguration") {
		t.Fatalf("notifies = %v", f.notifies)
	}

	st, err := kdeGet(ctx, f.run, look)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Host != "127.0.0.1" || st.Port != 7890 || st.PACURL != "" || len(st.Bypass) == 0 {
		t.Fatalf("Get = %+v", st)
	}

	if err := kdeClear(ctx, f.run, look); err != nil {
		t.Fatal(err)
	}
	if st, err := kdeGet(ctx, f.run, look); err != nil || st.Enabled {
		t.Fatalf("after Clear: %+v, %v", st, err)
	}
}

func TestKDEPlasma5FallbackAndQdbus(t *testing.T) {
	ctx := context.Background()
	f := newFakeKDE()
	look := fakeLookPath("kreadconfig5", "kwriteconfig5", "qdbus")

	if err := kdeSet(ctx, f.run, look, "::1", 1080, []string{"localhost"}); err != nil {
		t.Fatal(err)
	}
	if got := f.keys[kdeKeyHTTP]; got != "http://[::1]:1080" {
		t.Fatalf("httpProxy = %q", got)
	}
	if len(f.notifies) != 1 || !strings.HasPrefix(f.notifies[0], "qdbus ") {
		t.Fatalf("notifies = %v", f.notifies)
	}
	st, err := kdeGet(ctx, f.run, look)
	if err != nil || !st.Enabled || st.Host != "::1" || st.Port != 1080 {
		t.Fatalf("Get = %+v, %v", st, err)
	}
}

func TestKDEClearLeavesPACAndViceVersa(t *testing.T) {
	ctx := context.Background()
	f := newFakeKDE()
	look := fakeLookPath("kreadconfig6", "kwriteconfig6", "dbus-send")

	if err := kdeSetPAC(ctx, f.run, look, "http://127.0.0.1:11233/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	if err := kdeClear(ctx, f.run, look); err != nil {
		t.Fatal(err)
	}
	st, _ := kdeGet(ctx, f.run, look)
	if st.PACURL != "http://127.0.0.1:11233/proxy.pac" || st.Enabled {
		t.Fatalf("Clear touched PAC: %+v", st)
	}
	if err := kdeSetPAC(ctx, f.run, look, ""); err != nil {
		t.Fatal(err)
	}
	if st, _ := kdeGet(ctx, f.run, look); st.PACURL != "" {
		t.Fatalf("PAC still on: %+v", st)
	}

	if err := kdeSet(ctx, f.run, look, "127.0.0.1", 7890, nil); err != nil {
		t.Fatal(err)
	}
	if err := kdeSetPAC(ctx, f.run, look, ""); err != nil {
		t.Fatal(err)
	}
	if st, _ := kdeGet(ctx, f.run, look); !st.Enabled {
		t.Fatalf("SetPAC(\"\") turned off manual proxy: %+v", st)
	}
}

func TestKDESnapshotRestore(t *testing.T) {
	ctx := context.Background()
	f := newFakeKDE()
	look := fakeLookPath("kreadconfig6", "kwriteconfig6", "dbus-send")

	f.keys[kdeKeyType] = kdeTypeManual
	f.keys[kdeKeyHTTP] = "http://proxy.corp 3128" // legacy space form
	f.keys[kdeKeyNoProxy] = "localhost,*.corp"

	saved, err := kdeSnapshot(ctx, f.run, look)
	if err != nil {
		t.Fatal(err)
	}
	if err := kdeSet(ctx, f.run, look, "127.0.0.1", 7890, DefaultBypass); err != nil {
		t.Fatal(err)
	}
	if err := kdeRestore(ctx, f.run, look, saved); err != nil {
		t.Fatal(err)
	}
	st, err := kdeGet(ctx, f.run, look)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Host != "proxy.corp" || st.Port != 3128 || !reflect.DeepEqual(st.Bypass, []string{"localhost", "*.corp"}) {
		t.Fatalf("after Restore: %+v", st)
	}
	if f.keys[kdeKeyHTTPS] != "" {
		t.Fatalf("httpsProxy not cleared back: %q", f.keys[kdeKeyHTTPS])
	}
	if err := kdeRestore(ctx, f.run, look, Saved(`{"os":"linux-gnome"}`)); err == nil {
		t.Fatal("accepted non-KDE snapshot")
	}
}

func TestKDEErrors(t *testing.T) {
	ctx := context.Background()
	f := newFakeKDE()
	empty := fakeLookPath()
	if err := kdeSet(ctx, f.run, empty, "127.0.0.1", 7890, nil); err == nil || !strings.Contains(err.Error(), "kwriteconfig6/kwriteconfig5") {
		t.Fatalf("missing kwriteconfig: %v", err)
	}
	if _, err := kdeGet(ctx, f.run, empty); err == nil || !strings.Contains(err.Error(), "kreadconfig6/kreadconfig5") {
		t.Fatalf("missing kreadconfig: %v", err)
	}
	if err := kdeSet(ctx, f.run, fakeLookPath("kwriteconfig6"), "", 7890, nil); err == nil {
		t.Fatal("accepted empty host")
	}
}

func TestParseKDEProxyURL(t *testing.T) {
	cases := map[string]struct {
		host string
		port int
	}{
		"http://127.0.0.1:7890":  {"127.0.0.1", 7890},
		"http://127.0.0.1 7890":  {"127.0.0.1", 7890},
		"socks://[::1]:1080":     {"::1", 1080},
		"10.0.0.1:3128":          {"10.0.0.1", 3128},
		"proxy.corp 8080":        {"proxy.corp", 8080},
		"":                       {"", 0},
		"http://no-port.example": {"", 0},
	}
	for in, want := range cases {
		h, p := parseKDEProxyURL(in)
		if h != want.host || p != want.port {
			t.Errorf("parseKDEProxyURL(%q) = (%q, %d), want (%q, %d)", in, h, p, want.host, want.port)
		}
	}
}

// fakeXFCE simulates xfconf-query and optionally delegates gsettings to fakeGSettings.
type fakeXFCE struct {
	props map[string]string
	sets  []string
	gs    *fakeGSettings
}

func newFakeXFCE(withGSettings bool) *fakeXFCE {
	f := &fakeXFCE{props: map[string]string{}}
	if withGSettings {
		f.gs = newFakeGSettings()
	}
	return f
}

func (f *fakeXFCE) run(ctx context.Context, name string, args ...string) (string, error) {
	if name == gsettings && f.gs != nil {
		return f.gs.run(ctx, name, args...)
	}
	if name != xfconfQuery {
		return "", errors.New("unexpected command " + name)
	}
	if len(args) == 4 && args[0] == "-c" && args[1] == xfceChannel && args[2] == "-p" {
		v, ok := f.props[args[3]]
		if !ok {
			return "", errors.New(`Property "` + args[3] + `" does not exist on channel "xfce4-proxy"`)
		}
		return v + "\n", nil
	}
	if len(args) == 9 && args[0] == "-c" && args[1] == xfceChannel && args[2] == "-p" && args[4] == "-n" && args[5] == "-t" && args[7] == "-s" {
		f.props[args[3]] = args[8]
		f.sets = append(f.sets, args[3]+"="+args[8])
		return "", nil
	}
	return "", errors.New("unexpected xfconf-query args: " + strings.Join(args, " "))
}

func TestXFCEXfconfOnlySetGetClearPACSnapshotRestore(t *testing.T) {
	ctx := context.Background()
	f := newFakeXFCE(false)
	look := fakeLookPath(xfconfQuery)

	// Unset channel/properties read cleanly as disabled.
	st, err := xfceGet(ctx, f.run, look)
	if err != nil || st.Enabled || st.PACURL != "" {
		t.Fatalf("initial Get = %+v, %v", st, err)
	}

	// Set manual proxy.
	if err := xfceSet(ctx, f.run, look, "127.0.0.1", 7890, DefaultBypass); err != nil {
		t.Fatal(err)
	}
	if last := f.sets[len(f.sets)-1]; last != "/mode=manual" {
		t.Fatalf("/mode not written last: %q", last)
	}
	st, err = xfceGet(ctx, f.run, look)
	if err != nil || !st.Enabled || st.Host != "127.0.0.1" || st.Port != 7890 {
		t.Fatalf("Get = %+v, %v", st, err)
	}

	// Snapshot manual state, switch to PAC, clear does not touch PAC, restore brings manual back.
	saved, err := xfceSnapshot(ctx, f.run, look)
	if err != nil {
		t.Fatal(err)
	}
	if err := xfceSetPAC(ctx, f.run, look, "http://127.0.0.1:11233/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	if err := xfceClear(ctx, f.run, look); err != nil {
		t.Fatal(err)
	}
	if st, _ := xfceGet(ctx, f.run, look); st.PACURL != "http://127.0.0.1:11233/proxy.pac" {
		t.Fatalf("Clear touched PAC: %+v", st)
	}
	if err := xfceRestore(ctx, f.run, look, saved); err != nil {
		t.Fatal(err)
	}
	st, err = xfceGet(ctx, f.run, look)
	if err != nil || !st.Enabled || st.Host != "127.0.0.1" || st.Port != 7890 {
		t.Fatalf("after Restore: %+v, %v", st, err)
	}
	if err := xfceClear(ctx, f.run, look); err != nil {
		t.Fatal(err)
	}
	if st, _ := xfceGet(ctx, f.run, look); st.Enabled {
		t.Fatalf("still enabled after Clear: %+v", st)
	}
}

func TestXFCEGSettingsFallbackAndDualMirror(t *testing.T) {
	ctx := context.Background()

	// Fallback to gsettings when xfconf-query is absent.
	f := newFakeXFCE(true)
	gsOnly := fakeLookPath(gsettings)
	saved, err := xfceSnapshot(ctx, f.run, gsOnly)
	if err != nil {
		t.Fatal(err)
	}
	if err := xfceSet(ctx, f.run, gsOnly, "127.0.0.1", 8080, []string{"localhost"}); err != nil {
		t.Fatal(err)
	}
	if st, err := xfceGet(ctx, f.run, gsOnly); err != nil || !st.Enabled || st.Port != 8080 {
		t.Fatalf("gsettings fallback Get = %+v, %v", st, err)
	}
	if err := xfceRestore(ctx, f.run, gsOnly, saved); err != nil {
		t.Fatal(err)
	}
	if st, _ := xfceGet(ctx, f.run, gsOnly); st.Enabled {
		t.Fatalf("still enabled after fallback restore: %+v", st)
	}

	// Both xfconf-query and gsettings present: Set mirrors to both, Restore restores both.
	f2 := newFakeXFCE(true)
	both := fakeLookPath(xfconfQuery, gsettings)
	saved2, err := xfceSnapshot(ctx, f2.run, both)
	if err != nil {
		t.Fatal(err)
	}
	if err := xfceSet(ctx, f2.run, both, "127.0.0.1", 7890, DefaultBypass); err != nil {
		t.Fatal(err)
	}
	if f2.props[xfcePropMode] != gnomeModeHand || f2.gs.keys[gnomeSchema+" mode"] != "'manual'" {
		t.Fatalf("dual mirror failed: xfconf=%q gnome=%q", f2.props[xfcePropMode], f2.gs.keys[gnomeSchema+" mode"])
	}
	if err := xfceRestore(ctx, f2.run, both, saved2); err != nil {
		t.Fatal(err)
	}
	if f2.props[xfcePropMode] != gnomeModeNone || f2.gs.keys[gnomeSchema+" mode"] != "'none'" {
		t.Fatalf("dual restore failed: xfconf=%q gnome=%q", f2.props[xfcePropMode], f2.gs.keys[gnomeSchema+" mode"])
	}

	// Neither tool present returns a clear error.
	if err := xfceSet(ctx, f2.run, fakeLookPath(), "127.0.0.1", 7890, nil); err == nil || !strings.Contains(err.Error(), "xfconf-query") {
		t.Fatalf("missing tools err = %v", err)
	}
}

func TestDetectLinuxDesktopAndDispatch(t *testing.T) {
	cases := []struct {
		xdg, sess string
		want      linuxDesktop
	}{
		{"KDE", "", desktopKDE},
		{"", "plasma", desktopKDE},
		{"ubuntu:GNOME", "", desktopGNOME},
		{"X-Cinnamon", "", desktopGNOME},
		{"MATE", "", desktopGNOME},
		{"Budgie:GNOME", "", desktopGNOME},
		{"XFCE", "", desktopXFCE},
		{"", "xubuntu", desktopXFCE},
		{"", "", desktopGNOME},
		{"Hyprland", "", desktopGNOME},
	}
	for _, tc := range cases {
		if got := detectLinuxDesktop(tc.xdg, tc.sess); got != tc.want {
			t.Errorf("detectLinuxDesktop(%q, %q) = %v, want %v", tc.xdg, tc.sess, got, tc.want)
		}
	}

	// linuxRestore dispatches by snapshot "os" field.
	ctx := context.Background()
	fk := newFakeKDE()
	lookKDE := fakeLookPath("kreadconfig6", "kwriteconfig6", "dbus-send")
	snap, err := linuxSnapshot(ctx, desktopKDE, fk.run, lookKDE)
	if err != nil {
		t.Fatal(err)
	}
	if err := linuxSet(ctx, desktopKDE, fk.run, lookKDE, "127.0.0.1", 7890, nil); err != nil {
		t.Fatal(err)
	}
	if err := linuxRestore(ctx, fk.run, lookKDE, snap); err != nil {
		t.Fatal(err)
	}
	if fk.keys[kdeKeyType] != kdeTypeNone {
		t.Fatalf("KDE snapshot not restored: ProxyType=%q", fk.keys[kdeKeyType])
	}
	if err := linuxRestore(ctx, fk.run, lookKDE, Saved(`{"os":"windows"}`)); err == nil {
		t.Fatal("restored unknown os snapshot")
	}
}
