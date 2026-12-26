package remote

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/rpc"
)

// The window process's side of the split app (docs/service-split.md S2):
// reconnecting after the service process went away, and the window ops
// (internal/rpc/windowops.go).

// Reconnect configures how a lost connection is re-established.
type Reconnect struct {
	// Start is called when the service is not running (rpc.ErrNotRunning)
	// and should start it; nil only waits for it. A call returning an
	// error is retried at the next attempt.
	Start func() error
	// Ready runs on every new connection before the client uses it (the
	// window attaches itself, AttachUI); an error drops the connection
	// and the next attempt starts over.
	Ready func(c *Client, conn *rpc.Conn) error
	// OnState is told when the connection goes down (err says why) and
	// comes back (err nil). It runs on the reconnecting goroutine.
	OnState func(up bool, err error)
	// OnFail, unless nil, is told why an attempt failed while something serves
	// the interface: it refuses this window, or does not answer.
	OnFail func(err error)
	// Hold reports whether to stay down (the service is quitting on
	// purpose); checked before every attempt.
	Hold func() bool
}

// retry is the pause between attempts.
var retry = []time.Duration{100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second}

// watch waits for conn to end and reconnects.
func (cl *Client) watch(conn *rpc.Conn) {
	<-conn.Done()
	_ = conn.Close()
	cl.mu.Lock()
	if cl.conn == conn {
		cl.conn = nil
	}
	closed := cl.closed
	cl.mu.Unlock()
	if closed {
		return
	}
	r := cl.o.Reconnect
	if r.OnState != nil {
		r.OnState(false, conn.Err())
	}
	cl.forgetAll()
	var lastStart time.Time
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			time.Sleep(retry[min(attempt-1, len(retry)-1)])
		}
		cl.mu.Lock()
		closed := cl.closed
		cl.mu.Unlock()
		if closed {
			return
		}
		if r.Hold != nil && r.Hold() {
			continue
		}
		next, err := cl.dial(context.Background())
		if errors.Is(err, rpc.ErrNotRunning) && r.Start != nil {
			if lastStart.IsZero() || time.Since(lastStart) >= 5*time.Second {
				lastStart = time.Now()
				if serr := r.Start(); serr != nil {
					log.Printf("lanflow: start the service: %v", serr)
				}
			}
			continue
		}
		if err != nil {
			if r.OnFail != nil {
				r.OnFail(err)
			}
			continue
		}
		if r.Ready != nil {
			if err := r.Ready(cl, next); err != nil {
				log.Printf("lanflow: reconnect: %v", err)
				_ = next.Close()
				continue
			}
		}
		cl.mu.Lock()
		if cl.closed {
			cl.mu.Unlock()
			_ = next.Close()
			return
		}
		cl.conn = next
		subbed := cl.subbed
		cl.mu.Unlock()
		if subbed {
			if err := next.Subscribe(context.Background()); err != nil {
				_ = next.Close()
				go cl.watch(next)
				return
			}
		}
		cl.forgetAll()
		if r.OnState != nil {
			r.OnState(true, nil)
		}
		// Every snapshot may have changed: refresh all of them.
		for _, t := range allTopics {
			cl.event(string(t))
		}
		go cl.watch(next)
		return
	}
}

func (cl *Client) forgetAll() {
	if cl.cache != nil {
		cl.cache.reset()
	}
	if cl.mirror != nil {
		cl.mirror.reset()
	}
}

var allTopics = []app.Topic{app.TopicStatus, app.TopicTraffic, app.TopicMetrics, app.TopicProxies, app.TopicSubs, app.TopicConns, app.TopicLogs,
	app.TopicRules, app.TopicRuleHits, app.TopicExits, app.TopicNet, app.TopicSettings, app.TopicNotice, app.TopicCoreDownload, app.TopicCores,
	app.TopicProbe, app.TopicStats, app.TopicProcIcons, app.TopicCapture, app.TopicMessages,
	app.TopicPerms}

// windowCall calls a window op on conn (the current one when nil).
func (cl *Client) windowCall(conn *rpc.Conn, method string, args []any, out any) error {
	return cl.windowCallTimeout(conn, method, args, out, 10*time.Second)
}

