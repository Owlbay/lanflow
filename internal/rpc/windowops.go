package rpc

import (
	"encoding/json"
	"log"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
)

// Window ops: the methods the window process uses to live beside the
// service process (docs/service-split.md S2). All are LevelUI, so no
// agent can call them.
//
//   - AttachUI(arg): the window process announces itself. When another
//     window process is attached (or the serving process has the window
//     itself), that one is asked to show (UICommand UIShow with arg) and
//     the caller is told to exit (Forwarded); otherwise the caller becomes
//     the window and the service leaves its background pace.
//   - DetachUI(): the window is closing; a later AttachUI takes over.
//   - QuitService(): 退出 Lanflow, confirmed in the window: the serving process
//     quits (restoring the system proxy) and tells the window to quit.
//   - SetBackground(hidden): the window's visibility (app.Service paces
//     its streams by it).
//   - SetFront(front): whether the window is in front, which decides who tells
//     a notice, it or the system (specs/notifications §1).
//   - SetShortcut(action, acc): registers a global shortcut in the serving
//     process, which holds them (hotkey.Registrar of the settings page).
//   - TrayDark(): whether the menu bar the tray's icon is on is dark, for the
//     settings page's preview of it.
//   - AgentAsks(), AnswerAgent(id, answer), GotAgent(id), MissedAgent(id),
//     SawAgent(id): the agents' requests that wait for the user, who answers them in the window
//     (specs/notifications §8). An agent that could call one would allow itself
//     what it asks for.
//   - RetryTray(): does again what failed last of the menu bar icon's panel, its
//     menu and the shortcuts, which the service process has.
//   - CacheUsage(), CleanCaches(): the optional cache API (设置 › 数据).

// Host is what the window ops need of the serving process.
type Host interface {
	// Split reports whether the window runs in its own process. False is
	// the single process: AttachUI then always forwards to ShowWindow.
	Split() bool
	// ShowWindow brings up the window of the single process (Split false).
	ShowWindow(arg string)
	SetBackground(hidden bool)
	Quit()
	SetShortcut(action, acc string) error
}

// TrayHost is the optional side of a Host that has the tray.
type TrayHost interface {
	// TrayDark reports whether the bar the tray's icon is on is dark; known
	// is false while there is no tray.
	TrayDark() (dark, known bool)
}

// AgentHost is the optional side of a Host that asks the user about the agents'
// requests.
type AgentHost interface {
	// AgentAsks are the requests that wait for an answer, oldest first.
	AgentAsks() []app.AgentAsk
	// AnswerAgent answers the request id with an Answer; ok is false for one
	// that waits no longer.
	AnswerAgent(id, answer string) (ok bool)
	// GotAgent is told that the window has the request id, and shows it, if after
	// others: no dialog of the system is to ask in its place. ok is false for
	// one that waits no longer.
	GotAgent(id string) (ok bool)
	// MissedAgent is told that the window was asked to show the request id and
	// cannot: a dialog of the system asks. It does not wait for the answer.
	MissedAgent(id string)
	// SawAgent is told that the user can see the request id in the window; ok
	// is false for one that waits no longer.
	SawAgent(id string) (t app.AgentTime, ok bool)
}

// RetryHost is the optional side of a Host whose tray and shortcuts do things
// that can fail.
type RetryHost interface {
	// RetryTray does again what failed last. That it goes wrong again is told as
	// the first time.
	RetryTray() error
}

// FrontHost is the optional side of a Host that shows the system's
// notifications.
type FrontHost interface {
	// WindowAttached is told that a window attached, which says where it is
	// (SetFront) as soon as it knows.
	WindowAttached()
	// SetFront is told whether the window is in front.
	SetFront(front bool)
	// WindowGone is told that it detached, or that its connection ended.
	WindowGone()
}

// AttachResult is what AttachUI returns.
type AttachResult struct {
	// Forwarded: a window already exists and was asked to show; the
	// caller should exit.
	Forwarded bool `json:"forwarded"`
	PID       int  `json:"pid"`
	// Split is false when the serving process is the single process (an
	// older or single-process Lanflow with its own window).
	Split bool `json:"split"`
}

type cacheAPI interface {
	CacheUsage() []app.CacheItem
	CleanCaches() (freed int64, err error)
}

func windowOp(name, doc string, params []Param, results []string, hasErr bool, run func(s *Server, ss *session, args []json.RawMessage) (any, error)) {
	agentOps[name] = agentOp{
		Method: Method{Name: name, Agent: true, Level: LevelUI, Params: params, Results: results, Error: hasErr, Doc: doc},
		run: func(s *Server, ss *session, args []json.RawMessage) (any, error) {
			if ss.identity().Kind != KindUI {
				return nil, denied("%s 只供 Lanflow 界面调用", name)
			}
			if s.o.Host == nil && name != "CacheUsage" && name != "CleanCaches" {
				return nil, &Error{Code: CodeNoMethod, Message: i18n.Tf("这个 Lanflow 进程不提供 %s", name)}
			}
			return run(s, ss, args)
		},
	}
}

