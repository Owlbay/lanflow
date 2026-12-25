package netinfo

import (
	"errors"
	"testing"
)

type testProfile struct {
	other, off, notWLAN      bool
	name                     string
	adapterErr, levelErr, xE error
}

func (p testProfile) ours() (bool, error)      { return !p.other, p.adapterErr }
func (p testProfile) connected() (bool, error) { return !p.off, p.levelErr }
func (p testProfile) wlan() (bool, error)      { return !p.notWLAN, nil }
func (p testProfile) ssid() (string, error)    { return p.name, p.xE }

// TestPickSSID: Windows lists the networks it remembers for the same adapter,
// first or last; only one that is connected is the answer, and none is no
// proof that the machine is off Wi-Fi.
func TestPickSSID(t *testing.T) {
	denied := errors.New("denied")
	old, home := testProfile{name: "Old", off: true}, testProfile{name: "Home"}
	for _, c := range []struct {
		name string
		ps   []testProfile
		want string
		err  error
	}{
		{"a remembered one first", []testProfile{old, {name: "Cafe", off: true}, home}, "Home", nil},
		{"a remembered one last", []testProfile{home, old}, "Home", nil},
		{"another adapter", []testProfile{{name: "Dongle", other: true}, home}, "Home", nil},
		{"joining", []testProfile{old, {name: "Home", off: true}}, "", ErrNotYet},
		{"joined, no name yet", []testProfile{old, {}}, "", ErrNotYet},
		{"no Wi-Fi profile", []testProfile{{notWLAN: true}, old}, "", nil},
		{"none of the adapter", []testProfile{{other: true}}, "", ErrNotYet},
		{"none", nil, "", ErrNotYet},
		{"a broken one first", []testProfile{{adapterErr: denied}, {levelErr: denied}, home}, "Home", nil},
		{"a broken one, joining", []testProfile{{adapterErr: denied}, old}, "", ErrNotYet},
		{"all broken", []testProfile{{adapterErr: denied}}, "", errWiFiName},
		{"the name is refused", []testProfile{old, {xE: denied}}, "", errWiFiName},
	} {
		released := 0
		got, err := pickSSID(len(c.ps), func(i int) (wlanProfile, func(), error) { return c.ps[i], func() { released++ }, nil })
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %q, %v, want %q, %v", c.name, got, err, c.want, c.err)
		}
		if err == nil && released == 0 || released > len(c.ps) {
			t.Errorf("%s: released %d of %d", c.name, released, len(c.ps))
		}
	}
	if _, err := pickSSID(2, func(int) (wlanProfile, func(), error) { return nil, nil, denied }); !errors.Is(err, errWiFiName) || !errors.Is(err, denied) {
		t.Errorf("no profile can be read: %v", err)
	}
}

// TestWindowsSSID: before Windows 11 24H2 wlanapi.dll goes first; from then on
// it would have Windows ask the user, so it is not called.
func TestWindowsSSID(t *testing.T) {
	broken := errors.New("broken")
	for _, c := range []struct {
		name  string
		build uint32
		api   string
		ok    bool
		want  string
		err   error
		calls string
	}{
		{"Windows 10", 19045, "Home", true, "Home", nil, "api "},
		{"Windows 10, joining", 19045, "", true, "", ErrNotYet, "api "},
		{"Windows 10, no wlanapi", 19045, "", false, "", broken, "api runtime "},
		{"Windows 11 24H2", 26100, "Home", true, "", broken, "runtime "},
	} {
		calls := ""
		got, err := windowsSSID(c.build, func() (string, bool) { calls += "api "; return c.api, c.ok },
			func() (string, error) { calls += "runtime "; return "", broken })
		if got != c.want || !errors.Is(err, c.err) || calls != c.calls {
			t.Errorf("%s: %q, %v after %q", c.name, got, err, calls)
		}
	}
}

func TestPhoneOffWiFi(t *testing.T) {
	for _, c := range []struct {
		up   []string
		want error
	}{
		{nil, ErrNoNetwork},
		{[]string{"utun3", "awdl0"}, ErrNoNetwork},
		{[]string{"pdp_ip0", "en0"}, ErrNotYet}, // the mobile network stays up beside Wi-Fi
		{[]string{"pdp_ip0"}, nil},
		{[]string{"en2"}, nil},
	} {
		if err := phoneOffWiFi(c.up); !errors.Is(err, c.want) {
			t.Errorf("%q: %v, want %v", c.up, err, c.want)
		}
	}
}
