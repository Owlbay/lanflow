package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
)

// askWindow is a window in front with a request to change the configuration.
func askWindow(t *testing.T) (api *fake.Fake, s *Shell, tt *ui.Tester, k *askClockStub, answers *[]string) {
	api, s, tt = newSketch(t)
	live(tt)
	toFront(s, tt, true)
	k, answers = minute(), new([]string)
	return api, s, tt, k, answers
}

func (k *askClockStub) asks(s *Shell, answers *[]string) (id string) {
	s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Clock: k}, func(a string) { *answers = append(*answers, a) })
	asks := s.book.AgentAsks()
	return asks[len(asks)-1].ID
}

// overAsk is what else the window may show, by what opens it.
var overAsk = map[string]func(api *fake.Fake, s *Shell){
	"recovery": func(api *fake.Fake, _ *Shell) { api.SetPendingRecovery(true) },
	"feedback": func(_ *fake.Fake, s *Shell) { s.OpenFeedback("") },
	"update": func(_ *fake.Fake, s *Shell) {
		withUpdate(s, &fakeAppUpdate{version: "0.2.0", notes: "- 修复"}, nil).CheckAppUpdate(true, nil)
		s.showUpdateNotes()
	},
	"search": func(_ *fake.Fake, s *Shell) { s.OpenSearch() },
}

// TestAgentDialogOnTop: a request's dialog is over whatever else the window
// shows, whichever came first: it is there to be answered.
func TestAgentDialogOnTop(t *testing.T) {
	for name, open := range overAsk {
		t.Run(name, func(t *testing.T) {
			api, s, tt, k, answers := askWindow(t)
			open(api, s)
			after(tt, time.Second)
			if p, _ := panelOf(tt); p == nil {
				t.Fatalf("nothing else shows: %q", tt.Texts())
			}
			k.asks(s, answers)
			after(tt, time.Second)
			click(t, tt, "处理…")
			after(tt, time.Second)
			if f, _ := focused(tt); f.Name != "拒绝" {
				t.Errorf("the focus is on %+v", f)
			}
			click(t, tt, "始终允许")
			after(tt, time.Second)
			if !slices.Equal(*answers, []string{"always"}) {
				t.Fatalf("answers %q", *answers)
			}
			if p, _ := panelOf(tt); p == nil {
				t.Error("what was open is gone")
			}

			// The other way round.
			api, s, tt, k, answers = askWindow(t)
			s.Open(openAsk + k.asks(s, answers))
			after(tt, time.Second)
			open(api, s)
			after(tt, time.Second)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if !slices.Equal(*answers, []string{"deny"}) {
				t.Fatalf("return in the dialog on top: answers %q", *answers)
			}
		})
	}
}

// TestAgentDialogAnew: one that comes up in place of what the user was at does
// not take what was meant for that, and one that was behind another window not
// what brought it back.
func TestAgentDialogAnew(t *testing.T) {
	api, s, tt, k, answers := askWindow(t)
	api.SetPendingRecovery(true)
	after(tt, time.Second)
	s.Open(openAsk + k.asks(s, answers))
	tt.Frame()
	tt.Frame()
	for range 2 {
		tt.Key(0, ui.KeyEnter) // for the recovery prompt
		pass(tt, 120*time.Millisecond)
	}
	if len(*answers) != 0 {
		t.Fatalf("answered %q by what was for the recovery prompt", *answers)
	}

	_, s, tt, k, answers = askWindow(t)
	s.Open(openAsk + k.asks(s, answers))
	after(tt, time.Second)
	toFront(s, tt, false)
	tt.SetWindowActive(true)
	s.setActive(true)
	tt.Frame()
	pass(tt, 200*time.Millisecond)
	click(t, tt, "始终允许")
	tt.Frame()
	if len(*answers) != 0 {
		t.Fatalf("answered %q as the window came back", *answers)
	}
	pass(tt, 400*time.Millisecond)
	click(t, tt, "始终允许")
	tt.Frame()
	if !slices.Equal(*answers, []string{"always"}) {
		t.Fatalf("answers %q after half a second", *answers)
	}
}

