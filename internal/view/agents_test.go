package view

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
)

// asksInWindow has req's dialog in the window.
func asksInWindow(s *Shell, req AgentConsent, answer func(string)) (id string, withdraw func(timedOut bool)) {
	withdraw = s.AskAgentConsent(req, answer)
	asks := s.book.AgentAsks()
	id = asks[len(asks)-1].ID
	s.post(func() { s.openAsk(id, false) })
	return id, withdraw
}

// TestAgentConsentDialog: a request has a card, whose 处理… is its dialog; the
// button pressed is the answer; those that are to follow do, one by one.
func TestAgentConsentDialog(t *testing.T) {
	api, s, tt := newSketch(t)
	live(tt)
	toFront(s, tt, true)
	var answers []string
	reply := func(a string) { answers = append(answers, a) }
	s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: `SetMode("global")`}, reply)
	after(tt, time.Second)
	if !tt.HasText("允许「claude」修改 Lanflow 的配置吗？") || !tt.HasText("1 分钟内没有回答会自动拒绝。") || tt.HasText(`SetMode("global")`) {
		t.Fatalf("card: %q", tt.Texts())
	}
	click(t, tt, "处理…")
	after(tt, time.Second)
	if !tt.HasText(`SetMode("global")`) || len(popped(s)) != 0 {
		t.Fatalf("dialog: %q, cards %q", tt.Texts(), popped(s))
	}
	if f, ok := focused(tt); !ok || f.Name != "拒绝" {
		t.Errorf("the focus is on %+v", f)
	}
	asksInWindow(s, AgentConsent{Client: "ctl", Kind: "sensitive", Summary: "Connections()"}, reply)
	s.post(func() { s.openAsk(s.book.AgentAsks()[0].ID, false) }) // claude's is in front again
	after(tt, time.Second)
	click(t, tt, "始终允许")
	after(tt, time.Second)
	if !tt.HasText("允许「lanflow ctl」读取敏感内容吗？") || tt.HasText("始终允许") {
		t.Fatalf("second dialog: %q", tt.Texts())
	}
	click(t, tt, "拒绝")
	after(tt, time.Second)
	if !slices.Equal(answers, []string{"always", "deny"}) || len(s.messages().Pending) != 0 {
		t.Fatalf("answers = %q, in 消息 %d", answers, len(s.messages().Pending))
	}
	// A withdrawn request is dropped without an answer.
	_, withdraw := asksInWindow(s, AgentConsent{Client: "mcp:x", Agent: "x", Kind: "write"}, reply)
	after(tt, time.Second)
	if !tt.HasText("始终允许") {
		t.Fatalf("third dialog: %q", tt.Texts())
	}
	withdraw(false)
	after(tt, time.Second)
	if tt.HasText("始终允许") || len(answers) != 2 {
		t.Fatalf("withdrawn request: answers %q, texts %q", answers, tt.Texts())
	}
	if n := len(api.Messages().Recent); n != 0 {
		t.Errorf("%d in 最近", n)
	}
}

// askClockStub is a request's time as told.
type askClockStub struct {
	mu   sync.Mutex
	t    app.AgentTime
	seen int
}

func (k *askClockStub) Seen() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.seen++
	k.t.Runs = !k.t.Held
}

func (k *askClockStub) Time() app.AgentTime {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.t
}

func (k *askClockStub) sights() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.seen
}

func minute() *askClockStub {
	return &askClockStub{t: app.AgentTime{Left: time.Minute, All: time.Minute, Cap: 2 * time.Minute}}
}

