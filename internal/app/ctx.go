package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"lanflow/internal/core"
)

// ctrlCtx returns the context of one bounded call to the controller, the
// core binary or the network: derived from parent (the caller's own loop or
// request context) or, when parent is nil, from rootCtx, so Shutdown
// cancels whatever is still waiting, and limited to d.
//
// Calls that must outlive Shutdown's cancel (stopping the core, restoring
// the system proxy) keep using context.Background().
func (s *Service) ctrlCtx(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		return s.svcCtx(d)
	}
	return context.WithTimeout(parent, d)
}

// svcCtx is ctrlCtx without a caller's context: derived from rootCtx.
func (s *Service) svcCtx(d time.Duration) (context.Context, context.CancelFunc) {
	parent := s.rootCtx
	if parent == nil { // a bare Service in a test
		parent = context.Background()
	}
	return context.WithTimeout(parent, d)
}

// errStartCancelled is what a step of a start returns when CancelStart ended
// it; startLockedCtx cleans up and turns it into nil.
var errStartCancelled = errors.New("the start was cancelled")

// coreLeftError is errStartCancelled for a start whose core could not be
// stopped: it may run on.
type coreLeftError struct{ err error }

func (e *coreLeftError) Error() string { return e.err.Error() }
func (e *coreLeftError) Unwrap() error { return errStartCancelled }

// helperAnswerWait is how long a cancelled start waits for the helper to
// answer: it copies files for at most 8 s before it spawns the core.
const helperAnswerWait = 10 * time.Second

// privilegedRunner is the helper's runner for a start that can be cancelled.
// The helper does not notice that a request was given up: it goes on
// preparing and spawns the core, as root, with nobody left to stop it. A stop
// sent at once may overtake the start. So Start does not leave before the
// helper has answered, and stops what came up.
type privilegedRunner struct {
	core.Runner
	wait time.Duration
	left error // why the core may run on after the last Start or Stop
}

func (r *privilegedRunner) Start(ctx context.Context, spec core.Spec) error {
	r.left = nil
	if err := ctx.Err(); err != nil {
		return err
	}
	// A deadline of its own, past every wait below: without one the runner
	// sets its own, which could end the call first.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startTimeout+2*r.wait)
	defer cancel()
	answer := make(chan error, 1)
	go func() { answer <- r.Runner.Start(sctx, spec) }()
	select {
	case err := <-answer:
		return err
	case <-ctx.Done():
	}
	patience := time.NewTimer(r.wait)
	defer patience.Stop()
	var err error
	silent := false
	select {
	case err = <-answer:
	case <-patience.C:
		cancel()
		err = <-answer
		silent = err != nil
	}
	if err != nil && !silent {
		return err // the helper refused: nothing was started
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), r.wait)
	defer stopCancel()
	_ = r.Stop(stopCtx) // a start still being prepared is dropped by it
	if silent {
		r.left = fmt.Errorf("%w: %w", core.ErrStateUnknown, err)
		return err
	}
	return ctx.Err()
}

func (r *privilegedRunner) Stop(ctx context.Context) error {
	r.left = r.Runner.Stop(ctx)
	return r.left
}

// startScope returns the context of a start of the core that is requested
// now: CancelStart and Shutdown cancel it. It has its own lock (mu) because
// the start holds opMu all the while. A caller that waits for opMu first
// takes it before, so that a start still waiting is given up as well; one
// requested after CancelStart gets a new context.
func (s *Service) startScope() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.startCtx == nil {
		s.startCtx, s.startCancel = context.WithCancel(s.rootCtx)
	}
	return s.startCtx
}

// CancelStart gives up the starts of the core in progress. launchLockedCtx
// looks at the context under the lock that also marks the core running, so
// a start either is given up or has succeeded before the cancel.
func (s *Service) CancelStart() error {
	s.wish.Store(wishOff)
	s.mu.Lock()
	if s.startCancel != nil {
		s.startCancel()
		s.startCtx, s.startCancel = nil, nil
	}
	s.mu.Unlock()
	return nil
}

// startCancelled reports whether CancelStart ended the start of ctx.
// Shutdown ends it too, but is no cancel: the start fails then.
func (s *Service) startCancelled(ctx context.Context) bool {
	return ctx.Err() != nil && s.rootCtx.Err() == nil
}

// scanUntil runs scan, a detection that may take seconds and changes
// nothing, and returns what it found; false when ctx ended first (scan ends
// on its own, its result is dropped).
func scanUntil[T any](s *Service, ctx context.Context, scan func() T) (found T, ok bool) {
	ch := make(chan T, 1)
	s.goBackground(func() { ch <- scan() })
	select {
	case found = <-ch:
		return found, true
	case <-ctx.Done():
		return found, false
	}
}