// TestAgentPressHeld: a press that began while the dialog does not answer yet
// counts for nothing once it is let go, nor does a key held down, whenever that
// began; pressed anew they do.
func TestAgentPressHeld(t *testing.T) {
	const early, late = 300 * time.Millisecond, 300 * time.Millisecond
	at := func(tt *ui.Tester, label string) (x, y float32) {
		r := button(t, tt, label)
		return r.X + r.W/2, r.Y + r.H/2
	}
	held := func(key ui.Key) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			tt.KeyDown(key)
			for range 15 {
				pass(tt, 40*time.Millisecond)
				tt.KeyRepeat(0, key)
				tt.Frame()
			}
			tt.KeyUp(key)
		}
	}
	since := func(key ui.Key) func(tt *ui.Tester) { // held since before the dialog came
		return func(tt *ui.Tester) {
			for range 15 {
				pass(tt, 40*time.Millisecond)
				tt.KeyRepeat(0, key)
				tt.Frame()
			}
			tt.KeyUp(key)
		}
	}
	for name, c := range map[string]struct {
		hold  func(tt *ui.Tester)
		again func(tt *ui.Tester)
		want  string
	}{
		"mouse": {func(tt *ui.Tester) {
			x, y := at(tt, "始终允许")
			tt.Press(x, y)
			pass(tt, late)
			tt.Release(x, y)
		}, func(tt *ui.Tester) { click(t, tt, "始终允许") }, "always"},
		"mouse beside": {func(tt *ui.Tester) {
			tt.Press(8, 300)
			pass(tt, late)
			tt.Release(8, 300)
		}, func(tt *ui.Tester) { tt.ClickAt(8, 300) }, "deny"},
		"space": {func(tt *ui.Tester) {
			tt.KeyDown(ui.KeySpace)
			pass(tt, late)
			tt.KeyUp(ui.KeySpace)
		}, func(tt *ui.Tester) { tt.Key(0, ui.KeySpace) }, "deny"},
		"space held":   {held(ui.KeySpace), func(tt *ui.Tester) { tt.Key(0, ui.KeySpace) }, "deny"},
		"return held":  {held(ui.KeyEnter), func(tt *ui.Tester) { tt.Key(0, ui.KeyEnter) }, "deny"},
		"esc held":     {held(ui.KeyEscape), func(tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }, "deny"},
		"return since": {since(ui.KeyEnter), func(tt *ui.Tester) { tt.Key(0, ui.KeyEnter) }, "deny"},
		"space since":  {since(ui.KeySpace), func(tt *ui.Tester) { tt.Key(0, ui.KeySpace) }, "deny"},
	} {
		t.Run(name, func(t *testing.T) {
			_, s, tt, k, answers := askWindow(t)
			s.Open(openAsk + k.asks(s, answers))
			tt.Frame()
			tt.Frame()
			pass(tt, early)
			c.hold(tt)
			tt.Frame()
			tt.Frame()
			if len(*answers) != 0 || !tt.HasText("始终允许") {
				t.Fatalf("answered %q: %q", *answers, tt.Texts())
			}
			if f, _ := focused(tt); f.Name != "拒绝" {
				t.Errorf("the focus is on %+v", f)
			}
			c.again(tt)
			tt.Frame()
			if !slices.Equal(*answers, []string{c.want}) {
				t.Fatalf("pressed anew: answers %q", *answers)
			}
		})
	}
}

