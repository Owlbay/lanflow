package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// fakeWiFi is the network the machine is on, and counts who asks its name.
type fakeWiFi struct {
	mu       sync.Mutex
	ssid     string
	err      error
	needsVPN bool
	reads    int
}

func onWiFi(h *harness, ssid string) *fakeWiFi {
	w := &fakeWiFi{ssid: ssid}
	h.s.d.wifi = func(context.Context) (string, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.reads++
		if w.needsVPN {
			return "", netinfo.ErrNoVPN
		}
		return w.ssid, w.err
	}
	h.s.d.wifiNeedsVPN = func(context.Context) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.needsVPN
	}
	return w
}

func (w *fakeWiFi) join(ssid string) { w.set(func() { w.ssid = ssid }) }

func (w *fakeWiFi) set(fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fn()
}

func (w *fakeWiFi) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reads
}

// officeRule has the network Office use a subscription of its own, and returns
// its ID and that of the one in use now.
func officeRule(t *testing.T, h *harness) (office, home string) {
	t.Helper()
	office, home = officeSub(t, h)
	save(t, h, func(s *model.Settings) {
		s.SSIDRules = []model.SSIDRule{{SSID: "Office", SubscriptionID: office}}
	})
	h.s.wg.Wait() // the look at the network that follows, before the test changes it
	return office, home
}

func officeSub(t *testing.T, h *harness) (office, home string) {
	t.Helper()
	sub, _ := h.store.Put(model.Subscription{Name: "办公", Source: "url", URL: "https://example.com/office"})
	must(t, h.store.SetContent(sub.ID, []byte("proxies: []\n")))
	return sub.ID, h.s.Status().CurrentSubscription
}

// everyLook is everything that looks at the network again.
func everyLook(h *harness) {
	_ = h.s.RefreshNetwork()
	h.s.NetworkChanged()
	h.s.runPendingRecheck()
	h.s.recheck()
	h.s.SetBackground(true)
	h.s.SetBackground(false)
	h.s.feat2Tick()
	h.s.wifiCheck()
}

func using(h *harness, id string) func() bool {
	return func() bool { return h.s.Status().CurrentSubscription == id }
}

// TestNoRulesReadNoWiFiName: the name is the user's location, so without a
// rule it is not read, whatever happens, nor asked for.
func TestNoRulesReadNoWiFiName(t *testing.T) {
	for _, phone := range []bool{false, true} {
		if phone {
			asPhone(t)
		}
		h, f := permHarness(t, perm.Allowed)
		w := onWiFi(h, "Office")
		must(t, h.s.StartCore())
		everyLook(h)
		f.Set(perm.Location, perm.Blocked)
		h.s.recheckPermissions()
		f.Set(perm.Location, perm.Allowed) // which sets off what waits for it
		h.s.recheckPermissions()
		save(t, h, func(s *model.Settings) { s.ProbeExits = !s.ProbeExits })
		everyLook(h)
		h.s.Shutdown() // and waits for what is still in the background
		if n := w.count(); n != 0 {
			t.Fatalf("phone %v: read %d times without a rule", phone, n)
		}
		if ssid := h.s.NetInfo().SSID; ssid != "" {
			t.Fatalf("the network is known as %q", ssid)
		}
	}
}

// TestLastRuleEndsReading: the name goes with the last rule.
func TestLastRuleEndsReading(t *testing.T) {
	h, _ := permHarness(t, perm.Allowed)
	w := onWiFi(h, "Cafe")
	officeRule(t, h)
	if !waitFor(func() bool { return h.s.NetInfo().SSID == "Cafe" }) {
		t.Fatal("not read with a rule")
	}
	save(t, h, func(s *model.Settings) { s.SSIDRules = nil })
	if !waitFor(func() bool { return h.s.NetInfo().SSID == "" }) {
		t.Fatal("still known without a rule")
	}
	n := w.count()
	everyLook(h)
	h.s.Shutdown()
	if w.count() != n {
		t.Fatal("still read without a rule")
	}
}