// TestAgentTimeShown: the ring of the card and the text of the dialog tell the
// same time, which starts once the user sees the request, and both stand still
// while the system asks for a permission.
func TestAgentTimeShown(t *testing.T) {
	_, s, tt := newSketch(t)
	live(tt)
	toFront(s, tt, true)
	k := minute()
	s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Clock: k}, func(string) {})
	after(tt, 0)
	if k.sights() != 1 || len(s.notes.cards) != 1 {
		t.Fatalf("seen %d times, cards %q", k.sights(), popped(s))
	}
	after(tt, 18*time.Second)
	tt.Frame()
	ring, all := s.notes.cards[0].Left()
	if text := askLeft(s.agents.time(s.agents.asks[0])); all != time.Minute || ring < 41*time.Second || ring > 42*time.Second || text != "42 秒后自动拒绝" {
		t.Fatalf("the ring has %v of %v, the text is %q", ring, all, text)
	}
	k.mu.Lock()
	k.t.Left = ring // as the service has it by now
	k.mu.Unlock()
	click(t, tt, "处理…")
	after(tt, 0)
	if !tt.HasText("42 秒后自动拒绝") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	after(tt, 2*time.Second)
	if tt.Frame(); !tt.HasText("40 秒后自动拒绝") {
		t.Fatalf("two seconds on: %q", tt.Texts())
	}

	k.mu.Lock()
	k.t = app.AgentTime{Left: 30 * time.Second, All: time.Minute, Cap: time.Minute, Held: true}
	k.mu.Unlock()
	s.onChange(app.TopicPerms)
	after(tt, 5*time.Second)
	if !tt.HasText("等待系统授权") || tt.HasText("30 秒后自动拒绝") {
		t.Fatalf("held: %q", tt.Texts())
	}
	k.mu.Lock()
	k.t.Held, k.t.Runs = false, true
	k.mu.Unlock()
	s.onChange(app.TopicPerms)
	after(tt, 0)
	if !tt.HasText("30 秒后自动拒绝") {
		t.Fatalf("going on: %q", tt.Texts())
	}
}

// TestAgentCardHeld: the card says what its ring waits for.
func TestAgentCardHeld(t *testing.T) {
	_, s, tt := newSketch(t)
	live(tt)
	toFront(s, tt, true)
	k := minute()
	k.t.Held = true
	s.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger", Clock: k}, func(string) {})
	after(tt, 10*time.Second)
	if left, _ := s.notes.cards[0].Left(); left != time.Minute || !tt.HasText("等待系统授权") || tt.HasText("1 分钟内没有回答会自动拒绝。") {
		t.Fatalf("%v left: %q", left, tt.Texts())
	}
	if runs := s.notes.cards[0].Runs; runs == nil || runs() {
		t.Error("the ring goes on")
	}
}

// TestAgentDialogStill: a dialog that came by itself does not answer for half a
// second from when the user can see it, to the mouse, the keyboard or Esc; one
// the user opened does at once.
func TestAgentDialogStill(t *testing.T) {
	for name, press := range map[string]func(t *testing.T, tt *ui.Tester){
		"click":  func(t *testing.T, tt *ui.Tester) { click(t, tt, "始终允许") },
		"return": func(_ *testing.T, tt *ui.Tester) { tt.Key(0, ui.KeyEnter) },
		"esc":    func(_ *testing.T, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) },
	} {
		_, s, tt := newSketch(t)
		live(tt)
		toFront(s, tt, false)
		var answers []string
		ask := func() string {
			s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write"}, func(a string) { answers = append(answers, a) })
			asks := s.book.AgentAsks()
			return asks[len(asks)-1].ID
		}
		s.Open(openAsk + ask())
		after(tt, 5*time.Second) // behind another window nobody sees it
		tt.SetWindowActive(true)
		tt.Frame()
		pass(tt, 300*time.Millisecond)
		press(t, tt)
		tt.Frame()
		tt.Frame()
		if len(answers) != 0 || !tt.HasText("始终允许") {
			t.Fatalf("%s: answered %q within half a second: %q", name, answers, tt.Texts())
		}
		pass(tt, 300*time.Millisecond)
		press(t, tt)
		tt.Frame()
		if len(answers) != 1 {
			t.Fatalf("%s: answers %q after half a second", name, answers)
		}
		after(tt, time.Second)

		toFront(s, tt, true)
		ask()
		after(tt, time.Second)
		click(t, tt, "处理…")
		tt.Frame()
		tt.Frame()
		press(t, tt)
		tt.Frame()
		if len(answers) != 2 {
			t.Fatalf("%s: the one the user opened does not answer: %q", name, answers)
		}
	}
}