func (cl *Client) windowCallTimeout(conn *rpc.Conn, method string, args []any, out any, timeout time.Duration) error {
	if conn == nil {
		conn = cl.Conn()
	}
	if conn == nil {
		return ErrDisconnected
	}
	if args == nil {
		args = []any{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return conn.Call(ctx, method, args, out)
}

// AttachUI makes this process the window (rpc.AttachResult); conn is the
// connection to use (Reconnect.Ready passes the new one), nil = current.
func (cl *Client) AttachUI(conn *rpc.Conn, arg string) (rpc.AttachResult, error) {
	var res []rpc.AttachResult
	if err := cl.windowCall(conn, "AttachUI", []any{arg}, &res); err != nil {
		return rpc.AttachResult{}, err
	}
	if len(res) == 0 {
		return rpc.AttachResult{}, errors.New("AttachUI: empty result")
	}
	cl.detachMu.Lock()
	cl.detached = false
	cl.detachMu.Unlock()
	return res[0], nil
}

// DetachUI tells the service the window is closing; it waits a second at
// most (the window is on its way out either way). Until AttachUI, further calls
// only wait for the first.
func (cl *Client) DetachUI() error {
	cl.detachMu.Lock()
	defer cl.detachMu.Unlock()
	if cl.detached {
		return nil
	}
	cl.detached = true
	return cl.windowCallTimeout(nil, "DetachUI", nil, nil, time.Second)
}

// QuitService quits Lanflow: the service process restores the system
// proxy, stops and tells the window to quit (rpc.UIQuit).
func (cl *Client) QuitService() error { return cl.windowCall(nil, "QuitService", nil, nil) }

// SetBackground passes the window's visibility to the service (the
// optional interface the shell looks for).
func (cl *Client) SetBackground(hidden bool) {
	if hidden && cl.cache != nil {
		cl.cache.clear()
	}
	cl.hidden.send(cl, "SetBackground", hidden)
}

// SetFront tells the service whether the window is in front, which then shows
// no system notifications (another interface the shell looks for).
func (cl *Client) SetFront(front bool) { cl.front.send(cl, "SetFront", front) }

// lastWord sends a value of the window that window events change. They come on
// the main thread, so the call goes out on a goroutine; the latest value wins.
type lastWord struct {
	mu   sync.Mutex
	want *bool
	busy bool
}

func (w *lastWord) send(cl *Client, method string, v bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.want = &v
	if w.busy {
		return
	}
	w.busy = true
	go func() {
		for {
			w.mu.Lock()
			want := w.want
			w.want = nil
			if want == nil {
				w.busy = false
				w.mu.Unlock()
				return
			}
			w.mu.Unlock()
			if err := cl.windowCallTimeout(nil, method, []any{*want}, nil, 2*time.Second); err != nil {
				cl.setErr(err)
			}
		}
	}()
}

// SetShortcut registers a global shortcut in the service process.
func (cl *Client) SetShortcut(action, acc string) error {
	return cl.windowCall(nil, "SetShortcut", []any{action, acc}, nil)
}

// TrayDark asks the service, which has the tray, whether the menu bar is
// dark; known is false when it cannot tell.
func (cl *Client) TrayDark() (dark, known bool) {
	var out []bool
	if err := cl.windowCallTimeout(nil, "TrayDark", nil, &out, 2*time.Second); err != nil || len(out) != 2 {
		return false, false
	}
	return out[0], out[1]
}

// AgentAsks are the agents' requests that wait for the user, which the service
// has; this and the next two are an optional interface the shell looks for.
func (cl *Client) AgentAsks() ([]app.AgentAsk, error) {
	var out [][]app.AgentAsk
	if err := cl.windowCall(nil, "AgentAsks", nil, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out[0], nil
}

// AnswerAgent answers one; ok is false when it waits no longer.
func (cl *Client) AnswerAgent(id, answer string) (ok bool, err error) {
	var out []bool
	if err := cl.windowCall(nil, "AnswerAgent", []any{id, answer}, &out); err != nil {
		return false, err
	}
	return len(out) > 0 && out[0], nil
}

// GotAgent tells that the window has one and shows it, if after others; ok is
// false when it waits no longer.
func (cl *Client) GotAgent(id string) (ok bool, err error) {
	var out []bool
	if err := cl.windowCall(nil, "GotAgent", []any{id}, &out); err != nil {
		return false, err
	}
	return len(out) > 0 && out[0], nil
}

// MissedAgent tells that the window cannot show one it was asked to.
func (cl *Client) MissedAgent(id string) error {
	return cl.windowCall(nil, "MissedAgent", []any{id}, nil)
}

// SawAgent tells that the user can see one, and returns how long it has; ok is
// false when it waits no longer.
func (cl *Client) SawAgent(id string) (t app.AgentTime, ok bool, err error) {
	var out []json.RawMessage
	if err := cl.windowCall(nil, "SawAgent", []any{id}, &out); err != nil {
		return t, false, err
	}
	if len(out) != 2 {
		return t, false, errors.New("SawAgent: malformed result")
	}
	if err := errors.Join(json.Unmarshal(out[0], &t), json.Unmarshal(out[1], &ok)); err != nil {
		return t, false, err
	}
	return t, ok, nil
}

// RetryTray has the service do again what failed last of its tray and shortcuts.
func (cl *Client) RetryTray() error { return cl.windowCall(nil, "RetryTray", nil, nil) }

// CacheUsage and CleanCaches are the optional cache API of 设置 › 数据.
func (cl *Client) CacheUsage() []app.CacheItem {
	var out [][]app.CacheItem
	if err := cl.windowCall(nil, "CacheUsage", nil, &out); err != nil || len(out) == 0 {
		return nil
	}
	return out[0]
}

func (cl *Client) CleanCaches() (int64, error) {
	var out []int64
	if err := cl.windowCall(nil, "CleanCaches", nil, &out); err != nil {
		return 0, err
	}
	if len(out) == 0 {
		return 0, nil
	}
	return out[0], nil
}
