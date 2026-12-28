package view

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sync"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
)

// The agents' requests that wait for the user, in the process that has the
// service (specs/notifications §8): Background's, or the only one's Shell's.
// Each is told as a notice, which has it in 消息, on a card and with the system,
// and takes it away everywhere once it is answered, wherever that was.

// AgentConsent describes one request.
type AgentConsent struct {
	Client  string // "ctl" or "mcp:<name>"
	Agent   string // the MCP client's name; "" for ctl
	Kind    string // "write", "high", "sensitive" or "danger"
	Summary string // the call, parameters redacted
	// Clock is how long the user has, nil for as long as they like (tests).
	Clock AgentClock
}

// AgentClock is told that the user can see the request (rpc.Clock).
type AgentClock interface {
	Seen()
	Time() app.AgentTime
}

// consentOf is a as its texts are made of.
func consentOf(a app.AgentAsk) AgentConsent {
	return AgentConsent{Client: a.Client, Agent: a.Agent, Kind: a.Kind, Summary: a.Summary}
}

// noticer is the service, which tells what this process sees.
type noticer interface {
	Raise(app.Notice)
	SettleAbout(u app.Until, subject string)
	// Withdraw takes back one that nothing ends by itself.
	Withdraw(app.Notice)
}

// noNotices is where there is none: in the window's own process.
type noNotices struct{}

func (noNotices) Raise(app.Notice)              {}
func (noNotices) SettleAbout(app.Until, string) {}
func (noNotices) Withdraw(app.Notice)           {}

// noticerOf finds it in api.
func noticerOf(api app.API) noticer {
	for {
		if n, ok := api.(noticer); ok {
			return n
		}
		w, ok := api.(interface{ Unwrap() app.API })
		if !ok {
			return noNotices{}
		}
		api = w.Unwrap()
	}
}

// askBook has the requests. Safe from any goroutine.
type askBook struct {
	tells   noticer
	changed func() // the requests did; not under mu

	mu   sync.Mutex
	asks []*askEntry // oldest first
}

type askEntry struct {
	app.AgentAsk // but for Time
	clock        AgentClock
	answer       func(string)
	inWindow     bool // the window has it, and shows it if after others
	boxed        bool // messageBox asks
}

// add has req wait for an answer, which is called once, not under a lock.
func (b *askBook) add(req AgentConsent, answer func(string)) (id string) {
	var raw [8]byte
	_, _ = rand.Read(raw[:]) // which cannot fail
	// Not a number: a window that outlives the service process may still show a
	// request of the one before, whose answer must not be another's.
	id = hex.EncodeToString(raw[:])
	b.mu.Lock()
	b.asks = append(b.asks, &askEntry{clock: req.Clock, answer: answer,
		AgentAsk: app.AgentAsk{ID: id, Client: req.Client, Agent: req.Agent, Kind: req.Kind, Summary: req.Summary}})
	b.mu.Unlock()
	b.changed()
	b.tells.Raise(askNotice(id, req)) // now that whoever hears of it finds it here
	return id
}

// askNotice is the notice of the request id.
func askNotice(id string, req AgentConsent) app.Notice {
	return app.NewNotice(app.EvAgentAsks, consentTitle(req), i18n.T("1 分钟内没有回答会自动拒绝。")).About(id)
}

// find is under the lock.
func (b *askBook) find(id string) *askEntry {
	if i := slices.IndexFunc(b.asks, func(e *askEntry) bool { return e.ID == id }); i >= 0 {
		return b.asks[i]
	}
	return nil
}

// AgentAsks, AnswerAgent, GotAgent and SawAgent are for the window
// (rpc.AgentHost).
func (b *askBook) AgentAsks() []app.AgentAsk {
	b.mu.Lock()
	asks := slices.Clone(b.asks)
	b.mu.Unlock()
	out := make([]app.AgentAsk, 0, len(asks))
	for _, e := range asks {
		a := e.AgentAsk
		if e.clock != nil {
			a.Time = e.clock.Time()
		}
		out = append(out, a)
	}
	return out
}

func (b *askBook) AnswerAgent(id, answer string) (ok bool) {
	e := b.end(id)
	if e == nil {
		return false
	}
	e.answer(answer)
	return true
}

