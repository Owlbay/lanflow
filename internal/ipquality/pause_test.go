package ipquality

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)} }

var (
	echo   = Attempt{Source: model.SourceCloudflare, Status: model.SourceOK}
	bad    = Attempt{Source: model.SourceIPQuery, Status: model.SourceFailed, Temporary: true}
	slow   = Attempt{Source: model.SourceIPQuery, Status: model.SourceTimeout}
	gone   = Attempt{Source: model.SourceIPQuery, Status: model.SourceFailed} // e.g. HTTP 404
	good   = Attempt{Source: model.SourceIPQuery, Status: model.SourceOK}
	noEcho = Attempt{Source: model.SourceCloudflare, Status: model.SourceTimeout}
)

// wantPause checks how much longer source is paused, 0 = not paused.
func wantPause(t *testing.T, p *Pauses, c *clock, source string, want time.Duration) {
	t.Helper()
	until, paused := p.Paused(source)
	if paused != (want > 0) || paused && until.Sub(c.t) != want {
		t.Errorf("%s: paused %v until %v, want %v from %v", source, paused, until, want, c.t)
	}
}

func TestPauseAfterFailures(t *testing.T) {
	c := newClock()
	p := NewPauses(c.now)
	p.Settle([]Attempt{echo, bad})
	p.Settle([]Attempt{echo, slow})
	wantPause(t, p, c, model.SourceIPQuery, 0)
	// The third failure pauses; the retry in the same run does not make it
	// the longer pause.
	p.Settle([]Attempt{echo, bad, bad})
	wantPause(t, p, c, model.SourceIPQuery, 15*time.Minute)
	wantPause(t, p, c, model.SourceIPPure, 0)

	c.t = c.t.Add(15 * time.Minute)
	wantPause(t, p, c, model.SourceIPQuery, 0)
	p.Settle([]Attempt{echo, bad})
	wantPause(t, p, c, model.SourceIPQuery, time.Hour)

	c.t = c.t.Add(time.Hour)
	wantPause(t, p, c, model.SourceIPQuery, 0)
	p.Settle([]Attempt{echo, bad, good}) // the retry succeeded: start over
	wantPause(t, p, c, model.SourceIPQuery, 0)
	p.Settle([]Attempt{echo, bad, bad})
	wantPause(t, p, c, model.SourceIPQuery, 0)
	p.Settle([]Attempt{echo, bad})
	wantPause(t, p, c, model.SourceIPQuery, 15*time.Minute)
}

func TestPauseIgnores(t *testing.T) {
	c := newClock()
	p := NewPauses(c.now)
	// The exit was down: nobody's fault.
	for range 5 {
		p.Settle([]Attempt{noEcho, bad, slow})
	}
	wantPause(t, p, c, model.SourceIPQuery, 0)
	// Not temporary.
	for range 5 {
		p.Settle([]Attempt{echo, gone})
		p.Settle([]Attempt{echo, {Source: model.SourceIPQuery, Status: model.SourceRefused}})
		p.Settle([]Attempt{echo, {Source: model.SourceIPQuery, Status: model.SourceInvalid}})
		p.Settle([]Attempt{echo, {Source: model.SourceIPQuery, Status: model.SourceCanceled}})
	}
	wantPause(t, p, c, model.SourceIPQuery, 0)
	// Cloudflare is the main echo and is never paused.
	for range 5 {
		p.Settle([]Attempt{noEcho, good})
	}
	p.Settle([]Attempt{{Source: model.SourceCloudflare, Status: model.SourceLimited}, good})
	wantPause(t, p, c, model.SourceCloudflare, 0)
}

func TestPauseLimited(t *testing.T) {
	c := newClock()
	limited := func(retryAfter string) Attempt {
		h := http.Header{}
		if retryAfter != "" {
			h.Set("Retry-After", retryAfter)
		}
		r := Response{Code: 429, Header: h, At: c.t}
		return r.Attempt(model.SourceIPPure, r.Status())
	}
	for v, want := range map[string]time.Duration{"": 15 * time.Minute, "120": 2 * time.Minute, "86400": time.Hour, "0": 0} {
		p := NewPauses(c.now)
		p.Settle([]Attempt{limited(v)}) // counts although nothing succeeded: the source did answer
		wantPause(t, p, c, model.SourceIPPure, want)
	}

	p := NewPauses(c.now)
	p.Settle([]Attempt{{Source: model.SourceRIPEstat, Status: model.SourceLimited}})
	wantPause(t, p, c, model.SourceRIPEstat, 15*time.Minute)
	p.Settle([]Attempt{{Source: model.SourceRIPEstat, Status: model.SourceOK}})
	wantPause(t, p, c, model.SourceRIPEstat, 0)
}

func TestPauseClockSetBack(t *testing.T) {
	c := newClock()
	p := NewPauses(c.now)
	p.Settle([]Attempt{echo, bad, bad, bad})
	c.t = c.t.Add(-24 * time.Hour)
	wantPause(t, p, c, model.SourceIPQuery, 0)
	p.Settle([]Attempt{echo, bad})
	wantPause(t, p, c, model.SourceIPQuery, time.Hour)
}

func TestPauseConcurrent(t *testing.T) {
	p := NewPauses(time.Now)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				p.Settle([]Attempt{echo, bad})
				p.Paused(model.SourceIPQuery)
				p.Recent(model.SourceIPQuery)
			}
		})
	}
	wg.Wait()
	if _, paused := p.Paused(model.SourceIPQuery); !paused {
		t.Error("not paused after 800 failures")
	}
	if ok, total := p.Recent(model.SourceCloudflare); ok != 20 || total != 20 {
		t.Errorf("recent = %d / %d", ok, total)
	}
}

func TestRecent(t *testing.T) {
	c := newClock()
	p := NewPauses(c.now)
	want := func(source string, ok, total int) {
		t.Helper()
		if o, n := p.Recent(source); o != ok || n != total {
			t.Errorf("%s: %d / %d, want %d / %d", source, o, n, ok, total)
		}
	}
	want(model.SourceIPQuery, 0, 0)
	// Every request counts, whatever it failed with, the retry included.
	p.Settle([]Attempt{echo, bad, good, gone, {Source: model.SourceIPQuery, Status: model.SourceLimited}, {Source: model.SourceIPPure, Status: model.SourceInvalid}})
	want(model.SourceIPQuery, 1, 4)
	want(model.SourceIPPure, 0, 1)
	want(model.SourceCloudflare, 1, 1)
	// Also when the exit was down; a canceled one says nothing.
	p.Settle([]Attempt{noEcho, slow, {Source: model.SourceIPQuery, Status: model.SourceCanceled}})
	want(model.SourceIPQuery, 1, 5)
	want(model.SourceCloudflare, 1, 2)
	// Only the last 20 are kept.
	for range 18 {
		p.Settle([]Attempt{echo, good})
	}
	want(model.SourceIPQuery, 18, 20)
	p.Settle([]Attempt{echo, good, good})
	want(model.SourceIPQuery, 20, 20)
}