// TestAgentReturnHeldOpens: the return key that opened the dialog, still held,
// does not refuse the request.
func TestAgentReturnHeldOpens(t *testing.T) {
	_, s, tt, k, answers := askWindow(t)
	id := k.asks(s, answers)
	after(tt, time.Second)
	s.post(func() { s.openAsk(id, false) })
	tt.Frame()
	tt.Frame()
	for range 5 {
		tt.KeyRepeat(0, ui.KeyEnter)
		tt.Frame()
	}
	if len(*answers) != 0 {
		t.Fatalf("answered %q", *answers)
	}
	tt.KeyUp(ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !slices.Equal(*answers, []string{"deny"}) {
		t.Fatalf("answers %q", *answers)
	}
}

// TestAgentLinkStill: what a link, a click on a notification or the command line
// opens does not take an answer at once, with the request's number or without.
func TestAgentLinkStill(t *testing.T) {
	for name, arg := range map[string]func(id string) string{
		"by itself":        func(id string) string { return openAsk + id },
		"notification":     func(id string) string { return openNotice + "agent:" + id },
		"no number":        func(string) string { return openNotice + "agent:" },
		"link":             func(id string) string { return "lanflow://notice?key=agent%3A" + id },
		"link, no number":  func(string) string { return "lanflow://notice?key=agent%3A" },
		"message's notice": func(string) string { return openNotice + string(app.EvAgentAsks) },
	} {
		if name == "message's notice" && app.PlaceOf(string(app.EvAgentAsks)) != app.PlaceAgentAsks {
			continue
		}
		api := fake.NewInstant()
		s := New(api, Options{Windows: true, Sync: true})
		t.Cleanup(s.Close)
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		live(tt)
		toFront(s, tt, true)
		var answers []string
		id := minute().asks(s, &answers)
		after(tt, time.Second)
		s.Open(arg(id))
		tt.Frame()
		tt.Frame()
		if !tt.HasText("始终允许") {
			t.Errorf("%s: no dialog: %q", name, tt.Texts())
			continue
		}
		click(t, tt, "始终允许")
		tt.Frame()
		if len(answers) != 0 {
			t.Errorf("%s: answered %q at once", name, answers)
			continue
		}
		pass(tt, 600*time.Millisecond)
		click(t, tt, "始终允许")
		tt.Frame()
		if !slices.Equal(answers, []string{"always"}) {
			t.Errorf("%s: answers %q", name, answers)
		}
	}
}

// TestAgentAsksTogether: the window has all of the requests that come at once,
// also those under others, so that no dialog of the system asks beside it. The
// time of one that nobody can see does not run.
func TestAgentAsksTogether(t *testing.T) {
	api := &awayHost{Fake: fake.NewInstant()}
	api.SetPermission(perm.Notifications, perm.Denied, false)
	book := &askBook{tells: api.Fake, changed: func() {}}
	api.book = book
	s := New(api, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	live(tt)
	toFront(s, tt, true)
	var clocks []*askClockStub
	var ids []string
	for range 3 {
		k := minute()
		clocks = append(clocks, k)
		book.ask(AgentConsent{Client: "ctl", Kind: "danger", Clock: k}, func(string) {})
		asks := book.AgentAsks()
		ids = append(ids, asks[len(asks)-1].ID)
	}
	for _, id := range ids { // as Background.openAsk
		book.expectWindow(id)
		s.Open(openAsk + id)
	}
	after(tt, windowComes+time.Second)
	unseen := 0
	for i, id := range ids {
		if book.noWindow(id) {
			t.Errorf("the system's dialog would ask about %d", i+1)
		}
		if clocks[i].sights() == 0 {
			unseen++
		}
	}
	if unseen != 1 { // the dialog's and the card on top are in sight
		t.Errorf("%d of them are out of sight, want 1", unseen)
	}
	// Asked for once more, whoever waits is told once more.
	book.expectWindow(ids[1])
	s.Open(openAsk + ids[1])
	after(tt, time.Second)
	if book.noWindow(ids[1]) {
		t.Error("asked for again: the system's dialog would ask")
	}
}

// TestAgentAskAtDisclaimer: with the disclaimer in the way the window can tell
// nothing, also in front: the system does, or its own dialog asks. Once the user
// has agreed the window has the request.
func TestAgentAskAtDisclaimer(t *testing.T) {
	for _, split := range []bool{true, false} {
		for _, state := range []app.PermissionState{perm.Allowed, perm.Denied} {
			name := "one process, " + string(state)
			if split {
				name = "split, " + string(state)
			}
			t.Run(name, func(t *testing.T) {
				api := newUser(t)
				api.SetPermission(perm.Notifications, state, false)
				var answers, boxes []string
				waits := make(chan func(), 9)
				later := func(_ time.Duration, fn func()) { waits <- fn }
				box := func(title, _ string, _ []string, _ int) int { boxes = append(boxes, title); return 0 }
				var s *Shell
				var system *sysSpy
				k := minute()
				req := AgentConsent{Client: "ctl", Kind: "danger", Clock: k}
				reply := func(a string) { answers = append(answers, a) }
				var ask func()
				if split {
					b := NewBackground(api, BackgroundOptions{StartWindow: func(arg string) error { s.Open(arg); return nil }})
					system = spySystem(b.sys)
					b.asks.tells = tellsBoth{api, b}
					b.later, b.ask = later, box
					b.WindowAttached()
					s = New(&frontHost{awayHost{Fake: api, book: &b.asks}, b}, Options{Mac: true, Sync: true, Remote: true})
					ask = func() { b.AskAgentConsent(req, reply) }
				} else {
					s = New(api, Options{Mac: true, Sync: true})
					system = spySystem(s.sys)
					s.later, s.askNative = later, box
					ask = func() { s.AskAgentConsent(req, reply) }
				}
				t.Cleanup(s.Close)
				tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
				live(tt)
				toFront(s, tt, true)
				ask()
				after(tt, windowComes)
				if state == perm.Allowed {
					if len(system.told()) != 1 || k.sights() != 1 || len(boxes) != 0 {
						t.Fatalf("the system told %q, seen %d times, dialogs %q", system.told(), k.sights(), boxes)
					}
				} else {
					(<-waits)()
					waitUntil(t, func() bool { return len(answers) == 1 })
					if len(boxes) != 1 || answers[0] != "once" || len(system.told()) != 0 {
						t.Fatalf("dialogs of the system %q, answers %q, told %q", boxes, answers, system.told())
					}
					ask()
				}
				click(t, tt, "我已阅读并理解以上内容")
				click(t, tt, "同意并继续")
				after(tt, time.Second)
				tt.Frame()
				if !s.inFront() || len(s.agents.asks) != 1 || !s.agents.asks[0].got || !tt.HasText("允许「lanflow ctl」执行这项操作吗？") {
					t.Fatalf("agreed: in front %v, %d requests: %q", s.inFront(), len(s.agents.asks), tt.Texts())
				}
				if state != perm.Allowed {
					(<-waits)()
				}
				if want := len(answers); len(boxes) != want {
					t.Errorf("the system's dialog asks beside the window: %q", boxes)
				}
			})
		}
	}
}

// frontHost is a window's service that also hears where the window is.
type frontHost struct {
	awayHost
	b *Background
}

func (h *frontHost) SetFront(front bool)         { h.b.SetFront(front) }
func (h *frontHost) MissedAgent(id string) error { h.b.MissedAgent(id); return nil }

// TestAgentClickAtDisclaimer: a click on the system's notice that the window gets
// while the disclaimer is in its place has the system's dialog ask, as one that
// the service gets does; once the user agreed the window asks.
func TestAgentClickAtDisclaimer(t *testing.T) {
	for _, agreed := range []bool{false, true} {
		api := newUser(t)
		boxes := make(chan string, 9)
		var answers []string
		b := NewBackground(api, BackgroundOptions{StartWindow: func(string) error { return nil }})
		spySystem(b.sys)
		b.ask = func(title, _ string, _ []string, _ int) int { boxes <- title; return 0 }
		b.WindowAttached()
		s := New(&frontHost{awayHost{Fake: api, book: &b.asks}, b}, Options{Mac: true, Sync: true, Remote: true})
		t.Cleanup(s.Close)
		waits := make(chan func(), 9)
		s.later = func(_ time.Duration, fn func()) { waits <- fn }
		tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
		live(tt)
		toFront(s, tt, true)
		b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger", Clock: minute()}, func(a string) { answers = append(answers, a) })
		s.Open(openNotice + askNotice(b.AgentAsks()[0].ID, AgentConsent{}).Key)
		tt.Frame()
		if agreed {
			click(t, tt, "我已阅读并理解以上内容")
			click(t, tt, "同意并继续")
			after(tt, time.Second)
		}
		(<-waits)()
		tt.Frame()
		if agreed {
			time.Sleep(20 * time.Millisecond)
			if len(boxes) != 0 || !tt.HasText("允许「lanflow ctl」执行这项操作吗？") {
				t.Errorf("agreed: %d dialogs of the system beside the window: %q", len(boxes), tt.Texts())
			}
			continue
		}
		select {
		case <-boxes:
		case <-time.After(5 * time.Second):
			t.Fatal("nobody asks")
		}
		waitUntil(t, func() bool { return len(b.AgentAsks()) == 0 })
	}
}

// TestAgentDoubleClick: the second click of two on 处理… does not refuse what
// the first one opened; a later one beside the dialog does.
func TestAgentDoubleClick(t *testing.T) {
	_, s, tt, k, answers := askWindow(t)
	toFront(s, tt, true)
	k.asks(s, answers)
	after(tt, time.Second)
	r := button(t, tt, "处理…")
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.ClickAt(x, y)
	tt.Frame()
	pass(tt, 120*time.Millisecond)
	tt.ClickAt(x, y)
	tt.Frame()
	if len(*answers) != 0 || !tt.HasText("始终允许") {
		t.Fatalf("answered %q: %q", *answers, tt.Texts())
	}
	pass(tt, time.Second)
	tt.ClickAt(x, y)
	tt.Frame()
	if !slices.Equal(*answers, []string{"deny"}) {
		t.Errorf("a click beside it later: %q", *answers)
	}
}
