package rpc_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/ctl"
	"lanflow/internal/mcp"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/rpc"
)

// TestAgentDeadline: a request is refused a minute after the user could first
// see it, and two after it came whatever happens. While the system asks for a
// permission the minute stands still.
func TestAgentDeadline(t *testing.T) {
	const ms = time.Second
	for _, tc := range []struct {
		name string
		// what happens, at how many seconds: seen, ask (the system does), done
		seen, ask, done int
		want            time.Duration
	}{
		{"never in sight", -1, -1, -1, 120 * ms},
		{"in sight at once", 0, -1, -1, 60 * ms},
		{"in sight after a while", 25, -1, -1, 85 * ms},
		{"in sight late", 100, -1, -1, 120 * ms},
		{"a prompt in between", 0, 20, 35, 75 * ms},
		{"a prompt that stays", 0, 20, -1, 120 * ms},
		{"a prompt at the end", 0, 50, 119, 120 * ms},
		{"a prompt from before", 10, 0, 40, 100 * ms},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				api := fake.NewInstant()
				var cause error
				var times []app.AgentTime
				began := time.Now()
				ask := func(ctx context.Context, c rpc.Consent) (rpc.Answer, error) {
					for sec := 0; ; sec++ {
						if sec == tc.ask {
							api.SetPermissionWaiting(perm.Location, true)
						}
						if sec == tc.done {
							api.SetPermissionWaiting(perm.Location, false)
						}
						if sec == tc.seen {
							c.Clock.Seen()
						}
						times = append(times, c.Clock.Time())
						select {
						case <-ctx.Done():
							cause = context.Cause(ctx)
							return "", ctx.Err()
						case <-time.After(time.Second):
						}
					}
				}
				_, err := rpc.Ask(t.Context(), api, ask, rpc.Consent{Client: "mcp:claude", Kind: rpc.LevelWrite})
				took := time.Since(began)
				synctest.Wait()
				if code(err) != rpc.CodeConsent || took != tc.want || !errors.Is(cause, rpc.ErrAskTimedOut) {
					t.Fatalf("refused after %s with %v, the prompt told %v; want %s", took, err, cause, tc.want)
				}
				for sec, at := range times {
					held := tc.ask >= 0 && sec >= tc.ask && (tc.done < 0 || sec < tc.done)
					if at.Held != held || at.Runs != (tc.seen >= 0 && sec >= tc.seen && !held) || at.All != time.Minute || at.Cap != time.Duration(120-sec)*time.Second {
						t.Fatalf("at %d s: %+v", sec, at)
					}
				}
			})
		})
	}
}

// An answer counts until then, and a caller that goes is no answer in time.
func TestAgentDeadlineEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := fake.NewInstant()
		late := func(d time.Duration) rpc.PromptFunc {
			return func(ctx context.Context, c rpc.Consent) (rpc.Answer, error) {
				c.Clock.Seen()
				time.Sleep(d) // it does not look at ctx
				return rpc.AnswerAlways, nil
			}
		}
		if a, err := rpc.Ask(t.Context(), api, late(59*time.Second), rpc.Consent{}); a != rpc.AnswerAlways || err != nil {
			t.Errorf("in time: %q, %v", a, err)
		}
		if a, err := rpc.Ask(t.Context(), api, late(61*time.Second), rpc.Consent{}); a != "" || code(err) != rpc.CodeConsent {
			t.Errorf("late: %q, %v", a, err)
		}
		time.Sleep(time.Minute)

		var cause error
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		_, _ = rpc.Ask(ctx, api, func(ctx context.Context, c rpc.Consent) (rpc.Answer, error) {
			<-ctx.Done()
			cause = context.Cause(ctx)
			return "", ctx.Err()
		}, rpc.Consent{})
		synctest.Wait()
		if cause == nil || errors.Is(cause, rpc.ErrAskTimedOut) {
			t.Errorf("the caller went: %v", cause)
		}
	})
}

// askHost has requests that wait.
type askHost struct {
	testWindowHost
	asks     []app.AgentAsk
	answered []string
	seen     []string
	got      []string
	missed   []string
	retried  int
}

func (h *askHost) AgentAsks() []app.AgentAsk { return h.asks }
func (h *askHost) AnswerAgent(id, answer string) bool {
	h.answered = append(h.answered, id+" "+answer)
	return id == "a1"
}
func (h *askHost) GotAgent(id string) bool {
	h.got = append(h.got, id)
	return id == "a1"
}
func (h *askHost) MissedAgent(id string) { h.missed = append(h.missed, id) }
func (h *askHost) SawAgent(id string) (app.AgentTime, bool) {
	h.seen = append(h.seen, id)
	return app.AgentTime{Left: 42 * time.Second, All: time.Minute, Cap: 90 * time.Second, Runs: true}, id == "a1"
}
func (h *askHost) RetryTray() error { h.retried++; return errors.New("again") }