// TestAndroidLeavesWiFiRules: rules that came from another device stay in the
// settings and do nothing.
func TestAndroidLeavesWiFiRules(t *testing.T) {
	asPhone(t)
	onAndroid = func() bool { return true }
	h, _ := permHarness(t, perm.Allowed)
	w := onWiFi(h, "Office")
	office, home := officeRule(t, h)
	everyLook(h)
	if _, err := h.s.CurrentWiFi(); err == nil {
		t.Error("the name can be asked for")
	}
	h.s.Shutdown()
	if n := w.count(); n != 0 {
		t.Errorf("read %d times", n)
	}
	if !using(h, home)() {
		t.Error("the rule was applied")
	}
	set, _, err := readSettings(h.dir, h.s.vault.Load())
	if err != nil || len(set.SSIDRules) != 1 || set.SSIDRules[0].SubscriptionID != office {
		t.Errorf("the rules are %+v, %v", set.SSIDRules, err)
	}
}

// TestWiFiChangedWhileAway: iOS says nothing of a network that changed while
// Lanflow was suspended; coming back applies the rule, once.
func TestWiFiChangedWhileAway(t *testing.T) {
	asPhone(t)
	h, _ := permHarness(t, perm.NotNeeded)
	w := onWiFi(h, "Home")
	must(t, h.s.StartCore())
	office, home := officeRule(t, h)
	if !waitFor(func() bool { return h.s.NetInfo().SSID == "Home" }) {
		t.Fatal("not read")
	}
	h.s.TakeNotices()

	h.s.SetBackground(true)
	n := w.count()
	w.join("Office")
	h.s.recheck()
	if w.count() != n || !using(h, home)() {
		t.Fatal("looked while Lanflow was away")
	}
	h.s.SetBackground(false)
	h.s.recheck() // the network change comes in at the same time
	if !waitFor(using(h, office)) {
		t.Fatal("not switched on coming back")
	}
	// The user picks another one: that stays, however often they come back.
	must(t, h.s.UseSubscription(home))
	for range 3 {
		h.s.SetBackground(true)
		h.s.SetBackground(false)
	}
	h.s.wifiCheck()
	h.s.Shutdown()
	if !using(h, home)() {
		t.Fatal("switched again on the same network")
	}
	switched := 0
	for _, n := range h.s.TakeNotices() {
		if n.Event == EvWiFiSwitched {
			switched += max(n.Count, 1)
		}
	}
	if switched != 1 {
		t.Fatalf("switched %d times", switched)
	}
}

// TestWiFiRulesWaitForPermission: without the permission the name is not read
// and nothing prompts; once it is given the rule applies by itself.
func TestWiFiRulesWaitForPermission(t *testing.T) {
	h, f := permHarness(t, perm.NotAsked)
	w := onWiFi(h, "Office")
	office, home := officeRule(t, h)
	// The page the rule was made on says that it has no effect.
	time.Sleep(50 * time.Millisecond)
	if _, ok := h.s.standing(EvAuthNeeded); ok {
		t.Fatal("the user is told twice")
	}
	h.s.recheck()
	if n := stands(t, h, EvAuthNeeded); n.Subject != string(perm.Location) {
		t.Fatalf("notice %+v", n)
	}
	if w.count() != 0 || len(f.Requests()) != 0 || !using(h, home)() {
		t.Fatalf("read %d times, asked for %v", w.count(), f.Requests())
	}
	f.Set(perm.Location, perm.Allowed)
	h.s.recheckPermissions() // the user is back from the system settings
	if !waitFor(using(h, office)) {
		t.Fatal("the rule does not apply once allowed")
	}
	withdrawn(t, h, EvAuthNeeded)
}

// TestPendingLocationGoesWithTheRules: nothing misses it without them.
func TestPendingLocationGoesWithTheRules(t *testing.T) {
	h, _ := permHarness(t, perm.Blocked)
	onWiFi(h, "Office")
	officeRule(t, h)
	h.s.recheck()
	stands(t, h, EvAuthNeeded)
	save(t, h, func(s *model.Settings) { s.SSIDRules = nil })
	withdrawn(t, h, EvAuthNeeded)
}

