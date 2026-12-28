package app

import (
	"context"
	"errors"
	"slices"

	"lanflow/internal/platform/perm"
)

// The prompts of the system, one at a time (perms.go, permops.go). Two for
// the same are one, and everybody who waits for it gets the answer.

// askKey is what a prompt is for: a permission, or an operation of it.
type askKey struct {
	id Permission
	op PermissionOp
}

// permAsk is a prompt: queued, then on the screen.
type permAsk struct {
	key     askKey
	ctx     context.Context // over when nobody waits for the answer any more
	cancel  context.CancelFunc
	after   uint64 // permState.answers when it was asked for
	running bool   // the operation, for what it was about at that moment
	agreed  bool   // the user has, and it is being done: nobody calls it off
	waiters []*permWaiter
}

// permWaiter is one click that waits for the answer.
type permWaiter struct {
	click *click
	name  string // of its Work
	late  bool   // came when the operation was running
	out   chan permOutcome
}

type permOutcome struct {
	state  perm.State // Allowed also: the operation is done
	err    error
	follow *permFollow // what the answer set off, nil for nothing
}

// permAnswer is what the user did with a prompt.
type permAnswer struct {
	permOutcome        // err: they closed it
	n           uint64 // permState.answers with it
}

// askUser has the user asked for key and waits for the answer, and for what
// follows it.
func (s *Service) askUser(c *click, key askKey, name string) permOutcome {
	a := &s.perms
	w := &permWaiter{click: c, name: name, out: make(chan permOutcome, 1)}
	a.mu.Lock()
	if c.ended() { // while the system was asked how it stands
		a.mu.Unlock()
		return permOutcome{err: ErrAuthCanceled}
	}
	q := a.asks[key]
	if q == nil {
		q = s.queueAskLocked(key)
	}
	if name != "" { // the same thing clicked again is done once
		q.release(func(o *permWaiter) bool { return o.name == name })
	}
	w.late = q.running
	q.waiters = append(q.waiters, w)
	s.nextAskLocked()
	a.mu.Unlock()
	s.em.emit(TopicPerms)
	select {
	case o := <-w.out:
		if err := s.waitFollow(c, o.follow); err != nil {
			o.err = err
		}
		return o
	case <-c.window.Done():
		a.mu.Lock()
		a.dropAsksLocked()
		a.mu.Unlock()
		s.em.emit(TopicPerms)
	case <-s.rootCtx.Done():
	}
	return permOutcome{err: ErrAuthCanceled}
}

func (s *Service) queueAskLocked(key askKey) *permAsk {
	a := &s.perms
	q := &permAsk{key: key, after: a.answers}
	q.ctx, q.cancel = context.WithCancel(s.rootCtx)
	if a.asks == nil {
		a.asks = map[askKey]*permAsk{}
	}
	a.asks[key] = q
	a.queue = append(a.queue, q)
	return q
}

// askingFor reports whether the prompt for id, or for an operation of it, is
// on the screen or next (PermissionStatus.Waiting).
func (s *Service) askingFor(id Permission) bool {
	a := &s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	for key := range a.asks {
		if key.id == id {
			return true
		}
	}
	return false
}

// release sends the waiters that over names away: nothing comes of their
// click. Call with perms.mu held.
func (q *permAsk) release(over func(*permWaiter) bool) {
	q.waiters = slices.DeleteFunc(q.waiters, func(w *permWaiter) bool {
		if !over(w) {
			return false
		}
		w.out <- permOutcome{err: ErrAuthCanceled}
		return true
	})
}

// dropAsksLocked sends the clicks away that have ended, and forgets the
// prompts nobody else waits for: those in the queue do not come, and the one
// on the screen is taken back if the system can, unless the user has agreed.
func (a *permState) dropAsksLocked() {
	for _, q := range a.asks {
		q.release(func(w *permWaiter) bool { return w.click.ended() })
		if len(q.waiters) == 0 && !q.agreed {
			a.forgetLocked(q)
		}
	}
}

func (a *permState) forgetLocked(q *permAsk) {
	q.cancel()
	if a.asks[q.key] == q {
		delete(a.asks, q.key)
	}
	a.queue = slices.DeleteFunc(a.queue, func(o *permAsk) bool { return o == q })
}

func (s *Service) nextAskLocked() {
	a := &s.perms
	if a.open != nil || len(a.queue) == 0 {
		return
	}
	a.open = a.queue[0]
	a.queue = slices.Delete(a.queue, 0, 1)
	// Not one of the goroutines Shutdown waits for: a prompt that cannot be
	// taken back stays for as long as the user leaves it there.
	go s.runAsk(a.open)
}