// TestAgentAnswersOnce: an answer takes the request away everywhere, and none
// that comes later counts, not for another request either.
func TestAgentAnswersOnce(t *testing.T) {
	api := fake.NewInstant()
	api.SetPermission(perm.Notifications, perm.Allowed, false)
	b := NewBackground(api, BackgroundOptions{})
	system := spySystem(b.sys)
	b.asks.tells = tellsBoth{api, b}
	var answers []string
	withdraw := b.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write"}, func(a string) { answers = append(answers, a) })
	id := b.AgentAsks()[0].ID
	if len(system.told()) != 1 || len(api.Messages().Pending) != 1 || len(b.extraItems()) != 1 {
		t.Fatalf("told %q, in 消息 %d, in the tray %d", system.told(), len(api.Messages().Pending), len(b.extraItems()))
	}
	if !b.AnswerAgent(id, "once") {
		t.Fatal("not answered")
	}
	if !slices.Equal(system.taken(), []string{"agent:" + id}) || len(api.Messages().Pending) != 0 || len(b.extraItems()) != 0 || len(b.AgentAsks()) != 0 {
		t.Fatalf("taken away %q, in 消息 %d, in the tray %d", system.taken(), len(api.Messages().Pending), len(b.extraItems()))
	}
	b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger"}, func(a string) { answers = append(answers, a) })
	if b.AnswerAgent(id, "always") || b.AnswerAgent("", "always") || len(b.AgentAsks()) != 1 {
		t.Fatal("an answer to a request that is over counts")
	}
	withdraw(true)
	if !slices.Equal(answers, []string{"once"}) || len(api.Messages().Recent) != 0 {
		t.Fatalf("answers %q, in 最近 %+v", answers, api.Messages().Recent)
	}
}

// tellsBoth is a service whose notices reach the service process's own side, as
// main_split has it.
type tellsBoth struct {
	*fake.Fake
	b *Background
}

func (x tellsBoth) Raise(n app.Notice) {
	x.Fake.Raise(n)
	x.b.SystemNotice(n)
}

func (x tellsBoth) Withdraw(n app.Notice) {
	x.Fake.Withdraw(n)
	n.Resolved = true
	x.b.SystemNotice(n)
}

func (x tellsBoth) SettleAbout(u app.Until, about string) {
	for _, m := range x.Fake.Messages().Pending {
		if m.Subject == about {
			n := app.NewNotice(m.Event, "", "").About(about) // as app.Service
			n.Resolved = true
			x.b.SystemNotice(n)
		}
	}
	x.Fake.SettleAbout(u, about)
}

// TestAgentTimedOutKept: 最近 has what ran out of time.
func TestAgentTimedOutKept(t *testing.T) {
	api, s, tt := newSketch(t)
	withdraw := s.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write"}, func(string) { t.Error("answered") })
	tt.Frame()
	withdraw(true)
	withdraw(true) // no second one
	tt.Frame()
	var got []string
	for _, m := range api.Messages().Recent {
		got = append(got, m.Title)
	}
	if !slices.Equal(got, []string{"「claude」的请求已超时拒绝"}) || len(api.Messages().Pending) != 0 || len(s.agents.asks) != 0 {
		t.Fatalf("最近 %q, 待处理 %d", got, len(api.Messages().Pending))
	}
}