// TestCurrentWiFi: a click reads the name with the permission alone, and the
// first rule waits for the next network as the others do.
func TestCurrentWiFi(t *testing.T) {
	h, f := permHarness(t, perm.Blocked)
	w := onWiFi(h, "Office")
	var auth *AuthError
	if _, err := h.s.CurrentWiFi(); !errors.As(err, &auth) || auth.Permission != perm.Location || w.count() != 0 {
		t.Fatalf("err = %v, read %d times", err, w.count())
	}
	f.Set(perm.Location, perm.Allowed)
	if ssid, err := h.s.CurrentWiFi(); ssid != "Office" || err != nil {
		t.Fatalf("%q, %v", ssid, err)
	}
	office, home := officeRule(t, h)
	if !waitFor(func() bool { return h.s.NetInfo().SSID == "Office" }) {
		t.Fatal("not read with a rule")
	}
	h.s.wifiCheck()
	if !using(h, home)() {
		t.Fatal("switched on the network the rule was made on")
	}
	w.join("Home")
	h.s.recheck()
	w.join("Office")
	h.s.recheck()
	if !using(h, office)() {
		t.Fatal("not switched on joining it")
	}
	for _, err := range []error{netinfo.ErrNoNetwork, netinfo.ErrNotYet} { // as off Wi-Fi
		w.set(func() { w.ssid, w.err = "", err })
		if ssid, err := h.s.CurrentWiFi(); ssid != "" || err != nil {
			t.Fatalf("%q, %v", ssid, err)
		}
	}
	w.set(func() { w.err = errors.New("boom") })
	if _, err := h.s.CurrentWiFi(); err == nil || err.Error() != "读不到 Wi-Fi 名称" {
		t.Fatalf("err = %v", err)
	}
}

// TestManualChoiceOutlivesABreak: Wi-Fi turned off and on, or the machine
// asleep, and back on the same network is no other network, so what the user
// picked there stays. A cable in between is one.
func TestManualChoiceOutlivesABreak(t *testing.T) {
	const same, renewed = "fd00::1/64", "fd00::2/64" // a new temporary address
	for _, c := range []struct {
		name   string
		during error // how the name reads meanwhile; nil is a cable
		src    string
		v6     string
		again  bool
	}{
		{"off and on", netinfo.ErrNoNetwork, srcNetwork, renewed, false},
		{"off and on, then a refresh", netinfo.ErrNoNetwork, srcNetwork, same, true},
		{"asleep", netinfo.ErrNoNetwork, srcWake, same, false},
		{"asleep, another address", netinfo.ErrNoNetwork, srcWake, renewed, false},
		{"joining for a while", netinfo.ErrNotYet, srcWake, renewed, false},
		{"a cable", nil, srcWake, renewed, false},
	} {
		h, _ := permHarness(t, perm.Allowed)
		w := onWiFi(h, "Home")
		up, v6 := true, same
		h.s.d.netinfo = func(context.Context) (model.NetInfo, error) {
			if !up {
				return model.NetInfo{}, errors.New("no network")
			}
			return model.NetInfo{LANIP: "192.168.1.23", Interface: "wlan0", Gateway: "192.168.1.1"}, nil
		}
		h.s.nw.ifaceSrc = func() map[string]string {
			if !up {
				return map[string]string{}
			}
			return map[string]string{"wlan0": "192.168.1.23/24," + v6}
		}
		event := func(src string) {
			h.s.systemChanged(src, "")
			h.s.runPendingRecheck()
			h.s.feat2Tick()
		}
		office, home := officeRule(t, h)
		noted(t, h, "Home")
		event(srcWake)
		w.join("Office")
		event(srcWake)
		if !using(h, office)() {
			t.Fatalf("%s: the rule does not apply", c.name)
		}
		must(t, h.s.UseSubscription(home))

		up = c.during == nil
		w.set(func() { w.ssid, w.err = "", c.during })
		event(c.src)
		if ssid := h.s.NetInfo().SSID; ssid != "" {
			t.Errorf("%s: still on %q", c.name, ssid)
		}
		up, v6 = true, c.v6
		w.set(func() { w.ssid, w.err = "Office", nil })
		event(srcNetwork)
		if c.again {
			must(t, h.s.RefreshNetwork())
		}
		h.s.Shutdown()
		if kept := using(h, home)(); kept != (c.during != nil) {
			t.Errorf("%s: the manual choice stays: %v", c.name, kept)
		}
	}
}

// noted waits till ssid is the network the rules know the machine on.
func noted(t *testing.T, h *harness, ssid string) {
	t.Helper()
	st := feat2(h.s)
	if !waitFor(func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.wifiInit && st.lastSSID == ssid
	}) {
		t.Fatalf("%q is not noted: %q", ssid, st.lastSSID)
	}
}

