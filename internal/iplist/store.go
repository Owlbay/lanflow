// Package iplist keeps the published network lists an exit address is
// compared with (clouds, CDN, Tor, iCloud Private Relay, Spamhaus DROP):
// it downloads them, checks them before they replace the version in use,
// and answers which blocks contain an address.
//
// A file that fails a check never replaces a good one: the old version
// stays usable until it expires, and the version before it is kept in case
// the current file cannot be read. An expired list is not consulted at
// all, so that "not listed" is never concluded from it.
//
// The package reports states as model.Source* codes and has no texts of
// its own. When to download, through which clients, and which lists the
// user turned on is up to the caller.
package iplist

import (
	"context"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lanflow/internal/fsx"
	"lanflow/internal/model"
)

// Options configures a Store.
type Options struct {
	Dir string           // where the files are kept, flat; created when needed
	Now func() time.Time // nil = time.Now
	// URL maps a list's address to the one to ask, for tests with a local
	// server. nil = unchanged.
	URL func(string) string
	// Stall is how long a file may bring next to nothing before it is given
	// up. 0 = 20 seconds.
	Stall time.Duration
}

// Store holds the lists. All methods may be called at the same time.
type Store struct {
	dir   string
	now   func() time.Time
	url   func(string) string
	stall time.Duration
	lists []*list

	mu sync.Mutex // guards the state of the lists; taken after part.mu, never before
}

// part is one source and the stored version of it.
type part struct {
	source

	mu       sync.Mutex
	h        *header // nil = no usable version (or not looked at yet)
	size     int64   // of the stored file
	fromPrev bool    // h is from the previous version's file
	ix       *index  // nil = not in memory
	lastUse  time.Time
}

// run is an update in progress; status is set before done is closed.
type run struct {
	cancel context.CancelFunc
	done   chan struct{}
	status string
}

// New returns the store of the lists in o.Dir. Files are read on demand.
func New(o Options) *Store {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	s := &Store{dir: o.Dir, url: o.URL, stall: o.Stall, lists: newLists()}
	if s.stall == 0 {
		s.stall = stallTimeout
	}
	// Without the monotonic reading: that clock may stand still while the
	// computer sleeps, and a list would look younger than it is.
	s.now = func() time.Time { return now().Round(0) }
	if s.url == nil {
		s.url = func(u string) string { return u }
	}
	return s
}

func (s *Store) path(p *part) string     { return filepath.Join(s.dir, p.name+".bin") }
func (s *Store) prevPath(p *part) string { return filepath.Join(s.dir, p.name+".prev.bin") }

// load makes p.h available, and p.ix with data set, from the current file
// or else the previous one. p.mu is held.
func (s *Store) load(p *part, data bool) bool {
	if p.h != nil && (p.ix != nil || !data) {
		return true
	}
	p.h, p.ix, p.size, p.fromPrev = nil, nil, 0, false
	for _, path := range []string{s.path(p), s.prevPath(p)} {
		h, ix, size, err := readFile(path)
		if err != nil {
			continue
		}
		p.h, p.size, p.fromPrev = h, size, path != s.path(p)
		if data {
			p.ix = ix
		}
		return true
	}
	return false
}

// older reports whether at is more than d ago. A time in the future (the
// clock was wrong then or is now) says nothing about the age, so it counts
// as old.
func older(now, at time.Time, d time.Duration) bool {
	age := now.Sub(at)
	return age >= d || age < -time.Hour
}

// Lookup compares addr with the lists named in ids. hits has every block
// that contains it, for each list from the narrowest to the widest, with
// all tags the block is listed with. checked are the lists it was really
// compared with: those with an unexpired version that covers its address
// family. A list in neither says nothing about the address.
func (s *Store) Lookup(addr netip.Addr, ids []string) (hits []model.ListHit, checked []string) {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return nil, nil
	}
	for _, l := range s.lists {
		if !slices.Contains(ids, l.id) {
			continue
		}
		covered := false
		for _, p := range l.parts {
			ix := s.use(l, p, func(h *header) bool {
				return addr.Is4() && h.V4 > 0 || addr.Is6() && h.V6 > 0
			})
			if ix != nil {
				covered = true
				hits = ix.find(l.id, addr, hits)
			}
		}
		if covered {
			checked = append(checked, l.id)
		}
	}
	return hits, checked
}

