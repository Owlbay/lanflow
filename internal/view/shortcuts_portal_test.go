package view

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// portal is the global shortcuts of a Wayland desktop as mygo 0.11.1 has them
// (GlobalShortcutModule and internal/linux/hotkey_portal.go). A change sends
// the desktop all the shortcuts, in two steps: a session, then BindShortcuts,
// where it asks about those it does not know. One registered after the second
// is in the next round, and yet reported without keys as this one ends.
type portal struct {
	mu    sync.Mutex
	regs  []*portalShortcut // in the order they were registered
	busy  bool              // a round is on its way
	stale bool              // changed since: another round follows
	sent  []string          // what BindShortcuts was called with; nil before
	known map[string]bool   // those the user allowed
	asked [][]string        // the questions the user saw
}

type portalShortcut struct {
	acc    string
	onKeys func(string)
	keys   string
	heard  bool // onKeys was called with keys; it is only with others
}

func (p *portal) changed() {
	if p.busy {
		p.stale = true
	} else if len(p.regs) > 0 {
		p.busy, p.stale, p.sent = true, false, nil
	}
}

func (p *portal) index(acc string) int {
	return slices.IndexFunc(p.regs, func(s *portalShortcut) bool { return s.acc == acc })
}

func (p *portal) RegisterWith(acc string, o mygo.GlobalShortcutOptions, _ func()) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.index(acc) >= 0 {
		return errors.New("already registered")
	}
	p.regs = append(p.regs, &portalShortcut{acc: acc, onKeys: o.OnKeys})
	p.changed()
	return nil
}

func (p *portal) Unregister(acc string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.index(acc); i >= 0 {
		p.regs = slices.Delete(p.regs, i, i+1)
		p.changed()
	}
}

func (p *portal) IsRegistered(acc string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.index(acc) >= 0
}

// report tells the shortcuts their keys, as the desktop has them now.
func (p *portal) report(keys func(acc string) (string, bool)) {
	p.mu.Lock()
	var calls []func()
	for _, s := range p.regs {
		if v, ok := keys(s.acc); ok && (!s.heard || s.keys != v) {
			s.keys, s.heard = v, true
			calls = append(calls, func() { s.onKeys(v) })
		}
	}
	p.mu.Unlock()
	for _, call := range calls {
		call()
	}
}

// bind goes on up to BindShortcuts, and reports what the user is asked about.
func (p *portal) bind() (question []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stale = false
	for _, s := range p.regs {
		p.sent = append(p.sent, s.acc)
		if !p.known[s.acc] {
			question = append(question, s.acc)
		}
	}
	if len(p.regs) == 0 {
		p.busy = false
	}
	return question
}

// close ends the round: with every shortcut allowed, or called off, which
// says of all that they have no keys.
func (p *portal) close(allow bool) {
	p.mu.Lock()
	sent := p.sent
	if allow {
		for _, acc := range sent {
			p.known[acc] = true
		}
	}
	p.busy = false
	p.mu.Unlock()
	p.report(func(acc string) (string, bool) {
		if allow && slices.Contains(sent, acc) {
			return "keys of " + acc, true
		}
		return "", true
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stale {
		p.changed()
	}
}

// run goes on until the desktop asks the user or has nothing left to do.
func (p *portal) run(t *testing.T) {
	t.Helper()
	for range 20 {
		p.mu.Lock()
		idle := !p.busy || p.sent != nil
		p.mu.Unlock()
		if idle {
			return
		}
		if q := p.bind(); len(q) > 0 {
			p.asked = append(p.asked, q)
			return
		}
		p.close(true)
	}
	t.Fatal("the desktop is never done")
}

func (p *portal) answer(t *testing.T, allow bool) {
	t.Helper()
	if !p.busy || p.sent == nil {
		t.Fatalf("no question is open, after %q", p.asked)
	}
	p.close(allow)
	p.run(t)
}

const (
	proxyKeys  = "CmdOrCtrl+Shift+S"
	tunKeys    = "CmdOrCtrl+Alt+T"
	tunKeys2   = "CmdOrCtrl+Alt+U"
	windowKeys = "CmdOrCtrl+Alt+L"
	otherKeys  = "CmdOrCtrl+Alt+M"
)

type portalTest struct {
	*testing.T
	api app.API
	b   *Background
	p   *portal
}

// newPortalTest is Lanflow on a Wayland desktop that has confirmed the
// shortcut of the system proxy.
func newPortalTest(t *testing.T) *portalTest {
	api := fake.NewInstant()
	set := api.Settings()
	set.GlobalShortcut = ""
	if err := api.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	pt := &portalTest{T: t, api: api}
	start := wayland(t, api)
	pt.b, _ = start()
	pt.p = &portal{known: map[string]bool{}}
	shortcutSystem = pt.p
	pt.record(model.ShortcutSystemProxy, proxyKeys)
	pt.p.answer(t, true)
	pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys})
	pt.p.asked = nil
	return pt
}