func (b *askBook) GotAgent(id string) (ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.find(id)
	if e != nil {
		e.inWindow = true
	}
	return e != nil
}

func (b *askBook) SawAgent(id string) (t app.AgentTime, ok bool) {
	b.GotAgent(id)
	return b.saw(id)
}

// saw is told that the user can see the request id.
func (b *askBook) saw(id string) (t app.AgentTime, ok bool) {
	b.mu.Lock()
	e := b.find(id)
	b.mu.Unlock()
	if e == nil {
		return t, false
	}
	if e.clock != nil {
		e.clock.Seen()
		t = e.clock.Time()
	}
	return t, true
}

// expectWindow is told that a window is asked to show the request id; false for
// one that waits no longer.
func (b *askBook) expectWindow(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.find(id)
	if e != nil {
		e.inWindow = false
	}
	return e != nil
}

// noWindow reports whether the request id waits and no window has had it since
// expectWindow.
func (b *askBook) noWindow(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.find(id)
	return e != nil && !e.inWindow
}

// box is told that messageBox is to ask about the request id, until unbox; false
// where it does already, or that waits no longer.
func (b *askBook) box(id string) (a app.AgentAsk, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e := b.find(id)
	if e == nil || e.boxed {
		return a, false
	}
	e.boxed = true
	return e.AgentAsk, true
}

func (b *askBook) unbox(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.find(id); e != nil {
		e.boxed = false
	}
}

// decide asks about the request id with a dialog of the system (dialog, as
// Background.ask; nil for none), and answers it; it blocks, so it runs off the
// main thread.
func (b *askBook) decide(id string, dialog func(title, body string, buttons []string, cancel int) int) {
	if dialog == nil {
		return
	}
	a, ok := b.box(id)
	if !ok {
		return
	}
	defer b.unbox(id)
	req := consentOf(a)
	body := consentBody(req)
	if req.Summary != "" {
		body += "\n\n" + req.Summary
	}
	var answers []string
	var buttons []string
	if consentRemembers(req) {
		buttons, answers = []string{i18n.T("始终允许"), i18n.T("仅本次"), i18n.T("拒绝")}, []string{"always", "once", "deny"}
	} else {
		buttons, answers = []string{i18n.T("允许"), i18n.T("拒绝")}, []string{"once", "deny"}
	}
	deny := len(buttons) - 1
	b.saw(id)
	i := dialog(consentTitle(req), body, buttons, deny)
	if i < 0 || i >= len(answers) {
		i = deny
	}
	b.AnswerAgent(id, answers[i]) // void when it is over by now
}

// over drops the request id without an answer: its time is up, or nobody waits
// for it any more.
func (b *askBook) over(id string, timedOut bool) {
	e := b.end(id)
	if e != nil && timedOut {
		b.tells.Raise(app.NewNotice(app.EvAgentTimedOut, i18n.Tf("「%s」的请求已超时拒绝", consentWho(consentOf(e.AgentAsk))), "").About(id))
	}
}

// end takes the request id out, nil for one that waits no longer.
func (b *askBook) end(id string) *askEntry {
	b.mu.Lock()
	e := b.find(id)
	b.asks = slices.DeleteFunc(b.asks, func(o *askEntry) bool { return o == e })
	b.mu.Unlock()
	if e == nil {
		return nil
	}
	b.tells.SettleAbout(app.UntilAnswered, id)
	b.changed()
	return e
}

// ask has req wait for an answer; withdraw takes it back.
func (b *askBook) ask(req AgentConsent, answer func(string)) (withdraw func(timedOut bool)) {
	id := b.add(req, answer)
	return func(timedOut bool) { b.over(id, timedOut) }
}

// items are the requests as the tray lists them, oldest first, each of which
// open deals with.
func (b *askBook) items(open func(id string)) (out []*mygo.MenuItem) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, e := range b.asks {
		id, req := e.ID, consentOf(e.AgentAsk)
		out = append(out, &mygo.MenuItem{ID: "ask:" + id, Label: i18n.Tf("待授权：%s…", consentWho(req)), ToolTip: consentTitle(req),
			Click: func(*mygo.MenuItem, *mygo.Window) { open(id) }})
	}
	return out
}