// LookupASN looks asn ("AS64500" or "64500") up in Spamhaus ASN-DROP. hit
// is nil when it is not listed; checked is false when there is no
// unexpired list or asn is not a number, and then hit says nothing.
func (s *Store) LookupASN(asn string) (hit *model.ListHit, checked bool) {
	asn = strings.TrimSpace(asn)
	if len(asn) > 2 && strings.EqualFold(asn[:2], "AS") {
		asn = asn[2:]
	}
	n, err := strconv.ParseUint(asn, 10, 32)
	if err != nil || n == 0 {
		return nil, false
	}
	for _, l := range s.lists {
		for _, p := range l.parts {
			ix := s.use(l, p, func(h *header) bool { return h.ASN > 0 })
			if ix == nil {
				continue
			}
			checked = true
			if ix.hasASN(uint32(n)) {
				return &model.ListHit{List: l.id}, true
			}
		}
	}
	return nil, checked
}

// use returns the index of p for a lookup, nil when it is missing, expired
// or not covered. The index stays valid after ReleaseIdle or an update.
func (s *Store) use(l *list, p *part, covers func(*header) bool) *index {
	now := s.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	// The header is enough to leave a list out without reading the data.
	usable := func() bool { return !older(now, p.h.Checked, l.expire) && covers(p.h) }
	if !s.load(p, false) || !usable() {
		return nil
	}
	// Reading the data can fall back to the previous version.
	if !s.load(p, true) || !usable() {
		return nil
	}
	p.lastUse = now
	return p.ix
}

// ReleaseIdle frees the memory of the lists not used for maxIdle, or of
// all with maxIdle <= 0. The next lookup reads them again.
func (s *Store) ReleaseIdle(maxIdle time.Duration) {
	now := s.now()
	for _, l := range s.lists {
		for _, p := range l.parts {
			p.mu.Lock()
			if maxIdle <= 0 || now.Sub(p.lastUse) >= maxIdle {
				p.ix = nil
			}
			p.mu.Unlock()
		}
	}
}

// Status is the state of every list. Enabled is left to the caller. For a
// list of several files the times are those of the oldest one, and it is
// expired as soon as one of them is; it is partial while one is missing,
// which is seen from the files, not from how the last update went.
func (s *Store) Status() []model.ProbeList {
	now := s.now()
	out := make([]model.ProbeList, 0, len(s.lists))
	for _, l := range s.lists {
		st := model.ProbeList{ID: l.id, Group: l.group}
		have := 0
		for _, p := range l.parts {
			p.mu.Lock()
			if s.load(p, false) {
				h := p.h
				have++
				st.Entries += h.Entries
				st.IPv4 += h.V4
				st.IPv6 += h.V6
				st.Size += p.size
				st.Expired = st.Expired || older(now, h.Checked, l.expire)
				st.UpdatedAt = oldest(st.UpdatedAt, h.Checked)
				st.PublishedAt = oldest(st.PublishedAt, h.Published)
				if st.Copyright == "" {
					st.Copyright = h.Copyright
				}
			}
			p.mu.Unlock()
		}
		st.Partial = have > 0 && have < len(l.parts)
		s.mu.Lock()
		st.Updating, st.Error = l.running != nil, l.err
		s.mu.Unlock()
		out = append(out, st)
	}
	return out
}