// record is the settings page: it registers, then saves, and the settings are
// followed.
func (pt *portalTest) record(action, acc string) {
	pt.Helper()
	if err := pt.b.SetShortcut(action, acc); err != nil {
		pt.Fatal(err)
	}
	if err := pt.api.SaveSettings(pt.api.Settings().WithShortcut(action, acc)); err != nil {
		pt.Fatal(err)
	}
	pt.b.keys.sync(pt.api.Settings(), true)
	pt.p.run(pt.T)
}

// save has the settings changed with nothing registered.
func (pt *portalTest) save(shortcuts map[string]string) {
	pt.Helper()
	set := pt.api.Settings()
	for action, acc := range shortcuts {
		set = set.WithShortcut(action, acc)
	}
	if err := pt.api.SaveSettings(set); err != nil {
		pt.Fatal(err)
	}
	pt.b.keys.sync(pt.api.Settings(), true)
}

func (pt *portalTest) asked(want ...string) {
	pt.Helper()
	var one [][]string
	for _, acc := range want {
		one = append(one, []string{acc})
	}
	if !slices.EqualFunc(pt.p.asked, one, slices.Equal) {
		pt.Fatalf("asked %q, want %q", pt.p.asked, one)
	}
}

// confirmed checks that just want is confirmed, and stays so, and registered.
func (pt *portalTest) confirmed(want map[string]string) {
	pt.Helper()
	got := func() map[string]string { return pt.api.UIState().ShortcutsConfirmed }
	for i := 0; i < 500 && !maps.Equal(got(), want); i++ {
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // what else an answer has done
	if !maps.Equal(got(), want) {
		pt.Fatalf("confirmed %v, want %v", got(), want)
	}
	for _, acc := range want {
		if !pt.p.IsRegistered(acc) {
			pt.Fatalf("%s is confirmed and not registered", acc)
		}
	}
}

func (pt *portalTest) state(want perm.State) {
	pt.Helper()
	if st := perm.System()[perm.Shortcuts].Query(context.Background()); st != want {
		pt.Fatalf("state %s, want %s", st, want)
	}
}

// A shortcut recorded while the desktop asks about another is asked about
// next, whatever the first answer, and its own answer is not the others'.
func TestWaylandRecordedWhileAsked(t *testing.T) {
	const proxy, tun, window = model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow
	for name, c := range map[string]struct {
		first, second bool
		want          map[string]string
		state         perm.State
	}{
		"second called off": {true, false, map[string]string{proxy: proxyKeys, tun: tunKeys}, perm.Denied},
		"first called off":  {false, true, map[string]string{proxy: proxyKeys, window: windowKeys}, perm.Denied},
		"both called off":   {false, false, map[string]string{proxy: proxyKeys}, perm.Denied},
		"both allowed":      {true, true, map[string]string{proxy: proxyKeys, tun: tunKeys, window: windowKeys}, perm.Allowed},
	} {
		t.Run(name, func(t *testing.T) {
			pt := newPortalTest(t)
			pt.record(tun, tunKeys)
			pt.record(window, windowKeys)
			pt.asked(tunKeys)
			pt.p.answer(t, c.first)
			pt.asked(tunKeys, windowKeys)
			pt.p.answer(t, c.second)
			pt.asked(tunKeys, windowKeys)
			pt.confirmed(c.want)
			pt.state(c.state)
			if n := len(pt.p.regs); n != len(c.want) {
				t.Fatalf("%d registered, want %d", n, len(c.want))
			}
		})
	}
}

// Other keys recorded for the action the desktop asks about: the question
// that is open counts for nothing, and the new keys get their own.
func TestWaylandChangedWhileAsked(t *testing.T) {
	for name, allow := range map[string]bool{"old one allowed": true, "old one called off": false} {
		t.Run(name, func(t *testing.T) {
			pt := newPortalTest(t)
			pt.record(model.ShortcutTUN, tunKeys)
			pt.record(model.ShortcutTUN, tunKeys2)
			pt.p.answer(t, allow)
			pt.asked(tunKeys, tunKeys2)
			pt.state(perm.NotAsked) // the new keys are asked about
			if pt.p.IsRegistered(tunKeys) {
				t.Fatal("the replaced keys are still registered")
			}
			pt.p.answer(t, true)
			pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys, model.ShortcutTUN: tunKeys2})
		})
	}
	t.Run("and back", func(t *testing.T) {
		pt := newPortalTest(t)
		pt.record(model.ShortcutTUN, tunKeys)
		pt.record(model.ShortcutTUN, tunKeys2)
		pt.record(model.ShortcutTUN, tunKeys)
		pt.p.answer(t, true)
		pt.asked(tunKeys)
		pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys, model.ShortcutTUN: tunKeys})
	})
	t.Run("cleared", func(t *testing.T) {
		pt := newPortalTest(t)
		pt.record(model.ShortcutTUN, tunKeys)
		pt.record(model.ShortcutTUN, "")
		pt.p.answer(t, true)
		pt.asked(tunKeys)
		pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys})
		if pt.p.IsRegistered(tunKeys) {
			t.Fatal("cleared, and registered")
		}
	})
}

