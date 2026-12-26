package app

import "context"

// What the service does once a permission is given, or an operation is done.
// It hangs on the change in the system, not on who asked: the user may have
// given it from the list in the settings, from a banner, in the system
// settings, or have closed the window since.

// permAfter does it. It runs once for a change, beside the queue of the
// prompts, and one after the other for the same permission or operation. A
// look in the background can set it off, so it never makes the system prompt.
//
// Authorize and Prompt return after it, and Work.Do begins after it: a
// permAfter must not wait for either of them, about the same permission. What
// was left out in the background it sets going again without waiting for it.
//
// Its error stops what waited for it, goes to the log, and stays in
// PermissionStatus.Problem (but for permOp.notOfPerm) until it goes through
// (followAgain, or upon the next change), the feature got there by itself
// (followSettled), or the permission is taken away. Nothing tries again by
// itself. When the service ends meanwhile, or has ended, the rest is up to its
// next start: that id is given at the first look is no change.
type permAfter func(ctx context.Context) error

// permFollow is a permAfter from the change on.
type permFollow struct {
	key  askKey
	prev *permFollow // of the change before, when that is not over
	done chan struct{}
	err  error // once done is closed
}

// followLocked is the permFollow of a change; the caller starts it with
// follow once perms.mu is released.
func (a *permState) followLocked(key askKey) *permFollow {
	f := &permFollow{key: key, prev: a.follows[key], done: make(chan struct{})}
	if a.follows == nil {
		a.follows = map[askKey]*permFollow{}
	}
	a.follows[key] = f
	return f
}

func (s *Service) follow(f *permFollow, after permAfter) {
	if !s.enterBackground() {
		s.followed(f, ErrAuthCanceled) // the service ends
		return
	}
	go func() {
		defer s.wg.Done()
		defer s.elog.CatchPanic("permission")
		if f.prev != nil {
			<-f.prev.done
		}
		s.followed(f, after(s.rootCtx))
	}()
}

func (s *Service) followed(f *permFollow, err error) {
	a := &s.perms
	failed := err != nil && s.rootCtx.Err() == nil // or it only stops with the service
	if failed {
		s.alog.Errorf("after %s %s: %v", f.key.id, f.key.op, err)
	}
	a.mu.Lock()
	if a.follows[f.key] == f {
		delete(a.follows, f.key)
	}
	if a.problems == nil {
		a.problems = map[askKey]error{}
	}
	delete(a.problems, f.key)
	if failed && !s.d.permOps[f.key.op].notOfPerm && (f.key.op != "" || !a.states[f.key.id].missing) { // else taken away meanwhile
		a.problems[f.key] = err
	}
	a.mu.Unlock()
	f.err = err
	f.prev = nil
	close(f.done)
	s.em.emit(TopicPerms)
}

// followAgain does what follows key once more, for the feature to try again
// after a Problem: behind the one that is not over, and without a prompt. It
// returns when that is over, so not with a lock of the service held that the
// permAfter takes, nor from a permAfter of the same key.
func (s *Service) followAgain(key askKey) error {
	after := s.d.permGiven[key.id]
	if key.op != "" {
		after = s.d.permOps[key.op].after
	}
	if after == nil {
		return nil
	}
	a := &s.perms
	a.mu.Lock()
	f := a.followLocked(key)
	a.mu.Unlock()
	s.follow(f, after)
	return s.waitFollow(nil, f)
}

// followSettled is for the feature that got by itself to where what follows
// key was to: the Problem is over.
func (s *Service) followSettled(key askKey) {
	a := &s.perms
	a.mu.Lock()
	_, had := a.problems[key]
	delete(a.problems, key)
	a.mu.Unlock()
	if had {
		s.em.emit(TopicPerms)
	}
}

// waitFollow waits for f, nil for none, and returns its error; ErrAuthCanceled
// when c's window is gone first. f goes on nevertheless.
func (s *Service) waitFollow(c *click, f *permFollow) error {
	if f == nil {
		return nil
	}
	var gone <-chan struct{}
	if c != nil {
		gone = c.window.Done()
	}
	select {
	case <-f.done:
		return f.err
	case <-gone:
	case <-s.rootCtx.Done():
	}
	return ErrAuthCanceled
}
