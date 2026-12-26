package iosvpn

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
)

const (
	saysTaken  = "conn|VPN 已断开|被其他 VPN 应用接管。"
	saysFailed = "conn|VPN 已断开|意外停止，网络恢复直连。"
	saysNone   = "nothing"
)

// endCases has every NEProviderStopReason (specs/notifications §7): what the
// extension tells the user, and what the app hears, nil for an exit like any
// other, which it tries to recover from.
var endCases = []struct {
	reason int
	says   string
	is     error
}{
	{0, saysNone, core.ErrVPNEnded},    // none
	{1, saysNone, core.ErrUserStop},    // userInitiated
	{2, saysFailed, nil},               // providerFailed
	{3, saysFailed, nil},               // noNetworkAvailable
	{4, saysFailed, nil},               // unrecoverableNetworkChange
	{5, saysNone, core.ErrUserStop},    // providerDisabled
	{6, saysNone, core.ErrVPNEnded},    // authenticationCanceled
	{7, saysFailed, nil},               // configurationFailed
	{8, saysNone, core.ErrVPNEnded},    // idleTimeout
	{9, saysNone, core.ErrUserStop},    // configurationDisabled
	{10, saysNone, core.ErrUserStop},   // configurationRemoved
	{11, saysTaken, core.ErrVPNTaken},  // superceded
	{12, saysNone, core.ErrVPNEnded},   // userLogout
	{13, saysNone, core.ErrVPNEnded},   // userSwitch
	{14, saysFailed, nil},              // connectionFailed
	{15, saysNone, core.ErrUserStop},   // sleep
	{16, saysNone, core.ErrUserStop},   // appUpdate
	{17, saysFailed, nil},              // internalError
	{18, saysNone, core.ErrVPNEnded},   // not known yet
	{1000, saysNone, core.ErrVPNEnded}, // not known yet
}

var endErrors = []error{core.ErrUserStop, core.ErrVPNTaken, core.ErrVPNEnded, core.ErrVPNKilled, core.ErrVPNRevoked}

// checkExit checks what the app hears of a VPN that ended.
func checkExit(t *testing.T, got, is error, told bool) {
	t.Helper()
	if got == nil {
		t.Fatal("nothing heard")
	}
	for _, e := range endErrors {
		if errors.Is(got, e) != (e == is) {
			t.Errorf("heard %q: is %q = %v", got, e, e != is)
		}
	}
	x := (*core.ToldError)(nil)
	if errors.As(got, &x) != told {
		t.Errorf("heard %q: told %v, want %v", got, !told, told)
	}
}

func TestEndings(t *testing.T) {
	if len(endCases) != len(stopReasons)+2 {
		t.Errorf("%d reasons, %d cases", len(stopReasons), len(endCases)-2)
	}
	for _, c := range endCases {
		t.Run(strconv.Itoa(c.reason), func(t *testing.T) {
			p := PathsIn(t.TempDir())
			if err := handNotices(p); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(p.Notices)
			var notices map[string]endNotice
			if err := json.Unmarshal(data, &notices); err != nil {
				t.Fatal(err)
			}
			says := saysNone
			if n, ok := notices[strconv.Itoa(c.reason)]; ok {
				says = n.ID + "|" + n.Title + "|" + n.Body
			}
			if says != c.says {
				t.Errorf("says %q, want %q", says, c.says)
			}
			checkExit(t, exitOf(vpnEnd{Run: "a", Reason: &c.reason}, true, "", "log"), c.is, false)
			if c.says != saysNone {
				checkExit(t, exitOf(vpnEnd{Run: "a", Reason: &c.reason, Told: true}, true, "iOS says", ""), c.is, true)
			}
		})
	}
	// Not told that it ends, or by an extension of before: it only went down.
	checkExit(t, exitOf(vpnEnd{Run: "a"}, true, "", ""), nil, false)
	checkExit(t, exitOf(vpnEnd{}, false, "iOS says", "log"), nil, false)
}

// The extension speaks the language of the app, each language its own.
func TestNoticesFollowLanguage(t *testing.T) {
	was := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(was) })
	p := PathsIn(t.TempDir())
	seen := map[string]string{}
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		if err := handNotices(p); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(p.Notices)
		if other := seen[string(data)]; other != "" {
			t.Errorf("%s says what %s does", lang, other)
		}
		seen[string(data)] = lang
	}
}

// The user wants none of them: the extension has nothing to say for any end, and
// again what there was once they do.
func TestNoticesOff(t *testing.T) {
	t.Cleanup(func() { endNoticesOff.Store(false) })
	p := PathsIn(t.TempDir())
	hand := func(off bool) (says map[string]endNotice) {
		t.Helper()
		endNoticesOff.Store(off)
		if err := handNotices(p); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(p.Notices)
		if err := json.Unmarshal(data, &says); err != nil || says == nil {
			t.Fatalf("%s: %v", data, err)
		}
		return says
	}
	if n := len(hand(false)); n == 0 {
		t.Fatal("nothing to say")
	}
	if says := hand(true); len(says) != 0 {
		t.Errorf("says %v", says)
	}
	if says := hand(false); len(says) != len(endNotices()) {
		t.Errorf("says %v once on again", says)
	}
}