// What is changed or cleared before its turn is never asked about; nor does
// it take the turn of others.
func TestWaylandQueuedShortcutChanges(t *testing.T) {
	const proxy, tun, window = model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow
	t.Run("changed", func(t *testing.T) {
		pt := newPortalTest(t)
		pt.record(tun, tunKeys)
		pt.record(window, windowKeys)
		pt.record(window, otherKeys)
		pt.p.answer(t, true)
		pt.asked(tunKeys, otherKeys)
		pt.p.answer(t, true)
		pt.asked(tunKeys, otherKeys)
		pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys, window: otherKeys})
	})
	for name, clear := range map[string]func(*portalTest){
		"cleared":                 func(pt *portalTest) { pt.record(window, "") },
		"cleared behind the page": func(pt *portalTest) { pt.save(map[string]string{window: ""}) },
	} {
		t.Run(name, func(t *testing.T) {
			pt := newPortalTest(t)
			pt.record(tun, tunKeys)
			pt.record(window, windowKeys)
			pt.record(model.ShortcutTestDelay, otherKeys)
			clear(pt)
			pt.p.answer(t, true)
			pt.asked(tunKeys, otherKeys)
			pt.p.answer(t, true)
			pt.asked(tunKeys, otherKeys)
			pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys, model.ShortcutTestDelay: otherKeys})
			pt.state(perm.Allowed)
		})
	}
	t.Run("the keys of the one asked about", func(t *testing.T) {
		pt := newPortalTest(t)
		pt.record(tun, tunKeys)
		pt.record(tun, "")
		pt.record(window, tunKeys)
		pt.record(window, "")
		pt.record(window, tunKeys)
		pt.p.answer(t, false)
		pt.asked(tunKeys, tunKeys)
		pt.p.answer(t, true)
		pt.confirmed(map[string]string{proxy: proxyKeys, window: tunKeys})
	})
}

