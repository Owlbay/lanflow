package split

import (
	"slices"
	"sync"
	"time"

	"lanflow/internal/app"
)

// Notices is the service's app.API with the notice queue shared between
// the service process and the window process. app.API.TakeNotices hands a
// notice to one caller only; the service process must see the ones that
// become system notifications (Notice.System) whether or not a window is
// open, and the window the rest when it next opens. So Notices takes them
// from the service (Pull, on every TopicNotice), passes each new one to
// OnNew and keeps it for the window's TakeNotices.
type Notices struct {
	app.API
	// OnNew is called once per notice taken from the service, one at a time
	// and in their order: a withdrawal after what it withdraws.
	OnNew func(app.Notice)

	taking sync.Mutex // from the service into the queues, which keeps the order
	mu     sync.Mutex
	queue  []kept       // for the window
	news   []app.Notice // for OnNew
	saying bool         // somebody is calling OnNew
	now    func() time.Time
}

type kept struct {
	n  app.Notice
	at time.Time
}

// Limits of the queue kept while no window takes it. It is only for what shows
// by itself: the service keeps all of it as messages (app.MessageStore), where
// the user finds what is dropped here.
const (
	keepNotices = 20
	keepToasts  = 2 * time.Minute // a passing message is not news later
)

// NewNotices wraps api; call Pull from an OnChange listener.
func NewNotices(api app.API) *Notices { return &Notices{API: api, now: time.Now} }

// Pull takes the service's new notices into the queue and to OnNew.
func (n *Notices) Pull() {
	if n.take() {
		n.sayNews()
	}
}

// take takes the service's new notices and reports whether the caller is to
// pass them on (sayNews).
func (n *Notices) take() bool {
	n.taking.Lock()
	defer n.taking.Unlock()
	fresh := n.API.TakeNotices()
	if len(fresh) == 0 {
		return false
	}
	now := n.now()
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range fresh {
		n.queue = keep(n.queue, kept{x, now})
	}
	if n.OnNew == nil {
		return false
	}
	n.news = append(n.news, fresh...)
	first := !n.saying
	n.saying = true
	return first
}

// sayNews passes what was taken to OnNew, which may take long: no lock is
// held, and what others take meanwhile waits here.
func (n *Notices) sayNews() {
	for {
		n.mu.Lock()
		if len(n.news) == 0 {
			n.news, n.saying = nil, false
			n.mu.Unlock()
			return
		}
		x := n.news[0]
		n.news = n.news[1:]
		n.mu.Unlock()
		n.OnNew(x)
	}
}

// keep adds x to the notices kept for the window: in the place of the ones
// like it, as a failure that repeats while no window is open would push out
// the rest. Beyond keepNotices the oldest that asks for nothing goes, then the
// oldest, but never a question.
func keep(q []kept, x kept) []kept {
	q = slices.DeleteFunc(q, func(k kept) bool { return x.n.Replaces(k.n) })
	q = append(q, x)
	for _, may := range []func(app.Notice) bool{
		asksNothing,
		func(m app.Notice) bool { return m.Level != app.NoticeDecide },
	} {
		for i := 0; len(q) > keepNotices && i < len(q)-1; {
			if may(q[i].n) {
				q = slices.Delete(q, i, i+1)
			} else {
				i++
			}
		}
	}
	return q
}

func asksNothing(n app.Notice) bool {
	return n.Resolved || n.Level == app.NoticeProgress || n.Level == app.NoticeRecord || n.Level == app.NoticeNews
}

// TakeNotices implements app.API for the window: what was kept, except
// passing messages that are no longer current. The window does not wait for
// OnNew.
func (n *Notices) TakeNotices() []app.Notice {
	if n.take() {
		go n.sayNews()
	}
	now := n.now()
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []app.Notice
	for _, k := range n.queue {
		if passing(k.n) && now.Sub(k.at) > keepToasts {
			continue
		}
		out = append(out, k.n)
	}
	n.queue = nil
	return out
}

// passing reports whether n is of the moment: something that happened and
// asks for nothing, is under way, or is over.
func passing(n app.Notice) bool {
	switch n.Level {
	case app.NoticeAttention, app.NoticeFailed, app.NoticeDecide:
		return n.Resolved
	case app.NoticeProgress:
		return true
	}
	return n.Resolved || n.Until() == app.UntilNever
}

// Unwrap is the service itself, for its optional interfaces.
func (n *Notices) Unwrap() app.API { return n.API }

// CacheUsage and CleanCaches pass the optional cache API through.
func (n *Notices) CacheUsage() []app.CacheItem {
	if c, ok := n.API.(interface{ CacheUsage() []app.CacheItem }); ok {
		return c.CacheUsage()
	}
	return nil
}

func (n *Notices) CleanCaches() (int64, error) {
	if c, ok := n.API.(interface{ CleanCaches() (int64, error) }); ok {
		return c.CleanCaches()
	}
	return 0, nil
}