// firstRules are the ways the first rules come other than 添加规则…: come has
// Office, which the machine is on, use the subscription office.
var firstRules = map[string]func(t *testing.T, st perm.State) (h *harness, f *perm.Fake, w *fakeWiFi, come func(), office, home string){
	"the default": func(t *testing.T, st perm.State) (*harness, *perm.Fake, *fakeWiFi, func(), string, string) {
		h, f := permHarness(t, st)
		w := onWiFi(h, "Office")
		office, home := officeSub(t, h)
		return h, f, w, func() { save(t, h, func(s *model.Settings) { s.SSIDDefaultSub = office }) }, office, home
	},
	"a sync": func(t *testing.T, st perm.State) (*harness, *perm.Fake, *fakeWiFi, func(), string, string) {
		h, _, dir := syncHarness(t)
		f := perm.NewFake(st)
		h.s.d.perms = f.Items()
		w := onWiFi(h, "Office")
		office, home := officeSub(t, h)
		must(t, h.s.SetConfigSync(model.SyncFolder, dir, ""))
		return h, f, w, func() {
			writeExternal(t, dir, func(d *syncfile.Doc) {
				d.Settings.SSIDRules = []model.SSIDRule{{SSID: "Office", SubscriptionID: office}}
			})
			step(h)
			mustConfirm(t, h, model.SyncUnverifiedUnsigned)
			if len(h.s.Settings().SSIDRules) != 1 {
				t.Fatal("no rule came")
			}
		}, office, home
	},
}

// TestFirstRulesAreForTheNextNetwork: with the permission given, the first
// rules only note the network the machine is on, wherever they come from.
func TestFirstRulesAreForTheNextNetwork(t *testing.T) {
	for name, setUp := range firstRules {
		h, _, w, come, office, home := setUp(t, perm.Allowed)
		must(t, h.s.RefreshNetwork())
		h.s.recheck()
		come()
		noted(t, h, "Office")
		h.s.recheck()
		if !using(h, home)() {
			t.Fatalf("%s: switched at once", name)
		}
		w.set(func() { w.ssid, w.err = "", nil }) // a cable
		h.s.recheck()
		w.join("Office")
		h.s.recheck()
		if !using(h, office)() {
			t.Fatalf("%s: not switched on joining it", name)
		}
	}
}

// TestFirstRulesBesideALook: a look at the network that comes while the first
// rules are being saved finds them new too, and only notes the network.
func TestFirstRulesBesideALook(t *testing.T) {
	h, _ := permHarness(t, perm.Allowed)
	onWiFi(h, "Office")
	office, home := officeSub(t, h)
	looked := make(chan struct{})
	var once sync.Once
	off := h.s.OnChange(func(tp Topic) {
		if tp != TopicSettings { // told as soon as the rules are there
			return
		}
		once.Do(func() {
			go func() { // it would wait for the save to switch
				defer close(looked)
				h.s.wifiCheck()
			}()
			noted(t, h, "Office")
		})
	})
	defer off()
	save(t, h, func(s *model.Settings) { s.SSIDDefaultSub = office })
	<-looked
	h.s.recheck()
	if !using(h, home)() {
		t.Fatal("switched at once")
	}
}

// TestFirstRulesApplyOnceAllowed: without the permission the settings say that
// the first rules do nothing, though nothing prompts and nothing is 待授权;
// once it is given they apply to the network the machine is on.
func TestFirstRulesApplyOnceAllowed(t *testing.T) {
	location := func(h *harness) (st PermissionStatus) {
		for _, p := range h.s.Permissions() {
			if p.ID == perm.Location {
				st = p
			}
		}
		return st
	}
	for name, setUp := range firstRules {
		h, f, w, come, office, home := setUp(t, perm.NotAsked)
		h.s.recheckPermissions()
		if st := location(h); st.ID != "" {
			t.Errorf("%s: listed without a rule: %+v", name, st)
		}
		var told atomic.Bool // the window reads the permissions again when told to
		h.s.OnChange(func(topic Topic) {
			if topic == TopicPerms && location(h).Needed {
				told.Store(true)
			}
		})
		come()
		if !waitFor(func() bool { return told.Load() }) {
			t.Fatalf("%s: the window is not told: %+v", name, location(h))
		}
		if _, pending := h.s.standing(EvAuthNeeded); pending || len(f.Requests()) > 0 || w.count() > 0 || !using(h, home)() {
			t.Fatalf("%s: pending %v, asked for %v, read %d times", name, pending, f.Requests(), w.count())
		}
		f.Set(perm.Location, perm.Allowed)
		h.s.recheckPermissions()
		if !waitFor(using(h, office)) {
			t.Fatalf("%s: not applied once allowed", name)
		}
		if st := location(h); st.Needed {
			t.Errorf("%s: %+v", name, st)
		}
	}
}