// 启用 and 重试 of several ask about one after the other; 重试 is over with the
// last answer, or once the user wants none of them.
func TestWaylandEnableSeveral(t *testing.T) {
	const proxy, tun, window, delay = model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow, model.ShortcutTestDelay
	three := map[string]string{tun: tunKeys, window: windowKeys, delay: otherKeys}
	enable := func(pt *portalTest) {
		for _, action := range model.ShortcutActions {
			if acc := three[action]; acc != "" {
				if err := pt.b.SetShortcut(action, acc); err != nil {
					pt.Fatal(err)
				}
			}
		}
		pt.p.run(pt.T)
	}
	pt := newPortalTest(t)
	pt.save(three)
	pt.asked()
	enable(pt)
	enable(pt) // clicked again
	pt.asked(tunKeys)
	pt.p.answer(t, false)
	pt.p.answer(t, true)
	pt.p.answer(t, false)
	pt.asked(tunKeys, windowKeys, otherKeys)
	pt.confirmed(map[string]string{proxy: proxyKeys, window: windowKeys})
	pt.state(perm.Denied)

	retry := func() chan perm.State {
		pt.p.asked = nil
		over := make(chan perm.State, 1)
		go func() {
			st, _ := perm.System()[perm.Shortcuts].Request(context.Background())
			over <- st
		}()
		for i := 0; !pt.b.keys.pending(delay) && i < 500; i++ {
			time.Sleep(2 * time.Millisecond)
		}
		pt.p.run(t)
		return over
	}
	waits := func(over chan perm.State) {
		t.Helper()
		select {
		case st := <-over:
			t.Fatalf("over with a question open: %s", st)
		case <-time.After(50 * time.Millisecond):
		}
	}
	ends := func(over chan perm.State, want perm.State) {
		t.Helper()
		select {
		case st := <-over:
			if st != want {
				t.Fatalf("over: %s, want %s", st, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting")
		}
	}
	over := retry()
	pt.asked(tunKeys)
	pt.p.answer(t, true)
	pt.asked(tunKeys, otherKeys)
	waits(over)
	pt.p.answer(t, false)
	ends(over, perm.Denied)
	pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys, window: windowKeys})

	over = retry()
	waits(over)
	pt.record(delay, "")
	ends(over, perm.Allowed)
}

// A shortcut that waits for 启用 is over as the user clears it, not once the
// settings that lack it are saved.
func TestWaylandClearedBeforeSave(t *testing.T) {
	const tun = model.ShortcutTUN
	pt := newPortalTest(t)
	pt.save(map[string]string{tun: tunKeys})
	pt.state(perm.NotAsked)
	if err := pt.b.SetShortcut(tun, ""); err != nil {
		t.Fatal(err)
	}
	pt.state(perm.Allowed)
	pt.save(map[string]string{tun: ""})
	pt.state(perm.Allowed)
	pt.asked()

	// The same one again waits as it did.
	pt.save(map[string]string{tun: tunKeys})
	pt.state(perm.NotAsked)
}

// watchedAPI calls onSettings, while armed, each time the settings are read.
type watchedAPI struct {
	app.API
	onSettings func()
	armed      atomic.Bool
}

func (a *watchedAPI) Settings() model.Settings {
	if a.armed.CompareAndSwap(true, false) { // what onSettings does reads them too
		a.onSettings()
		a.armed.Store(true)
	}
	return a.API.Settings()
}