// TestAgentAskOpensWindow: with no window in front, and the system not taking a
// notification, for whatever reason, the window comes with the dialog, and no
// permission is asked for.
func TestAgentAskOpensWindow(t *testing.T) {
	type row struct {
		state app.PermissionState
		fails bool
		opens bool
	}
	rows := map[string]row{"allowed": {state: perm.Allowed}, "refuses": {state: perm.Allowed, fails: true, opens: true}}
	for _, st := range []app.PermissionState{perm.NotAsked, perm.Denied, perm.Dismissed, perm.Restricted, perm.Blocked, perm.Unknown} {
		rows[string(st)] = row{state: st, opens: true}
	}
	for name, r := range rows {
		api := &askedPerms{Fake: fake.NewInstant()}
		api.SetPermission(perm.Notifications, r.state, false)
		opened := make(chan string, 9)
		b := NewBackground(api, BackgroundOptions{StartWindow: func(arg string) error { opened <- arg; return nil }})
		system := spySystem(b.sys)
		if r.fails {
			b.sys.show = func(sysNote) error { return errors.New("no") }
		}
		b.asks.tells = tellsBoth{api.Fake, b}
		k := minute()
		b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger", Clock: k}, func(string) {})
		id := b.AgentAsks()[0].ID
		if r.opens {
			select {
			case arg := <-opened:
				if arg != openAsk+id {
					t.Errorf("%s: opened %q", name, arg)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s: no window", name)
			}
			if k.sights() != 0 { // the window says when
				t.Errorf("%s: its time runs with nothing to see", name)
			}
		} else if len(opened) != 0 || len(system.told()) != 1 || k.sights() != 1 {
			t.Errorf("%s: opened %d windows, told %q, seen %d", name, len(opened), system.told(), k.sights())
		}
		if n := api.asked.Load(); n != 0 {
			t.Errorf("%s: asked for a permission %d times", name, n)
		}
	}
}

// askedPerms counts what asks the system for a permission.
type askedPerms struct {
	*fake.Fake
	asked atomic.Int32
}

func (p *askedPerms) RequestPermissions([]app.Permission) error {
	p.asked.Add(1)
	return nil
}

func (p *askedPerms) RunPermissionOp(app.PermissionOp) error {
	p.asked.Add(1)
	return nil
}

func (p *askedPerms) OpenPermissionSettings(app.Permission) error {
	p.asked.Add(1)
	return nil
}

// TestAgentAskWithoutWindow: the system's dialog asks where no window can be
// started, or none shows the request in time, and only then.
func TestAgentAskWithoutWindow(t *testing.T) {
	for name, c := range map[string]struct {
		start error
		sees  bool
		has   bool // but shows others before it
		boxes int32
	}{
		"starts":     {sees: true},
		"others":     {has: true},
		"fails":      {start: errors.New("no"), boxes: 1},
		"never came": {boxes: 1},
	} {
		started := make(chan struct{}, 1)
		var waits []func()
		b := NewBackground(fake.NewInstant(), BackgroundOptions{StartWindow: func(string) error { return c.start }})
		spySystem(b.sys)
		b.later = func(_ time.Duration, fn func()) { waits = append(waits, fn); started <- struct{}{} }
		var boxes atomic.Int32
		boxed := make(chan struct{}, 9)
		b.ask = func(string, string, []string, int) int { boxes.Add(1); boxed <- struct{}{}; return 0 }
		done := make(chan string, 1)
		b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger"}, func(a string) { done <- a })
		id := b.AgentAsks()[0].ID
		items := b.extraItems()
		items[0].Click(items[0], nil)
		if c.start == nil {
			<-started
			if c.sees {
				b.SawAgent(id)
			}
			if c.has && !b.GotAgent(id) {
				t.Error("gone")
			}
			waits[0]()
		} else {
			<-boxed
		}
		if boxes.Load() != c.boxes {
			t.Errorf("%s: %d dialogs of the system, want %d", name, boxes.Load(), c.boxes)
			continue
		}
		if c.boxes > 0 {
			if a := <-done; a != "once" {
				t.Errorf("%s: answered %q", name, a)
			}
		}
	}
}

// awayHost is the window's view of requests in another process.
type awayHost struct {
	*fake.Fake
	book *askBook
	err  error
}

func (h *awayHost) AgentAsks() ([]app.AgentAsk, error) { return ownAsks{h.book}.AgentAsks() }
func (h *awayHost) MissedAgent(string) error           { return nil }
func (h *awayHost) GotAgent(id string) (bool, error)   { return ownAsks{h.book}.GotAgent(id) }
func (h *awayHost) SawAgent(id string) (app.AgentTime, bool, error) {
	return ownAsks{h.book}.SawAgent(id)
}
func (h *awayHost) AnswerAgent(id, a string) (bool, error) {
	if h.err != nil {
		return false, h.err
	}
	return ownAsks{h.book}.AnswerAgent(id, a)
}

// TestAgentAskFromService: a window has the requests of the service process,
// also those from before it, and none of a service process that is gone; an
// answer that does not get there leaves the request standing.
func TestAgentAskFromService(t *testing.T) {
	api := &awayHost{Fake: fake.NewInstant()}
	api.book = &askBook{tells: api.Fake, changed: func() {}}
	var answers []string
	api.book.ask(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write"}, func(a string) { answers = append(answers, a) })
	s := New(api, Options{Mac: true, Sync: true, Remote: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	live(tt)
	toFront(s, tt, true)
	if len(popped(s)) != 1 {
		t.Fatalf("cards %q", popped(s))
	}
	api.err = errors.New("服务没有响应")
	click(t, tt, "拒绝")
	after(tt, time.Second)
	if len(answers) != 0 || len(s.agents.asks) != 1 || !strings.Contains(strings.Join(popped(s), " "), "回答没有送达") {
		t.Fatalf("answers %q, %d requests, cards %q", answers, len(s.agents.asks), popped(s))
	}
	api.err = nil
	s.ServiceConnection(false)
	after(tt, time.Second)
	if len(s.agents.asks) != 0 {
		t.Fatal("requests of a service that is gone")
	}
	s.ServiceConnection(true)
	after(tt, time.Second)
	s.Open(openAsk + api.book.AgentAsks()[0].ID)
	after(tt, time.Second)
	click(t, tt, "仅本次")
	after(tt, time.Second)
	if !slices.Equal(answers, []string{"once"}) {
		t.Fatalf("answers %q: %q", answers, tt.Texts())
	}
	s.Open(openAsk + "gone")
	after(tt, time.Second)
	tt.Frame()
	if len(s.agents.dialogs) != 0 {
		t.Fatal("waits for a request that is not there")
	}
}

// TestLongDialogsKeepButtons: a long batch of changes scrolls in the agent's
// consent, whose three buttons stay inside the window at the minimum size. Its
// narrow panel has no 放大.
func TestLongDialogsKeepButtons(t *testing.T) {
	_, s, tt := newSketch(t)
	spySystem(s.sys)
	tt.SetSize(MinWidth, MinHeight)
	summary := longText(`SetMode("global")`, 60)
	asksInWindow(s, AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: summary},
		func(string) {})
	tt.Frame()
	inWindow := func() {
		t.Helper()
		for _, label := range []string{"拒绝", "仅本次", "始终允许"} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("no %q: %q", label, tt.Texts())
			}
			if r.Y < 0 || r.Y+r.H > MinHeight || r.X < 0 || r.X+r.W > MinWidth {
				t.Fatalf("%q at %+v, outside the %dx%d window", label, r, MinWidth, MinHeight)
			}
		}
	}
	changes := func() ui.Rect {
		t.Helper()
		_, in := panelOf(tt)
		for _, e := range in {
			if e.text == summary {
				return e.box
			}
		}
		t.Fatalf("no changes: %q", tt.Texts())
		return ui.Rect{}
	}
	inWindow()
	if _, ok := tt.Access("放大窗口"); ok {
		t.Error("a narrow dialog has a 放大")
	}
	before := changes()
	buttons, _ := tt.Find("始终允许")
	if before.Y+before.H <= buttons.Y {
		t.Fatalf("the changes end above the buttons: nothing to scroll: %+v, %+v", before, buttons)
	}
	tt.Scroll(MinWidth/2, MinHeight/2, 0, 5000)
	tt.Frame()
	if after := changes(); after.Y >= before.Y || after.Y+after.H > buttons.Y {
		t.Errorf("the end of the changes does not scroll into view: %+v, then %+v, buttons %+v", before, after, buttons)
	}
	inWindow()
}