// TestFirstRulesOffline: what the machine is on when the first rule comes may
// not be known; the one it is joining is still that, and one that comes after
// no network is the next.
func TestFirstRulesOffline(t *testing.T) {
	for err, switches := range map[error]bool{netinfo.ErrNoNetwork: true, netinfo.ErrNotYet: false, errors.New("broken"): false} {
		h, _ := permHarness(t, perm.Allowed)
		w := onWiFi(h, "")
		w.set(func() { w.err = err })
		office, _ := officeRule(t, h)
		if !waitFor(func() bool { return w.count() > 0 }) {
			t.Fatal("not read")
		}
		h.s.wifiCheck()
		w.set(func() { w.ssid, w.err = "Office", nil })
		h.s.recheck()
		if using(h, office)() != switches {
			t.Errorf("%v: switched %v", err, !switches)
		}
	}
}

// TestRulesMadeAgainApplyOnceAllowed: the network the former rules ran for does
// not count for new ones.
func TestRulesMadeAgainApplyOnceAllowed(t *testing.T) {
	h, f := permHarness(t, perm.Allowed)
	onWiFi(h, "Office")
	office, _ := officeRule(t, h)
	noted(t, h, "Office")
	save(t, h, func(s *model.Settings) { s.SSIDRules = nil })
	f.Set(perm.Location, perm.Blocked)
	h.s.recheckPermissions()
	save(t, h, func(s *model.Settings) { s.SSIDRules = []model.SSIDRule{{SSID: "Office", SubscriptionID: office}} })
	st := feat2(h.s)
	if !waitFor(func() bool { st.mu.Lock(); defer st.mu.Unlock(); return !st.wifiFirst }) {
		t.Fatal("still for the next network")
	}
	f.Set(perm.Location, perm.Allowed)
	h.s.recheckPermissions()
	if !waitFor(using(h, office)) {
		t.Fatal("not applied")
	}
}

// TestUntoldNetworkIsLookedAtAgain: Windows says that it is connected after the
// address is there, with an event that finds nothing else changed.
func TestUntoldNetworkIsLookedAtAgain(t *testing.T) {
	h, _ := permHarness(t, perm.Allowed)
	w := onWiFi(h, "Home")
	office, _ := officeRule(t, h)
	noted(t, h, "Home")
	h.s.nw.ifaceSrc = func() map[string]string { return map[string]string{"wlan0": "192.168.1.23/24"} }
	event := func() { h.s.NetworkChanged(); h.s.runPendingRecheck() }
	event()
	w.set(func() { w.ssid, w.err = "", netinfo.ErrNotYet })
	h.s.recheck()
	w.set(func() { w.ssid, w.err = "Office", nil })
	event()
	if !using(h, office)() {
		t.Fatal("the rule does not apply")
	}
	n := w.count()
	event()
	if w.count() != n {
		t.Fatal("read again though it is known")
	}
}

// TestWiFiNeedsVPN: iOS tells the name after the first connection only.
func TestWiFiNeedsVPN(t *testing.T) {
	asPhone(t)
	h, _ := permHarness(t, perm.NotNeeded)
	w := onWiFi(h, "Office")
	w.set(func() { w.needsVPN = true })
	h.s.wifiCheck()
	if !h.s.NetInfo().WiFiNeedsVPN {
		t.Fatal("not told without a rule")
	}
	if _, err := h.s.CurrentWiFi(); err == nil || err.Error() != "先连接一次，才能读取 Wi-Fi 名称" {
		t.Fatalf("err = %v", err)
	}
	office, _ := officeRule(t, h)
	w.set(func() { w.needsVPN = false })
	must(t, h.s.StartCore())
	if !waitFor(func() bool { return !h.s.NetInfo().WiFiNeedsVPN && using(h, office)() }) {
		t.Fatalf("after connecting: %+v", h.s.NetInfo())
	}
	h.s.recheck()
	if h.s.NetInfo().SSID != "Office" {
		t.Fatal("a look at the network forgets the name")
	}
}