// While a refused shortcut is being cleared, whoever asks finds it refused or
// gone, never as one that waits for 启用: a request for the permission that ends
// with it would say so.
func TestWaylandNeverWaitsWhileCleared(t *testing.T) {
	const tun = model.ShortcutTUN
	pt := newPortalTest(t)
	var seen []perm.State
	api := &watchedAPI{API: pt.api, onSettings: func() {
		seen = append(seen, perm.System()[perm.Shortcuts].Query(context.Background()))
	}}
	pt.b.api = api // before the answer, which is still being saved as answer returns
	pt.record(tun, tunKeys)
	pt.p.answer(t, false)
	pt.state(perm.Denied)
	api.armed.Store(true)
	if err := pt.b.SetShortcut(tun, ""); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 || slices.Contains(seen, perm.NotAsked) {
		t.Errorf("seen %v", seen)
	}
	api.armed.Store(false)
	pt.state(perm.Allowed)
}

// A desktop that never answers: the others stay as they are, recording more
// does not wait, 重试 can be called off, and the next run asks nothing.
func TestWaylandNeverAnswers(t *testing.T) {
	const proxy, tun, window = model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow
	want := map[string]string{proxy: proxyKeys}
	pt := newPortalTest(t)
	pt.record(tun, tunKeys)
	pt.record(window, windowKeys)
	pt.record(window, otherKeys)
	pt.asked(tunKeys)
	pt.confirmed(want)
	pt.state(perm.NotAsked) // not refused: the page says that the desktop will ask
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		if st, _ := perm.System()[perm.Shortcuts].Request(ctx); st != perm.NotAsked {
			t.Fatalf("called off: %s", st)
		}
		cancel()
	}
	pt.p.run(t)
	pt.asked(tunKeys)
	pt.confirmed(want)

	pt.p = &portal{known: pt.p.known}
	shortcutSystem = pt.p
	pt.b = NewBackground(pt.api, BackgroundOptions{})
	pt.b.started = true
	pt.b.keys.sync(pt.api.Settings(), true)
	pt.p.run(t)
	pt.asked()
	pt.confirmed(want)
	if len(pt.p.regs) != 1 {
		t.Fatalf("%d registered", len(pt.p.regs))
	}
}

// The user takes one back in the desktop's own settings, with no question open.
func TestWaylandOneTakenBack(t *testing.T) {
	pt := newPortalTest(t)
	pt.record(model.ShortcutTUN, tunKeys)
	pt.p.answer(t, true)
	pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys, model.ShortcutTUN: tunKeys})
	pt.p.report(func(acc string) (string, bool) { return "", acc == proxyKeys })
	pt.confirmed(map[string]string{model.ShortcutTUN: tunKeys})
	pt.state(perm.Denied)
}

// Nothing new is registered while the desktop has yet to answer about those
// it had confirmed, nor one of those while it asks: it would be reported
// without keys for not being in that round.
func TestWaylandConfirmedAndNewTakeTurns(t *testing.T) {
	const proxy, tun = model.ShortcutSystemProxy, model.ShortcutTUN
	both := map[string]string{proxy: proxyKeys, tun: tunKeys}
	pt := newPortalTest(t)
	pt.record(proxy, "")
	if err := pt.b.SetShortcut(proxy, proxyKeys); err != nil {
		t.Fatal(err)
	}
	pt.save(map[string]string{proxy: proxyKeys})
	pt.p.bind() // sent without the next one
	if err := pt.b.SetShortcut(tun, tunKeys); err != nil {
		t.Fatal(err)
	}
	pt.save(map[string]string{tun: tunKeys})
	pt.p.close(true)
	pt.p.run(t)
	pt.asked(tunKeys)

	pt.record(proxy, "")
	pt.record(proxy, proxyKeys)
	if pt.p.IsRegistered(proxyKeys) {
		t.Fatal("registered into the open question")
	}
	pt.p.answer(t, true)
	pt.asked(tunKeys)
	pt.confirmed(both)
	pt.state(perm.Allowed)
}

