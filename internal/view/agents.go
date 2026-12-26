package view

import (
	"log"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// Consent for agents (docs/service-split.md §4): when `lanflow mcp` (or
// ctl, for sensitive reads and dangerous actions) needs the user's
// approval, the window has a card and a dialog for it (specs/notifications §8).
// The requests are in the process that has the service (askBook); the window
// lists them anew at every change, and sends the answer there.

// askHost has the requests the window shows: remote.Client, or ownAsks in the
// only process. Its calls may take a while.
type askHost interface {
	AgentAsks() ([]app.AgentAsk, error)
	// ok is false for a request that waits no longer.
	AnswerAgent(id, answer string) (ok bool, err error)
	// GotAgent tells that the window has it, SawAgent that the user can see it.
	GotAgent(id string) (ok bool, err error)
	// MissedAgent tells that the window, asked to show it, cannot.
	MissedAgent(id string) error
	SawAgent(id string) (t app.AgentTime, ok bool, err error)
}

// ownAsks is the askHost of the process that has the service.
type ownAsks struct{ book *askBook }

func (o ownAsks) AgentAsks() ([]app.AgentAsk, error) { return o.book.AgentAsks(), nil }
func (o ownAsks) AnswerAgent(id, answer string) (bool, error) {
	return o.book.AnswerAgent(id, answer), nil
}
func (o ownAsks) GotAgent(id string) (bool, error) { return o.book.GotAgent(id), nil }
func (o ownAsks) MissedAgent(string) error         { return nil } // bringAsk sees to it
func (o ownAsks) SawAgent(id string) (app.AgentTime, bool, error) {
	t, ok := o.book.SawAgent(id)
	return t, ok, nil
}

// agentView is what the window has of the requests. UI thread, but for what is
// atomic.
type agentView struct {
	host askHost     // nil for none
	any  atomic.Bool // there are some

	asks     []*shownAsk     // oldest first
	answered map[string]bool // here, and may still be listed
	now      time.Time       // of the frame being built

	// listing counts the times they were listed anew, and listed is the last of
	// these whose answer is here.
	listing atomic.Uint64
	listed  uint64

	dialogs []*askDialog // that are to show, the first one does
	shown   *askDialog   // as last built, nil for none
	open    bool         // of what env.Dialog has on the screen
}

// shownAsk is a request in the window.
type shownAsk struct {
	app.AgentAsk
	since  time.Time // as of when Time is; zero until the next frame
	got    bool      // the service knows that the window has it
	saw    bool      // and that the user can see it
	carded bool      // it had its card
}

// time is how long the request has in the frame being built.
func (v *agentView) time(a *shownAsk) app.AgentTime {
	if a.since.IsZero() {
		return a.Time
	}
	return a.Time.After(v.now.Sub(a.since))
}

func (v *agentView) find(id string) *shownAsk {
	if i := slices.IndexFunc(v.asks, func(a *shownAsk) bool { return a.ID == id }); i >= 0 {
		return v.asks[i]
	}
	return nil
}

// askDialog is the dialog of a request.
type askDialog struct {
	id    string
	auto  bool      // it came by itself
	after uint64    // the request is in the list of that number at the latest, or gone
	from  time.Time // the user sees it since then, zero for not now
	still bool      // it does not answer until askStill after from
	early bool      // the press of a button began before that
}

// askStill is for how long a dialog that came by itself, or in the place of
// another one, does not answer: the click or the key was meant for what was
// there before.
const askStill = 500 * time.Millisecond

// AskAgentConsent asks the user in the only process, where the service is too
// (Background.AskAgentConsent).
func (s *Shell) AskAgentConsent(req AgentConsent, answer func(string)) (withdraw func(timedOut bool)) {
	return s.book.ask(req, answer)
}

// listAsks lists the requests anew. Safe from any goroutine.
func (s *Shell) listAsks() {
	v := &s.agents
	if v.host == nil {
		return
	}
	n := v.listing.Add(1)
	s.env.Go(func() {
		asks, err := v.host.AgentAsks()
		if err != nil {
			log.Printf("lanflow: agents' requests: %v", err)
			return // once it is connected again (ServiceConnection)
		}
		v.any.Store(len(asks) > 0)
		s.post(func() { s.putAsks(n, asks) })
	})
}

func (s *Shell) putAsks(n uint64, asks []app.AgentAsk) {
	v := &s.agents
	if n <= v.listed {
		return
	}
	v.listed = n
	was := v.asks
	v.asks = nil
	answered := map[string]bool{}
	for _, a := range asks {
		if v.answered[a.ID] {
			answered[a.ID] = true
			continue
		}
		x := &shownAsk{}
		if i := slices.IndexFunc(was, func(o *shownAsk) bool { return o.ID == a.ID }); i >= 0 {
			x = was[i]
		}
		x.AgentAsk, x.since = a, time.Time{}
		v.asks = append(v.asks, x)
	}
	v.answered = answered
	for _, a := range was {
		if v.find(a.ID) == nil {
			s.notes.withdraw(askNotice(a.ID, consentOf(a.AgentAsk)))
		}
	}
	v.dialogs = slices.DeleteFunc(v.dialogs, func(d *askDialog) bool { return v.find(d.id) == nil && d.after <= n })
}

// dropAsks forgets the requests of a service process that is gone.
func (s *Shell) dropAsks() { s.putAsks(s.agents.listing.Add(1), nil) }

// openAsk shows the dialog of the request id, by itself (auto) or for the user.
// UI thread.
func (s *Shell) openAsk(id string, auto bool) {
	v := &s.agents
	if v.answered[id] {
		return
	}
	d := &askDialog{id: id, auto: auto}
	at := slices.IndexFunc(v.dialogs, func(d *askDialog) bool { return d.id == id })
	if at >= 0 {
		d = v.dialogs[at]
	}
	if a := v.find(id); a == nil {
		s.listAsks()
		d.after = v.listing.Load()
	} else {
		a.got = false // whoever opens it waits for word of that
	}
	switch {
	case at == 0 || at > 0 && auto:
	case auto:
		v.dialogs = append(v.dialogs, d)
	default:
		if at > 0 {
			v.dialogs = slices.Delete(v.dialogs, at, at+1)
		}
		v.dialogs = slices.Insert(v.dialogs, 0, d)
	}
	s.Redraw()
}

// bringAsk is openAsk for what asks for the window from outside it. In the only
// process the system's own dialog asks where the window does not get to show it
// (as Background.openAsk). Safe from any goroutine.
func (s *Shell) bringAsk(id string, auto bool) {
	alone := s.book != nil && !s.opts.Mobile && s.book.expectWindow(id) // before the window says that it has it
	s.post(func() { s.openAsk(id, auto) })
	if !alone {
		if host := s.agents.host; s.book == nil && host != nil && s.gated.Load() {
			s.later(windowComes, func() { // the disclaimer is in its place, and the service does not know
				if s.gated.Load() {
					s.goDo(func() {
						if err := host.MissedAgent(id); err != nil {
							log.Printf("lanflow: agent's request: %v", err)
						}
					})
				}
			})
		}
		return
	}
	s.later(windowComes, func() {
		if s.book.noWindow(id) {
			s.goDo(func() { s.book.decide(id, s.askNative) })
		}
	})
}

// gotAsks tells the service, once each, that the window has the requests, and
// that the user is to see them, if one after the other. UI thread.
func (s *Shell) gotAsks() {
	v := &s.agents
	for _, a := range v.asks {
		if a.got {
			continue
		}
		a.got = true
		s.env.Go(func() {
			if ok, err := v.host.GotAgent(a.ID); err != nil {
				log.Printf("lanflow: agent's request: %v", err)
			} else if !ok {
				s.listAsks()
			}
		})
	}
}

// sawAsk tells the service, once, that the user can see the request id. UI
// thread.
func (s *Shell) sawAsk(id string) {
	v := &s.agents
	a := v.find(id)
	if a == nil || a.saw {
		return
	}
	a.saw = true
	s.env.Go(func() {
		t, ok, err := v.host.SawAgent(id)
		switch {
		case err != nil:
			log.Printf("lanflow: agent's request: %v", err)
		case !ok:
			s.listAsks()
		default:
			s.post(func() { a.Time, a.since = t, time.Time{} })
		}
	})
}

// answerAsk answers the request id: "once", "always" or "deny". UI thread.
func (s *Shell) answerAsk(id, answer string) {
	v := &s.agents
	a := v.find(id)
	if a == nil {
		return
	}
	if v.answered == nil {
		v.answered = map[string]bool{}
	}
	v.answered[id] = true
	v.asks = slices.DeleteFunc(v.asks, func(o *shownAsk) bool { return o == a })
	v.dialogs = slices.DeleteFunc(v.dialogs, func(d *askDialog) bool { return d.id == id })
	s.notes.withdraw(askNotice(id, consentOf(a.AgentAsk)))
	s.env.Go(func() {
		if _, err := v.host.AnswerAgent(id, answer); err != nil { // one that was over is told in 消息
			s.post(func() { delete(v.answered, id) })
			s.toast(env.Failure(i18n.T("回答没有送达"), err))
			s.listAsks()
		}
	})
	s.Redraw()
}

// askCards has every request on a card, whether the window is in front or not,
// but not beside its dialog, nor where 消息 has it already. One whose dialog waits
// for another's has its card until then.
func (s *Shell) askCards(c *ui.Context) {
	v := &s.agents
	v.now = c.Now()
	s.gotAsks()
	for _, a := range v.asks {
		if a.since.IsZero() {
			a.since = v.now
		}
		if a.carded || len(v.dialogs) > 0 && v.dialogs[0].id == a.ID {
			continue
		}
		a.carded = true
		if s.messagesShown() {
			continue
		}
		n := askNotice(a.ID, consentOf(a.AgentAsk))
		note := s.noticeNote(n)
		if a.Time.All > 0 {
			note.Left = func() (left, all time.Duration) { t := v.time(a); return t.Left, t.All }
			note.Runs = func() bool { return v.time(a).Runs }
			note.Says = func() string {
				if v.time(a).Held {
					return i18n.T("等待系统授权")
				}
				return ""
			}
		}
		s.showNote(c, note, &n)
	}
}

// askLeft says how long a request has, "" for no end.
func askLeft(t app.AgentTime) string {
	switch {
	case t.All == 0:
		return ""
	case t.Held:
		return i18n.T("等待系统授权")
	}
	n := int(math.Ceil(t.Left.Seconds()))
	return i18n.Tn(n, "%d 秒后自动拒绝", n)
}

func consentWho(req AgentConsent) string {
	if req.Agent != "" {
		return req.Agent
	}
	return "lanflow ctl"
}

// consentRemembers reports whether the request takes "always": a first
// write, and the high-impact writes of `lanflow ctl` (each run of a script
// is a connection of its own; rpc.CtlHighGrant).
func consentRemembers(req AgentConsent) bool {
	return req.Kind == "write" || (req.Kind == "high" && req.Client == "ctl")
}

func consentTitle(req AgentConsent) string {
	who := consentWho(req)
	switch req.Kind {
	case "sensitive":
		return i18n.Tf("允许「%s」读取敏感内容吗？", who)
	case "danger", "high":
		return i18n.Tf("允许「%s」执行这项操作吗？", who)
	}
	return i18n.Tf("允许「%s」修改 Lanflow 的配置吗？", who)
}

func consentBody(req AgentConsent) string {
	switch req.Kind {
	case "sensitive":
		return i18n.T("读取连接明细、日志原文或订阅内容。只对这次连接有效。")
	case "danger":
		return i18n.T("影响较大的操作。只对这一次请求有效。")
	case "high":
		if consentRemembers(req) {
			return i18n.T("来自经 lanflow ctl 运行的脚本或程序：导入或切换订阅、覆写、内核启停、系统代理、TUN。「仅本次」只对这一次运行有效；「始终允许」后，lanflow ctl 的这类操作都不再询问，可在 设置 › Agent 撤销。")
		}
		return i18n.T("导入或切换订阅、覆写、内核启停、系统代理、TUN。只对这次连接有效。")
	}
	return i18n.T("通过本机接口修改设置、规则、节点或订阅。「始终允许」可在 设置 › Agent 撤销。")
}

// consentDialog draws the dialog of the first request that is to have one. Build
// it after every other dialog: it is on top of them, where the user sees it.
func (s *Shell) consentDialog(c *ui.Context) {
	v := &s.agents
	var d *askDialog
	var a *shownAsk
	for _, x := range v.dialogs {
		if a = v.find(x.id); a != nil {
			d = x
			break
		}
	}
	was := v.shown
	if v.shown = d; d == nil {
		return
	}
	if d != was {
		a.carded = true
		s.notes.withdraw(askNotice(a.ID, consentOf(a.AgentAsk)))
		d.from, d.still = time.Time{}, d.auto || was != nil
	}
	switch {
	case !c.WindowActive():
		d.from = time.Time{} // behind another window it comes up anew
	case d.from.IsZero():
		d.from = c.Now()
	}
	deaf := false
	if d.still {
		left := askStill
		if !d.from.IsZero() {
			left = d.from.Add(askStill).Sub(c.Now())
		}
		if deaf = left > 0; deaf && !d.from.IsZero() {
			c.After(left)
		}
	}
	s.sawAsk(a.ID)
	at := v.time(a)
	if at.Runs && at.Left > 0 {
		c.After((at.Left-1)%time.Second + 1)
	}

	req := consentOf(a.AgentAsk)
	tk := env.Tokens(c)
	k := s.env.Kit
	reply := func(answer string) {
		if !deaf {
			s.answerAsk(a.ID, answer)
		}
	}
	// A press or a key that began while it is deaf counts for nothing, nor does a
	// key held down: it may be held since before the dialog came.
	button := func(kind env.ButtonKind, label, answer string) ui.Element {
		el := s.footButton(c, env.Btn{Kind: kind, Label: label}).HandleInput(func(ev ui.InputEvent) bool {
			switch {
			case ev.Kind == ui.InputPointerDown:
				d.early = deaf // taken here it would click all the same
			case ev.Kind == ui.InputKeyDown && (ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace):
				if deaf || ev.Repeat {
					return true
				}
				d.early = false
			}
			return false
		})
		if el.Clicked() {
			if !d.early {
				reply(answer)
			}
			d.early = false // a screen reader's press comes without either
		}
		return el
	}
	v.open = true
	// A key of its own has the next one's focus on 拒绝 too.
	env.Dialog(c.Key("ask:"+a.ID), &v.open, env.DialogOptions{
		Title: consentTitle(req), Width: 460, Answers: true, Still: deaf,
		Icon: func() { ui.Box(c).TextColor(tk.Warn).Children(func() { k.Icon(c, "warn", 18) }) },
	}, func() {
		env.Text(c, env.TextBody, consentBody(req)).Shrink(0)
		if req.Summary != "" {
			// A batch of changes can be long: it scrolls, so that the
			// answers below stay in view.
			env.LongText(c, req.Summary, true).Grow(1)
		}
	}, func() {
		s.dialogFooter(c, func() {
			if left := askLeft(at); left != "" {
				env.Text(c, env.TextCaption, left).TextColor(tk.Muted).Grow(1).Shrink(1).Basis(0).MinWidth(0)
			}
			button(env.Secondary, i18n.T("拒绝"), "deny").AutoFocus()
			if consentRemembers(req) {
				button(env.Secondary, i18n.T("仅本次"), "once")
				button(env.Primary, i18n.T("始终允许"), "always")
			} else {
				button(env.Primary, i18n.T("允许"), "once")
			}
		})
	})
	if !v.open { // with Esc or a click outside: a refusal
		reply("deny")
		c.Invalidate()
	}
}
