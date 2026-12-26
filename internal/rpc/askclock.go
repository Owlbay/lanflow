package rpc

import (
	"sync"
	"time"

	"lanflow/internal/app"
)

// askClock is how long a request has (specs/notifications §8): consentTimeout
// from when the user can first see it, not counting while the system asks for a
// permission, and consentCap from when it came at most.
type askClock struct {
	api     app.API
	all     time.Duration
	now     func() time.Time
	changed chan struct{} // the time to wait for is another one

	mu    sync.Mutex
	end   time.Time // of consentCap
	seen  bool
	held  bool
	left  time.Duration // of all, as of since
	since time.Time     // it runs since then; zero while it does not
}

func newAskClock(api app.API, all, limit time.Duration, now func() time.Time) *askClock {
	return &askClock{api: api, all: all, now: now, changed: make(chan struct{}, 1), end: now().Add(limit), left: all}
}

// Seen is told that the user can see the request from now on.
func (k *askClock) Seen() {
	k.mu.Lock()
	was := k.seen
	k.seen = true
	k.mu.Unlock()
	if !was {
		k.poke()
	}
}

// poke has whoever waits ask Time again.
func (k *askClock) poke() {
	select {
	case k.changed <- struct{}{}:
	default:
	}
}

// Time is how the request stands, by how the permissions stand now.
func (k *askClock) Time() app.AgentTime {
	held := systemAsks(k.api)
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	if !k.since.IsZero() {
		k.left -= now.Sub(k.since)
		k.since = now
	}
	k.held = held
	if runs := k.seen && !held; !runs {
		k.since = time.Time{}
	} else if k.since.IsZero() {
		k.since = now
	}
	t := app.AgentTime{Left: max(0, k.left), All: k.all, Cap: max(0, k.end.Sub(now)), Runs: !k.since.IsZero(), Held: held}
	return t.After(0)
}

// next is how long until the request is over, 0 for now, if nothing changes.
func (k *askClock) next() time.Duration {
	t := k.Time()
	if t.Runs {
		return t.Left // Cap at most
	}
	return t.Cap
}

// systemAsks reports whether a prompt of the system for a permission is on the
// screen, or next.
func systemAsks(api app.API) bool {
	for _, p := range api.Permissions() {
		if p.Waiting {
			return true
		}
	}
	return false
}