// The settings page registers a shortcut, and then its save waits its turn:
// settings that change meanwhile for another reason still have the old one.
func TestWaylandChangeBeforeSave(t *testing.T) {
	const proxy, tun, window = model.ShortcutSystemProxy, model.ShortcutTUN, model.ShortcutWindow
	t.Run("answered after", func(t *testing.T) {
		pt := newPortalTest(t)
		for action, acc := range map[string]string{tun: tunKeys, window: windowKeys} { // one is asked about, one queues
			if err := pt.b.SetShortcut(action, acc); err != nil {
				t.Fatal(err)
			}
		}
		pt.b.keys.sync(pt.api.Settings(), true)
		pt.save(map[string]string{tun: tunKeys, window: windowKeys})
		pt.p.run(t)
		pt.p.answer(t, true)
		pt.p.answer(t, true)
		pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys, window: windowKeys})
	})
	t.Run("answered before", func(t *testing.T) {
		pt := newPortalTest(t)
		if err := pt.b.SetShortcut(tun, tunKeys); err != nil {
			t.Fatal(err)
		}
		pt.p.run(t)
		pt.p.answer(t, true)
		pt.b.keys.sync(pt.api.Settings(), true)
		pt.save(map[string]string{tun: tunKeys})
		for i := 0; pt.api.UIState().ShortcutsConfirmed[tun] == "" && i < 500; i++ {
			time.Sleep(2 * time.Millisecond)
		}
		pt.b.keys.sync(pt.api.Settings(), true) // the answer is a change of theirs too
		pt.p.run(t)
		pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys})
		pt.asked(tunKeys)
	})
	t.Run("replacing one, not saved", func(t *testing.T) {
		pt := newPortalTest(t)
		pt.record(tun, tunKeys)
		pt.p.answer(t, true)
		pt.confirmed(map[string]string{proxy: proxyKeys, tun: tunKeys})
		if err := pt.b.SetShortcut(tun, otherKeys); err != nil {
			t.Fatal(err)
		}
		pt.p.run(t)
		pt.p.answer(t, true)
		pt.b.keys.sync(pt.api.Settings(), true) // the save failed
		if pt.p.IsRegistered(otherKeys) {
			t.Error("bound to what the settings do not have")
		}
	})
}

// 启用 asks through 授权: of one that waits, though others are bound.
func TestWaylandUnasked(t *testing.T) {
	pt := newPortalTest(t)
	pt.state(perm.Allowed)
	pt.save(map[string]string{model.ShortcutTUN: tunKeys})
	pt.state(perm.NotAsked)
	over := make(chan perm.State, 1)
	go func() {
		st, _ := perm.System()[perm.Shortcuts].Request(context.Background())
		over <- st
	}()
	for i := 0; !pt.b.keys.asking() && i < 500; i++ {
		time.Sleep(2 * time.Millisecond)
	}
	pt.p.run(t)
	pt.asked(tunKeys)
	pt.p.answer(t, true)
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
	pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys, model.ShortcutTUN: tunKeys})
	pt.state(perm.Allowed)
}

// A second one recorded while the first is still being saved: the save of the
// first does not take it away.
func TestWaylandRecordedTwiceBeforeSave(t *testing.T) {
	const tun = model.ShortcutTUN
	pt := newPortalTest(t)
	for _, acc := range []string{tunKeys, otherKeys} {
		if err := pt.b.SetShortcut(tun, acc); err != nil {
			t.Fatal(err)
		}
		pt.p.run(t)
	}
	pt.save(map[string]string{tun: tunKeys})
	pt.save(map[string]string{tun: otherKeys})
	pt.p.answer(t, true) // about the first, which is replaced
	pt.p.answer(t, true)
	pt.confirmed(map[string]string{model.ShortcutSystemProxy: proxyKeys, tun: otherKeys})
	pt.state(perm.Allowed)
}