func init() {
	windowOp("AttachUI", "AttachUI makes the caller the window process, or asks the window that exists to show arg (Forwarded).",
		[]Param{{Name: "arg", Type: "string"}}, []string{"rpc.AttachResult"}, false,
		func(s *Server, ss *session, args []json.RawMessage) (any, error) {
			var arg string
			_ = json.Unmarshal(args[0], &arg)
			return []any{s.attachUI(ss, arg)}, nil
		})
	windowOp("DetachUI", "DetachUI tells the service that the window is closing.", nil, nil, false,
		func(s *Server, ss *session, _ []json.RawMessage) (any, error) {
			s.detachUI(ss)
			return []any{}, nil
		})
	windowOp("QuitService", "QuitService quits Lanflow (the service process), as confirmed in the window.", nil, nil, false,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			go s.o.Host.Quit() // after the reply
			return []any{}, nil
		})
	windowOp("SetBackground", "SetBackground passes the window's visibility to the service.",
		[]Param{{Name: "hidden", Type: "bool"}}, nil, false,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			var hidden bool
			_ = json.Unmarshal(args[0], &hidden)
			s.o.Host.SetBackground(hidden)
			return []any{}, nil
		})
	windowOp("SetFront", "SetFront tells the service whether the window is in front.",
		[]Param{{Name: "front", Type: "bool"}}, nil, false,
		func(s *Server, ss *session, args []json.RawMessage) (any, error) {
			var front bool
			_ = json.Unmarshal(args[0], &front)
			s.tellHost(func(ui *session) bool { return ui == ss }, func(h FrontHost) { h.SetFront(front) })
			return []any{}, nil
		})
	windowOp("SetShortcut", "SetShortcut registers acc (\"\" = none) as the global shortcut of action in the service process.",
		[]Param{{Name: "action", Type: "string"}, {Name: "acc", Type: "string"}}, nil, true,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			var action, acc string
			_ = json.Unmarshal(args[0], &action)
			_ = json.Unmarshal(args[1], &acc)
			return []any{}, s.o.Host.SetShortcut(action, acc)
		})
	windowOp("TrayDark", "TrayDark reports whether the bar the tray's icon is on is dark, and whether that is known.",
		nil, []string{"bool", "bool"}, false,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			h, ok := s.o.Host.(TrayHost)
			if !ok {
				return []any{false, false}, nil
			}
			dark, known := h.TrayDark()
			return []any{dark, known}, nil
		})
	agentHost := func(s *Server) (AgentHost, error) {
		h, ok := s.o.Host.(AgentHost)
		if !ok {
			return nil, &Error{Code: CodeNoMethod, Message: i18n.Tf("这个 Lanflow 进程不提供 %s", "AgentAsks")}
		}
		return h, nil
	}
	windowOp("AgentAsks", "AgentAsks lists the agents' requests that wait for the user's answer, oldest first.",
		nil, []string{"[]app.AgentAsk"}, true,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			h, err := agentHost(s)
			if err != nil {
				return nil, err
			}
			return []any{h.AgentAsks()}, nil
		})
	windowOp("AnswerAgent", "AnswerAgent answers the request id with \"once\", \"always\" or \"deny\"; false when it waits no longer.",
		[]Param{{Name: "id", Type: "string"}, {Name: "answer", Type: "string"}}, []string{"bool"}, true,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			h, err := agentHost(s)
			if err != nil {
				return nil, err
			}
			var id, answer string
			_ = json.Unmarshal(args[0], &id)
			_ = json.Unmarshal(args[1], &answer)
			switch Answer(answer) {
			case AnswerOnce, AnswerAlways, AnswerDeny:
			default:
				return nil, &Error{Code: CodeInvalidParams, Message: "AnswerAgent: " + answer}
			}
			return []any{h.AnswerAgent(id, answer)}, nil
		})
	windowOp("GotAgent", "GotAgent tells that the window has the request id and shows it, if after others, so that no dialog of the system is to; its time does not run by that. False when it waits no longer.",
		[]Param{{Name: "id", Type: "string"}}, []string{"bool"}, true,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			h, err := agentHost(s)
			if err != nil {
				return nil, err
			}
			var id string
			_ = json.Unmarshal(args[0], &id)
			return []any{h.GotAgent(id)}, nil
		})
	windowOp("MissedAgent", "MissedAgent tells that the window was asked to show the request id and cannot, so that a dialog of the system asks.",
		[]Param{{Name: "id", Type: "string"}}, nil, true,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			h, err := agentHost(s)
			if err != nil {
				return nil, err
			}
			var id string
			_ = json.Unmarshal(args[0], &id)
			h.MissedAgent(id)
			return nil, nil
		})
	windowOp("SawAgent", "SawAgent tells that the user can see the request id, whose time runs from then on at the latest; false when it waits no longer.",
		[]Param{{Name: "id", Type: "string"}}, []string{"app.AgentTime", "bool"}, true,
		func(s *Server, _ *session, args []json.RawMessage) (any, error) {
			h, err := agentHost(s)
			if err != nil {
				return nil, err
			}
			var id string
			_ = json.Unmarshal(args[0], &id)
			t, ok := h.SawAgent(id)
			return []any{t, ok}, nil
		})
	windowOp("RetryTray", "RetryTray does again what failed last of the tray and the shortcuts.", nil, nil, true,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			h, ok := s.o.Host.(RetryHost)
			if !ok {
				return nil, &Error{Code: CodeNoMethod, Message: i18n.Tf("这个 Lanflow 进程不提供 %s", "RetryTray")}
			}
			return []any{}, h.RetryTray()
		})
	windowOp("CacheUsage", "CacheUsage reports the caches on disk (设置 › 数据); empty when the service has none.",
		nil, []string{"[]app.CacheItem"}, false,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			c, ok := s.o.API.(cacheAPI)
			if !ok {
				return []any{[]app.CacheItem{}}, nil
			}
			return []any{c.CacheUsage()}, nil
		})
	windowOp("CleanCaches", "CleanCaches empties the caches and returns the bytes freed.",
		nil, []string{"int64"}, true,
		func(s *Server, _ *session, _ []json.RawMessage) (any, error) {
			c, ok := s.o.API.(cacheAPI)
			if !ok {
				return []any{int64(0)}, nil
			}
			n, err := c.CleanCaches()
			return []any{n}, err
		})
}