func TestLastEnd(t *testing.T) {
	boot := time.Now().Add(-time.Hour)
	log := func() string { return "log" }
	write := func(p Paths, e vpnEnd) {
		t.Helper()
		data, _ := json.Marshal(e)
		if err := os.WriteFile(p.End, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := PathsIn(t.TempDir())
	if err := lastEnd(p, boot, log); err != nil {
		t.Errorf("a VPN that never ran ended: %v", err)
	}
	now, before, taken := time.Now().Unix(), boot.Add(-time.Minute).Unix(), 11
	write(p, vpnEnd{Run: "a", Since: now, Reason: &taken, Told: true})
	checkExit(t, lastEnd(p, boot, log), core.ErrVPNTaken, true)
	if err := lastEnd(p, boot, log); err != nil {
		t.Errorf("told twice: %v", err)
	}
	write(p, vpnEnd{Run: "b", Since: now})
	checkExit(t, lastEnd(p, boot, log), core.ErrVPNKilled, false)
	write(p, vpnEnd{Run: "c", Since: before})
	if err := lastEnd(p, boot, log); err != nil {
		t.Errorf("the device was turned off: %v", err)
	}
	write(p, vpnEnd{Run: "d", Since: before, Reason: &taken}) // it ended before that
	checkExit(t, lastEnd(p, boot, log), core.ErrVPNTaken, false)
	if err := os.WriteFile(p.End, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := lastEnd(p, boot, log); err != nil {
		t.Errorf("a damaged file: %v", err)
	}
}

// The extension's Swift with the files of the app's Go. It notifies nobody.
func TestExtensionEnds(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Swift is on macOS")
	}
	if err := exec.Command("xcrun", "--sdk", "macosx", "--find", "swiftc").Run(); err != nil {
		t.Skip("no Swift compiler")
	}
	bin := filepath.Join(t.TempDir(), "run")
	src := filepath.Join("..", "..", "..", "..", "mobile", "ios", "PacketTunnel", "VPNEnding.swift")
	if out, err := exec.Command("xcrun", "--sdk", "macosx", "swiftc", "-o", bin, src, filepath.Join("testdata", "main.swift")).CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v\n%s", err, out)
	}
	run := func(t *testing.T, group string, steps ...string) string {
		t.Helper()
		out, err := exec.Command(bin, append([]string{group}, steps...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Split(strings.TrimSpace(string(out)), "\n"), " ; ")
	}
	want := func(t *testing.T, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("the extension answers %q, want %q", got, want)
		}
	}
	log := func() string { return "" }
	for _, c := range endCases {
		t.Run(strconv.Itoa(c.reason), func(t *testing.T) {
			group := t.TempDir()
			p := PathsIn(group)
			if err := handNotices(p); err != nil {
				t.Fatal(err)
			}
			end := "end:" + strconv.Itoa(c.reason)
			want(t, run(t, group, "begin", "up", end), "begin ; up ; "+c.says)
			checkExit(t, lastEnd(p, time.Time{}, log), c.is, false)
			// Nothing but this is written down.
			data, _ := os.ReadFile(p.End)
			var kept map[string]any
			_ = json.Unmarshal(data, &kept)
			for k := range kept {
				if k != "run" && k != "since" && k != "reason" {
					t.Errorf("vpn-end.json has %q", k)
				}
			}
			if c.says != saysNone {
				want(t, run(t, group, "begin", "up", end, "told"), "begin ; up ; "+c.says+" ; told")
				checkExit(t, lastEnd(p, time.Time{}, log), c.is, true)
				// The notification stands until the VPN is up again, however many
				// starts fail before.
				for range 2 {
					want(t, run(t, group, "begin"), "begin")
					if err := lastEnd(p, time.Time{}, log); err != nil {
						t.Errorf("a start that failed after it: %v", err)
					}
				}
				want(t, run(t, group, "begin", "up"), "begin ; up, takes the notification away")
				want(t, run(t, group, "begin", "up"), "begin ; up")
			}
		})
	}
	group := t.TempDir()
	p := PathsIn(group)
	// Without the app's texts there is nothing to say, but the app hears of it.
	want(t, run(t, group, "begin", "up", "end:11"), "begin ; up ; nothing")
	checkExit(t, lastEnd(p, time.Time{}, log), core.ErrVPNTaken, false)
	// Nor when the user wants none of them.
	endNoticesOff.Store(true)
	err := handNotices(p)
	endNoticesOff.Store(false)
	if err != nil {
		t.Fatal(err)
	}
	want(t, run(t, group, "begin", "up", "end:11"), "begin ; up ; nothing")
	checkExit(t, lastEnd(p, time.Time{}, log), core.ErrVPNTaken, false)
	want(t, run(t, group, "begin", "up"), "begin ; up")
	checkExit(t, lastEnd(p, time.Now().Add(-time.Hour), log), core.ErrVPNKilled, false)
	// Stopped while it started: the end stays.
	want(t, run(t, group, "begin", "end:1", "up"), "begin ; nothing ; up")
	checkExit(t, lastEnd(p, time.Time{}, log), core.ErrUserStop, false)
	// So does a notification of before, or of that end.
	want(t, run(t, group, "begin", "up", "end:11", "told"), "begin ; up ; nothing ; told")
	want(t, run(t, group, "begin", "end:1", "up"), "begin ; nothing ; up")
	checkExit(t, lastEnd(p, time.Time{}, log), core.ErrUserStop, false)
	want(t, run(t, group, "begin", "end:11", "told", "up"), "begin ; nothing ; told ; up")
	checkExit(t, lastEnd(p, time.Time{}, log), core.ErrVPNTaken, true)
	want(t, run(t, group, "begin", "up"), "begin ; up, takes the notification away")
	// A start that failed.
	want(t, run(t, group, "begin"), "begin")
	if err := lastEnd(p, time.Time{}, log); err != nil {
		t.Errorf("a start that failed: %v", err)
	}
	want(t, run(t, group, "front"), "0 1 0")
}
