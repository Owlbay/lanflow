package perm

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"lanflow/internal/platform/notify"
)

// TestToastState: Windows asks nobody, but the user and the administrator can
// turn all notifications off.
func TestToastState(t *testing.T) {
	n := func(v uint64) *uint64 { return &v }
	for _, c := range []struct {
		forbidden, enabled *uint64
		want               State
	}{
		{nil, nil, NotNeeded},
		{n(0), n(1), NotNeeded},
		{nil, n(0), Blocked},
		{n(1), nil, Restricted},
		{n(1), n(0), Restricted}, // the switch does not help then
	} {
		if got := toastState(c.forbidden, c.enabled); got != c.want {
			t.Errorf("%v, %v: %s, want %s", c.forbidden, c.enabled, got, c.want)
		}
	}
}

// TestToastSetting: the same for what Windows says of Lanflow alone.
func TestToastSetting(t *testing.T) {
	for set, want := range map[notify.Switch]State{
		notify.On: NotNeeded, notify.OffForApp: Blocked, notify.OffForUser: Blocked, notify.OffByPolicy: Restricted, 9: NotNeeded,
	} {
		if got := toastSetting(set); got != want {
			t.Errorf("%d: %s, want %s", set, got, want)
		}
	}
}

// TestAndroidState: Android asks twice at most. Before the first time and
// after the second it says the same, so the first no is remembered.
func TestAndroidState(t *testing.T) {
	for _, c := range []struct {
		name     string
		a        androidAccess
		want     State
		remember bool
	}{
		{"not asked", androidAccess{asks: true}, NotAsked, false},
		{"allowed", androidAccess{asks: true, granted: true, enabled: true}, Allowed, false},
		{"allowed after a no", androidAccess{asks: true, granted: true, enabled: true, refused: true}, Allowed, false},
		{"refused once", androidAccess{asks: true, rationale: true}, Denied, true},
		{"refused once, remembered", androidAccess{asks: true, rationale: true, refused: true}, Denied, true},
		{"refused twice", androidAccess{asks: true, refused: true}, Blocked, true},
		{"turned off in the settings", androidAccess{asks: true, granted: true}, Blocked, false},
		{"Android 12", androidAccess{granted: true, enabled: true}, Allowed, false},
		{"Android 12, turned off", androidAccess{granted: true}, Blocked, false},
	} {
		if got := c.a.state(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if got := c.a.remember(); got != c.remember {
			t.Errorf("%s: remembered as refused: %v", c.name, got)
		}
	}
}

// TestAndroidAnswer: closing the prompt is not a no, which Android does not
// tell apart, and leaves it to be asked again.
func TestAndroidAnswer(t *testing.T) {
	fresh := androidAccess{asks: true}
	once := androidAccess{asks: true, rationale: true, refused: true}
	for _, c := range []struct {
		name          string
		before, after androidAccess
		took          time.Duration
		want          State
		refused       bool
	}{
		{"allowed", fresh, androidAccess{asks: true, granted: true, enabled: true}, 3 * time.Second, Allowed, false},
		{"allowed the second time", once, androidAccess{asks: true, granted: true, enabled: true, refused: true}, 3 * time.Second, Allowed, false},
		{"closed", fresh, fresh, 3 * time.Second, Dismissed, false},
		{"refused", fresh, androidAccess{asks: true, rationale: true}, 3 * time.Second, Denied, true},
		{"closed the second time", once, once, 3 * time.Second, Dismissed, true},
		{"refused the second time", once, androidAccess{asks: true, refused: true}, 3 * time.Second, Blocked, true},
		{"no prompt: refused under an earlier version", fresh, fresh, 20 * time.Millisecond, Blocked, true},
	} {
		if got, refused := androidAnswer(c.before, c.after, c.took); got != c.want || refused != c.refused {
			t.Errorf("%s: %s, remembered %v; want %s, %v", c.name, got, refused, c.want, c.refused)
		}
	}
}

// phone is an Android whose prompts prompt answers; nil leaves them there.
type phone struct {
	mu      sync.Mutex
	is      androidAccess
	prompt  func(ctx context.Context) (bool, error)
	prompts int
	ended   chan struct{} // a request that was given up
}

func (p *phone) access(ctx context.Context) (androidAccess, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.is, ctx.Err()
}

func (p *phone) request(ctx context.Context) (bool, error) {
	p.mu.Lock()
	p.prompts++
	prompt := p.prompt
	p.mu.Unlock()
	if prompt != nil {
		return prompt(ctx)
	}
	<-ctx.Done()
	p.ended <- struct{}{}
	return false, ctx.Err()
}

func (p *phone) setRefused(ctx context.Context, on bool) error {
	p.set(func(a *androidAccess) { a.refused = on })
	return ctx.Err()
}

func (p *phone) set(change func(*androidAccess)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(&p.is)
}

// TestAskAndroidUnanswered: Android never tells of a prompt that went with the
// task. Asking ends all the same, as no refusal, and can be done again; what
// the user allows in the settings meanwhile counts.
func TestAskAndroidUnanswered(t *testing.T) {
	const never = time.Hour
	allow := func(a *androidAccess) { a.granted, a.enabled = true, true }
	ask := func(t *testing.T, p *phone, poll, giveUp time.Duration) State {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		cancel() // called off: the prompt stays
		type result struct {
			st  State
			err error
		}
		done := make(chan result, 1)
		go func() { st, err := askAndroid(ctx, p, poll, giveUp); done <- result{st, err} }()
		select {
		case r := <-done:
			if r.err != nil {
				t.Errorf("err = %v", r.err)
			}
			return r.st
		case <-time.After(10 * time.Second):
			t.Fatal("still asking")
			return ""
		}
	}
	gaveUp := func(t *testing.T, p *phone) {
		t.Helper()
		select {
		case <-p.ended:
		case <-time.After(10 * time.Second):
			t.Error("the request is still there")
		}
	}
	for _, before := range []androidAccess{{asks: true}, {asks: true, rationale: true, refused: true}} {
		t.Run(string(before.state()), func(t *testing.T) {
			p := &phone{is: before, ended: make(chan struct{}, 1)}
			if st := ask(t, p, never, time.Millisecond); st != NotAsked {
				t.Errorf("left alone: %s", st)
			}
			gaveUp(t, p)
			// The Activity that asked is gone: known at once.
			p.prompt = func(context.Context) (bool, error) { return false, nil }
			if st := ask(t, p, never, never); st != NotAsked {
				t.Errorf("gone: %s", st)
			}
			if p.is != before {
				t.Errorf("stands at %+v, was %+v", p.is, before)
			}
			// Allowed in the settings, while it waits.
			p.prompt = nil
			time.AfterFunc(20*time.Millisecond, func() { p.set(allow) })
			if st := ask(t, p, time.Millisecond, never); st != Allowed {
				t.Errorf("allowed in the settings: %s", st)
			}
			gaveUp(t, p)
			if p.is.refused {
				t.Error("a refusal is remembered of what is allowed")
			}
			if p.prompts != 3 {
				t.Errorf("%d prompts, want 3", p.prompts)
			}
		})
	}
}

// TestAskAndroidAnswered: an answer counts as androidAnswer has it, by how
// Android stands after it, and a no is remembered.
func TestAskAndroidAnswered(t *testing.T) {
	p := &phone{is: androidAccess{asks: true}}
	p.prompt = func(context.Context) (bool, error) {
		p.set(func(a *androidAccess) { a.rationale = true })
		return true, nil
	}
	if st, err := askAndroid(t.Context(), p, time.Hour, time.Hour); st != Denied || err != nil || !p.is.refused {
		t.Errorf("refused: %s, %v, %+v", st, err, p.is)
	}
	p = &phone{is: androidAccess{asks: true}}
	p.prompt = func(context.Context) (bool, error) { return true, nil }
	if st, err := askAndroid(t.Context(), p, time.Hour, time.Hour); st != Blocked || err != nil || !p.is.refused {
		t.Errorf("no prompt: %s, %v, %+v", st, err, p.is)
	}
	p = &phone{is: androidAccess{asks: true}}
	boom := errors.New("boom")
	p.prompt = func(context.Context) (bool, error) { return false, boom }
	if st, err := askAndroid(t.Context(), p, time.Hour, time.Hour); st != Unknown || err != boom || p.is.refused {
		t.Errorf("failed: %s, %v, %+v", st, err, p.is)
	}
}