func (s *Server) attachUI(ss *session, arg string) AttachResult {
	res := AttachResult{PID: pid(), Split: s.o.Host.Split()}
	if !res.Split {
		s.o.Host.ShowWindow(arg)
		res.Forwarded = true
		return res
	}
	s.mu.Lock()
	for {
		cur := s.ui
		if cur == nil || cur == ss || cur.ctx.Err() != nil {
			break
		}
		s.mu.Unlock()
		if cur.sendUI(UICommand{Cmd: UIShow, Arg: arg}) {
			res.Forwarded = true
			return res
		}
		// The window cannot be reached: it closed its connection, and the
		// service has not read the end of it yet (a window that quits and
		// opens again at once). The caller becomes the window instead of
		// being sent to one that is gone.
		s.mu.Lock()
		if s.ui == cur {
			s.ui = nil
		}
	}
	s.ui = ss
	s.mu.Unlock()
	s.o.Host.SetBackground(false)
	s.tellHost(func(ui *session) bool { return ui == ss }, FrontHost.WindowAttached)
	return res
}

// detachUI forgets ss as the window process; the service goes back to
// its background pace.
func (s *Server) detachUI(ss *session) {
	ss.windowGone()
	s.mu.Lock()
	was := s.ui == ss
	if was {
		s.ui = nil
	}
	s.mu.Unlock()
	if was && s.o.Host != nil {
		s.o.Host.SetBackground(true)
		s.tellHost(func(ui *session) bool { return ui == nil }, FrontHost.WindowGone)
	}
}

// tellHost has tell say where the window is, unless the window process, nil for
// none, is no longer of: calls come at once, and one of a window that is gone
// may come late.
func (s *Server) tellHost(of func(ui *session) bool, tell func(FrontHost)) {
	h, ok := s.o.Host.(FrontHost)
	if !ok {
		return
	}
	s.frontMu.Lock()
	defer s.frontMu.Unlock()
	s.mu.Lock()
	is := of(s.ui)
	s.mu.Unlock()
	if is {
		tell(h)
	}
}

// UIAttached reports whether a window process is attached.
func (s *Server) UIAttached() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ui != nil
}

// SendUI sends a command to the attached window process; false when none
// or when the attached session is closing or failed before sending.
func (s *Server) SendUI(cmd, arg string) bool {
	s.mu.Lock()
	cur := s.ui
	s.mu.Unlock()
	if cur == nil {
		return false
	}
	return cur.sendUI(UICommand{Cmd: cmd, Arg: arg})
}

func (ss *session) sendUI(u UICommand) bool {
	if ss.ctx.Err() != nil {
		return false
	}
	b, err := json.Marshal(u)
	if err != nil {
		log.Printf("lanflow: local api: ui command: %v", err)
		return false
	}
	// Waited for, briefly: the caller may quit right after (UIQuit).
	om := ss.enqueue(message{Method: "ui", Params: b}, "", true)
	if om == nil {
		return false
	}
	select {
	case <-om.done:
		return om.err == nil
	case <-ss.wdone:
		return false
	case <-time.After(flushTimeout):
		return true
	}
}