func (s *Service) runAsk(q *permAsk) {
	defer s.elog.CatchPanic("permission")
	a := &s.perms
	o, answered, again := s.askSystem(q)
	if answered && o.err == nil && q.key.op == "" {
		s.noteAsked(q.key.id)
		a.mu.Lock()
		a.began++ // a look from before the answer does not know it
		seen := permSeen{state: o.state, look: a.began}
		a.mu.Unlock()
		if _, o.follow = s.permissionStands(q.key.id, seen); o.state.Given() {
			s.resumeUnfinished(q.key.id, o.follow)
		}
	}
	a.mu.Lock()
	a.open = nil
	waiters := q.waiters
	q.waiters = nil
	a.forgetLocked(q)
	if again {
		// What was done is not what these clicked for: it is their turn next.
		first := slices.DeleteFunc(slices.Clone(waiters), func(w *permWaiter) bool { return w.late })
		late := slices.DeleteFunc(waiters, func(w *permWaiter) bool { return !w.late })
		if waiters = first; len(late) > 0 {
			next := s.queueAskLocked(q.key)
			for _, w := range late {
				w.late = false
			}
			next.waiters = late
		}
	}
	if o.err != nil || !o.state.Given() {
		for _, w := range waiters {
			w.click.end()
		}
	}
	if answered {
		a.answers++
		if a.answered == nil {
			a.answered = map[askKey]permAnswer{}
		}
		a.answered[q.key] = permAnswer{o, a.answers}
	}
	a.dropAsksLocked()
	s.nextAskLocked()
	a.mu.Unlock()
	for _, w := range waiters {
		w.out <- o
	}
	s.em.emit(TopicPerms)
}

// askSystem prompts for q; answered says that the user, or the system for
// them, did something about a prompt, and again that the operation was done
// and yet there is something to do for it, for clicks that came late.
func (s *Service) askSystem(q *permAsk) (o permOutcome, answered, again bool) {
	a := &s.perms
	id, op := q.key.id, q.key.op
	a.mu.Lock()
	last, ok := a.answered[q.key]
	a.mu.Unlock()
	if ok && last.n > q.after && (op == "" || last.err != nil) {
		// A prompt that had been called off was still there when the user
		// clicked again, and it is this click they have answered since. That
		// an operation was done says nothing of what it is about now.
		return last.permOutcome, false, false
	}
	// Given, say, or done, while it was in the queue.
	if op != "" {
		if !s.opNeeded(op) {
			a.mu.Lock()
			defer a.mu.Unlock()
			return permOutcome{state: perm.Allowed, follow: a.follows[q.key]}, false, false
		}
	} else if st, f := s.queryPermission(id); !st.CanAsk() {
		return permOutcome{state: st, follow: f}, false, false
	}
	a.mu.Lock()
	a.dropAsksLocked()
	off := q.ctx.Err() != nil // called off, its window is gone, or the service ends
	q.running = op != "" && !off
	a.mu.Unlock()
	if off {
		return permOutcome{err: ErrAuthCanceled}, false, false
	}
	st, err := perm.Allowed, error(nil)
	do := s.d.permOps[op]
	ctx := perm.OnAgreed(q.ctx, func() {
		a.mu.Lock()
		q.agreed = true
		a.mu.Unlock()
		s.em.emit(TopicPerms)
	})
	if op != "" {
		err = do.run(ctx)
	} else {
		st, err = s.d.perms.Request(ctx, id)
	}
	if op != "" && err == nil && do.after != nil {
		// Who finds that there is nothing to do any more waits for it. It
		// begins behind the look, which may take the problems of id away.
		a.mu.Lock()
		o.follow = a.followLocked(q.key)
		a.mu.Unlock()
	}
	if op != "" || err != nil {
		s.queryPermission(id) // which it may have changed, even so
	}
	switch {
	case errors.Is(err, perm.ErrCanceled) && !errors.Is(err, context.Canceled), err == nil && (st == perm.Dismissed || st == perm.NotAsked):
		return permOutcome{err: ErrAuthCanceled}, true, false
	case err != nil && q.ctx.Err() != nil: // taken back: the user said nothing
		return permOutcome{err: ErrAuthCanceled}, false, false
	case err != nil:
		return permOutcome{err: err}, false, false
	}
	o.state = st
	if op != "" {
		if o.follow != nil {
			s.follow(o.follow, do.after)
		}
		again = s.opNeeded(op) // for another core by now, say
	}
	return o, true, again
}

// CancelPermission implements API.CancelPermission.
func (s *Service) CancelPermission(id Permission) error {
	a := &s.perms
	a.mu.Lock()
	agreed := map[*click]bool{} // their prompts are over
	for key, q := range a.asks {
		if key.id != id {
			continue
		}
		for _, w := range q.waiters {
			if agreed[w.click] = q.agreed; !q.agreed {
				w.click.end()
			}
		}
	}
	for l := range a.looks {
		if l.id == id && !agreed[l.click] {
			l.canceled = true
			l.click.end()
		}
	}
	a.dropAsksLocked()
	a.mu.Unlock()
	s.em.emit(TopicPerms)
	return nil
}