func oldest(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// Due returns those of ids that should be downloaded: never obtained (or
// only in part), or not confirmed for the list's refresh interval. A list
// whose last update failed is left out for a while (retrySteps).
func (s *Store) Due(ids []string) []string {
	now := s.now()
	return s.wanting(ids, func(l *list, p *part) bool {
		return !s.load(p, false) || older(now, p.h.Checked, l.refresh)
	})
}

// Missing is Due for the lists that were never obtained, or only in part.
func (s *Store) Missing(ids []string) []string {
	return s.wanting(ids, func(_ *list, p *part) bool { return !s.load(p, false) })
}

// wanting returns those of ids with a file that cond, called with its lock
// held, picks, but for the lists that failed a short while ago.
func (s *Store) wanting(ids []string, cond func(l *list, p *part) bool) []string {
	now := s.now()
	var out []string
	for _, l := range s.lists {
		if !slices.Contains(ids, l.id) {
			continue
		}
		s.mu.Lock()
		wait := l.failures > 0 && !older(now, l.failedAt, l.retryIn)
		s.mu.Unlock()
		if !wait && slices.ContainsFunc(l.parts, func(p *part) bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return cond(l, p)
		}) {
			out = append(out, l.id)
		}
	}
	return out
}

// Covering returns those of ids that apply to addr: all but the lists whose
// files are known to have no blocks of its family. Expired lists are among
// them, and so are those not obtained yet: what they cover is not known.
func (s *Store) Covering(addr netip.Addr, ids []string) []string {
	addr = addr.Unmap()
	var out []string
	for _, l := range s.lists {
		if !slices.Contains(ids, l.id) {
			continue
		}
		if slices.ContainsFunc(l.parts, func(p *part) bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return !s.load(p, false) || addr.Is4() && p.h.V4 > 0 || addr.Is6() && p.h.V6 > 0
		}) {
			out = append(out, l.id)
		}
	}
	return out
}

// Remove stops the updates of the lists named in ids, those still to come
// in an Update call among them, and removes everything stored of them. The
// other lists are not affected.
func (s *Store) Remove(ids []string) error {
	var lists []*list
	for _, l := range s.lists {
		if slices.Contains(ids, l.id) {
			lists = append(lists, l)
		}
	}
	// All their parts stay locked until the files are gone. An update begun
	// after the removal then only starts writing when it is over.
	for _, l := range lists {
		for _, p := range l.parts {
			p.mu.Lock()
			defer p.mu.Unlock()
		}
	}
	s.mu.Lock()
	for _, l := range lists {
		l.gen++
		if l.running != nil {
			l.running.cancel()
		}
		l.err, l.failures = "", 0
	}
	s.mu.Unlock()
	var firstErr error
	for _, l := range lists {
		for _, p := range l.parts {
			p.h, p.ix, p.size, p.fromPrev = nil, nil, 0, false
			for _, path := range []string{s.path(p), s.prevPath(p)} {
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) && firstErr == nil {
					firstErr = err
				}
				// Left over from a crash. One still being written
				// may refuse to go; its update removes it.
				tmps, _ := filepath.Glob(filepath.Join(s.dir, "."+filepath.Base(path)+".tmp-*"))
				for _, tmp := range tmps {
					_ = os.Remove(tmp)
				}
			}
		}
	}
	return firstErr
}

// install writes a new version of p, a file of l, and puts it into use,
// unless l was removed since gen. With rotate set the version in use becomes the
// previous one.
func (s *Store) install(l *list, p *part, gen int, h *header, rotate bool, body func(io.Writer) error) error {
	path := s.path(p)
	f, err := fsx.CreateTemp(path, 0o600)
	if err != nil {
		return err
	}
	drop := func(err error) error {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := writeFile(f, h, body); err != nil {
		return drop(err)
	}
	st, err := f.Stat()
	if err != nil {
		return drop(err)
	}
	if err := f.Sync(); err != nil { // here rather than in Commit, which runs under the lock
		return drop(err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	s.mu.Lock()
	removed := l.gen != gen
	s.mu.Unlock()
	if removed {
		return drop(context.Canceled)
	}
	// Only a current file that could be read is worth keeping: a damaged
	// one must not replace the previous version that stands in for it.
	if rotate && p.h != nil && !p.fromPrev {
		if err := fsx.Rename(path, s.prevPath(p)); err != nil {
			return drop(err)
		}
		p.fromPrev = true
	}
	if err := fsx.Commit(f, path); err != nil {
		return err
	}
	p.h, p.size, p.fromPrev = h, st.Size(), false
	if rotate {
		p.ix = nil // read when needed
	}
	return nil
}