// TestOnlyWindowAnswers: the window sees the agents' requests and answers them.
// No agent can: it would allow itself what it asks for.
func TestOnlyWindowAnswers(t *testing.T) {
	dir := shortDir(t)
	setPipe(t, dir)
	host := &askHost{asks: []app.AgentAsk{{ID: "a1", Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: "SetMode(global)"}}}
	srv, err := rpc.Start(dir, rpc.Options{API: fake.NewInstant(), Version: "test", AuditDir: filepath.Join(dir, "logs"), Host: host,
		Prompt: func(context.Context, rpc.Consent) (rpc.Answer, error) { return rpc.AnswerAlways, nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	dial := func(ctx context.Context, client string) *remote.Client {
		t.Helper()
		c, err := remote.Dial(ctx, remote.Options{DataDir: dir, Client: client, Version: "test", Reveal: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	terminal := rpc.WithInteractive(t.Context())
	for who, c := range map[string]*remote.Client{
		"MCP": dial(t.Context(), "mcp:claude"), "a script": dial(t.Context(), "ctl"), "ctl at a terminal": dial(terminal, "ctl"),
	} {
		if err := c.SetMode(model.ModeGlobal); err != nil { // all that can be allowed is
			t.Fatalf("%s: %v", who, err)
		}
		if asks, err := c.AgentAsks(); code(err) != rpc.CodeDenied || len(asks) != 0 {
			t.Errorf("%s: AgentAsks %v, %v", who, asks, err)
		}
		for _, a := range []rpc.Answer{rpc.AnswerOnce, rpc.AnswerAlways, rpc.AnswerDeny} {
			if ok, err := c.AnswerAgent("a1", string(a)); code(err) != rpc.CodeDenied || ok {
				t.Errorf("%s: AnswerAgent %v, %v", who, ok, err)
			}
		}
		if ok, err := c.GotAgent("a1"); code(err) != rpc.CodeDenied || ok {
			t.Errorf("%s: GotAgent %v, %v", who, ok, err)
		}
		if err := c.MissedAgent("a1"); code(err) != rpc.CodeDenied {
			t.Errorf("%s: MissedAgent %v", who, err)
		}
		if _, ok, err := c.SawAgent("a1"); code(err) != rpc.CodeDenied || ok {
			t.Errorf("%s: SawAgent %v, %v", who, ok, err)
		}
		if err := c.RetryTray(); code(err) != rpc.CodeDenied {
			t.Errorf("%s: RetryTray %v", who, err)
		}
	}
	if len(host.answered)+len(host.seen)+len(host.got)+len(host.missed)+host.retried != 0 {
		t.Fatalf("an agent came through: %+v", host)
	}
	for _, m := range []string{"AgentAsks", "AnswerAgent", "GotAgent", "MissedAgent", "SawAgent", "RetryTray"} {
		if op, ok := rpc.Lookup(m); !ok || op.Level != rpc.LevelUI { // which keeps it out of MCP's tools
			t.Errorf("%s: level %q", m, op.Level)
		}
	}

	ui := dial(terminal, "ui")
	if asks, err := ui.AgentAsks(); err != nil || len(asks) != 1 || asks[0] != host.asks[0] {
		t.Errorf("the window: AgentAsks %+v, %v", asks, err)
	}
	if at, ok, err := ui.SawAgent("a1"); err != nil || !ok || at.Left != 42*time.Second || !at.Runs {
		t.Errorf("the window: SawAgent %+v, %v, %v", at, ok, err)
	}
	if ok, err := ui.GotAgent("a1"); err != nil || !ok || !slices.Equal(host.got, []string{"a1"}) || len(host.seen) != 1 {
		t.Errorf("the window: GotAgent %v, %v, got %q, seen %q", ok, err, host.got, host.seen)
	}
	if err := ui.MissedAgent("a1"); err != nil || !slices.Equal(host.missed, []string{"a1"}) {
		t.Errorf("the window: MissedAgent %v, missed %q", err, host.missed)
	}
	if ok, err := ui.GotAgent("gone"); err != nil || ok {
		t.Errorf("one that is over: GotAgent %v, %v", ok, err)
	}
	if ok, err := ui.AnswerAgent("a1", "once"); err != nil || !ok {
		t.Errorf("the window: AnswerAgent %v, %v", ok, err)
	}
	if ok, err := ui.AnswerAgent("gone", "always"); err != nil || ok {
		t.Errorf("one that is over: %v, %v", ok, err)
	}
	if _, err := ui.AnswerAgent("a1", "yes"); code(err) != rpc.CodeInvalidParams || len(host.answered) != 2 {
		t.Errorf("no answer: %v, %q", err, host.answered)
	}
	if err := ui.RetryTray(); err == nil || host.retried != 1 {
		t.Errorf("the window: RetryTray %v, %d times", err, host.retried)
	}
}

// TestAskNoneGone: calls that wait behind the one the user is asked about ask
// nothing once their caller is gone.
func TestAskNoneGone(t *testing.T) {
	dir := shortDir(t)
	setPipe(t, dir)
	var asked atomic.Int32
	first := make(chan struct{}, 9)
	audit := filepath.Join(dir, "logs")
	srv, err := rpc.Start(dir, rpc.Options{API: fake.NewInstant(), Version: "test", AuditDir: audit,
		Prompt: func(ctx context.Context, _ rpc.Consent) (rpc.Answer, error) {
			asked.Add(1)
			first <- struct{}{}
			<-ctx.Done()
			return "", ctx.Err()
		}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := remote.Dial(t.Context(), remote.Options{DataDir: dir, Client: "mcp:claude", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	const calls = 5
	for range calls {
		go func() { _ = c.SetMode(model.ModeGlobal) }()
	}
	<-first
	time.Sleep(300 * time.Millisecond) // the others wait behind it
	_ = c.Close()
	select {
	case <-first:
	case <-time.After(2 * time.Second):
	}
	_ = srv.Close()
	if n := asked.Load(); n != 1 {
		t.Errorf("the user was asked %d times for a caller that is gone", n)
	}
}

// TestClientsWaitLonger: ctl and MCP still wait as the time for the user's
// approval is over, to hear so, and for what was approved at the last moment.
func TestClientsWaitLonger(t *testing.T) {
	const work = 30 * time.Second
	for name, d := range map[string]time.Duration{"ctl": ctl.Timeout, "MCP": mcp.Timeout} {
		if d < rpc.ConsentCap+work {
			t.Errorf("%s waits %s, the user has %s", name, d, rpc.ConsentCap)
		}
	}
}
