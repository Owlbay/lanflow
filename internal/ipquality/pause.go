package ipquality

import (
	"slices"
	"sync"
	"time"

	"lanflow/internal/model"
)

const (
	pauseAfter  = 3 // consecutive temporary failures
	firstPause  = 15 * time.Minute
	repeatPause = maxPause // the try after a pause failed too

	recentMax = 20 // requests per source that Recent looks back on
)

// pausable are the sources that are left alone after repeated failures.
// Cloudflare is not: it is the main echo.
var pausable = []string{model.SourceIpify, model.SourceIPQuery, model.SourceIPPure, model.SourceRegistry, model.SourceRIPEstat}

// Attempt is one request to a source, as Pauses counts it.
type Attempt struct {
	Source string
	Status string // Source*
	// Temporary: a SourceFailed was a network error or a 5xx, not another
	// HTTP status. A SourceTimeout always counts as temporary.
	Temporary bool
	RetryAt   time.Time // of a SourceLimited; zero = the source did not say
}

// Pauses remembers which sources keep failing and when each may be asked
// again, and how the last requests to each source went. It is kept in
// memory only and safe for concurrent use.
type Pauses struct {
	now    func() time.Time
	mu     sync.Mutex
	m      map[string]pause
	recent map[string][]bool // whether each succeeded, oldest first
}

type pause struct {
	failures int  // temporary ones since the last success
	tripped  bool // paused for failures since the last success
	until    time.Time
}

// NewPauses returns an empty record that reads the time from now.
func NewPauses(now func() time.Time) *Pauses {
	return &Pauses{now: now, m: map[string]pause{}, recent: map[string][]bool{}}
}

// Recent is how many of the last requests to source, 20 at most, succeeded
// (SourceFact.RecentOK, RecentTotal), as recorded by Settle. Unlike the
// pauses it covers every source and also the runs in which the exit was
// down. Canceled requests are left out: they say nothing about the source.
func (p *Pauses) Recent(source string) (ok, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, good := range p.recent[source] {
		if good {
			ok++
		}
	}
	return ok, len(p.recent[source])
}

// Paused reports whether source must not be asked now, and until when.
func (p *Pauses) Paused(source string) (until time.Time, paused bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	until = p.m[source].until
	left := until.Sub(p.now().Round(0))
	// No pause is longer than maxPause: more is left only when the clock
	// was set back.
	if left <= 0 || left > maxPause {
		return time.Time{}, false
	}
	return until, true
}

// Settle records a finished run: every request made in it, in order,
// Cloudflare's included, and nothing that was answered without a request
// (from a cache): it would pass for a success of the source. When none of them succeeded the exit itself was
// down, and the failures are not held against the sources.
func (p *Pauses) Settle(run []Attempt) {
	reached := slices.ContainsFunc(run, func(a Attempt) bool { return a.Status == model.SourceOK })
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now().Round(0) // wall clock: the monotonic one stops during sleep
	// Failures of the run that starts a pause do not extend it.
	first := map[string]bool{}
	for _, a := range run {
		if a.Status != model.SourceCanceled {
			r := append(p.recent[a.Source], a.Status == model.SourceOK)
			p.recent[a.Source] = r[max(0, len(r)-recentMax):]
		}
		if !slices.Contains(pausable, a.Source) {
			continue
		}
		s := p.m[a.Source]
		if s.until.Sub(now) > maxPause {
			s.until = time.Time{} // the clock was set back, see Paused
		}
		switch {
		case a.Status == model.SourceOK:
			s = pause{}
			delete(first, a.Source)
		case a.Status == model.SourceLimited:
			d := limitedPause
			if !a.RetryAt.IsZero() {
				d = min(a.RetryAt.Sub(now), maxPause)
			}
			s.until = later(s.until, now.Add(d))
		case a.Status == model.SourceTimeout, a.Status == model.SourceFailed && a.Temporary:
			if !reached {
				continue
			}
			s.failures++
			switch {
			case s.tripped && !first[a.Source]:
				s.until = later(s.until, now.Add(repeatPause))
			case !s.tripped && s.failures >= pauseAfter:
				s.tripped, first[a.Source] = true, true
				s.until = later(s.until, now.Add(firstPause))
			}
		}
		p.m[a.Source] = s
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
