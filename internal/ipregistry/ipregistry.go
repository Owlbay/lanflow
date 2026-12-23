// Package ipregistry asks who an address is registered to (RDAP, by way of
// the IANA bootstrap table), which network announces it and whether that
// origin is authorised (RIPEstat).
//
// It never picks a network path: every request goes through the
// *http.Client the caller passes in, which it does not modify (a Timeout set
// on it applies on top of the ones here). It returns status codes and data
// only, no display text, and it writes no log.
// Contacts in RDAP answers are neither decoded nor kept.
package ipregistry

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

const (
	rdapTTL      = 7 * 24 * time.Hour
	routingTTL   = 6 * time.Hour
	maxAddresses = 64 // addresses kept in memory

	rdapTimeout = 6 * time.Second  // per request, bootstrap included
	statTimeout = 10 * time.Second // RPKI validation was measured at 1.7–7.2 s

	rdapLimit = 512 << 10 // bytes, bootstrap included
	statLimit = 64 << 10

	maxRedirects = 2
	maxOrigins   = 3  // origin ASNs validated per address
	maxListed    = 16 // origin ASNs kept per address; real prefixes have a few
)

// Outcome.Detail values.
const (
	// DetailNonPublic: the address is not a public one, nothing was sent.
	DetailNonPublic = "non_public"
	// DetailNoRegistry: the bootstrap table has no registry for the address.
	DetailNoRegistry = "no_registry"
	// DetailUnlistedRegistry: the answer is with a registry other than the
	// five regional ones, which is not asked.
	DetailUnlistedRegistry = "unlisted_registry"
	// DetailRedirect: too many redirects, or one that is not allowed.
	DetailRedirect = "redirect"
	// DetailBootstrap: the IANA bootstrap table could not be obtained, so
	// no registry was asked.
	DetailBootstrap = "bootstrap"
)

// Outcome says how a query went, beyond what model.Registry can hold.
type Outcome struct {
	Status string // model.Source*, the same as in model.Registry
	Detail string // Detail*, "" when there is nothing to add
	// RPKIStatus (Routing only), the same as in model.Registry, is SourceOK
	// when every origin asked about was validated, SourceSkipped when there
	// was none to ask about, SourceInvalid when the list of origins was
	// missing or malformed, otherwise why the first failed one did.
	RPKIStatus string
	// At is when the registry or routing data was obtained, which is
	// earlier than now when it came from memory; zero on failure.
	At       time.Time
	Requests int // requests sent, bootstrap and redirects included; 0 = answered from memory or not asked
	Millis   int // time spent on them
	// Attempts are the queries really sent, in order, as
	// ipquality.Pauses.Settle takes them. Nothing answered from memory is
	// in here. A query and the redirects it followed are one attempt; the
	// download of the bootstrap table is one only when it failed, since its
	// success says nothing about the registry.
	Attempts []ipquality.Attempt
}

// query is how one query went, redirects included.
type query struct {
	status, detail   string
	temporary        bool      // a timeout, a 5xx or a network error
	retryAt          time.Time // of an HTTP 429
	requests, millis int
}

// spent adds the cost of q to out.
func (out *Outcome) spent(q query) {
	out.Requests += q.requests
	out.Millis += q.millis
}

// attempt records the result of q, unless it ended before anything was sent.
func (out *Outcome) attempt(source string, q query) {
	if q.requests > 0 {
		out.Attempts = append(out.Attempts, ipquality.Attempt{Source: source, Status: q.status, Temporary: q.temporary, RetryAt: q.retryAt})
	}
}

// Options configures New.
type Options struct {
	// Dir holds the cached bootstrap tables; "" keeps them in memory only.
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Public decides which addresses may be asked about; nil means public
	// unicast addresses only. Tests set it to use documentation blocks.
	Public func(netip.Addr) bool
}

// Client runs the queries and remembers successful answers in memory. It
// is safe for concurrent use; requests to the same source run one at a
// time.
type Client struct {
	dir                      string
	now                      func() time.Time
	public                   func(netip.Addr) bool
	rdapTimeout, statTimeout time.Duration

	rdapSlot, statSlot chan struct{}
	tables             [2]*table // IPv4 and IPv6; guarded by rdapSlot

	mu    sync.Mutex
	seq   uint64
	cache map[netip.Addr]*entry
}

// entry is what is remembered about one address. Stored values are never
// modified, only replaced.
type entry struct {
	used      uint64
	rdap      registration
	rdapAt    time.Time
	route     route
	routeAt   time.Time
	origins   map[string]string // ASN → RPKI status, for route.prefix
	originsAt map[string]time.Time
}

// New returns a Client.
func New(o Options) *Client {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	c := &Client{
		dir: o.Dir, public: o.Public,
		// Wall clock only: the monotonic one stops while the computer
		// sleeps, and what is remembered would never expire.
		now:         func() time.Time { return now().Round(0) },
		rdapTimeout: rdapTimeout, statTimeout: statTimeout,
		rdapSlot: make(chan struct{}, 1), statSlot: make(chan struct{}, 1),
		cache: map[netip.Addr]*entry{},
	}
	if c.public == nil {
		c.public = ipquality.IsPublic
	}
	return c
}

// acquire takes a source's slot; false means ctx ended first and out says
// so.
func acquire(ctx context.Context, slot chan struct{}, out *Outcome) bool {
	select {
	case slot <- struct{}{}:
		return true
	case <-ctx.Done():
		out.Status = ctxStatus(ctx)
		return false
	}
}

func ctxStatus(ctx context.Context) string {
	if ctx.Err() == context.DeadlineExceeded {
		return model.SourceTimeout
	}
	return model.SourceCanceled
}

// fresh reports whether something obtained at t is still usable. A time in
// the future means the clock was changed: not usable.
func (c *Client) fresh(t time.Time, ttl time.Duration) bool {
	age := c.now().Sub(t)
	return !t.IsZero() && age >= 0 && age < ttl
}

// remembered returns a copy of the entry of addr (the zero entry when there
// is none) and marks it used.
func (c *Client) remembered(addr netip.Addr) entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.cache[addr]
	if e == nil {
		return entry{}
	}
	c.seq++
	e.used = c.seq
	return *e
}

// remember updates the entry of addr, dropping the least recently used
// address when there are too many.
func (c *Client) remember(addr netip.Addr, set func(*entry)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.cache[addr]
	if e == nil {
		if len(c.cache) >= maxAddresses {
			var oldest netip.Addr
			first := true
			for a, x := range c.cache {
				if first || x.used < c.cache[oldest].used {
					oldest, first = a, false
				}
			}
			delete(c.cache, oldest)
		}
		e = &entry{}
		c.cache[addr] = e
	}
	c.seq++
	e.used = c.seq
	set(e)
}
