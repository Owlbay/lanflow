package env

import (
	"sync"
	"time"

	"lanflow/internal/i18n"
)

// lookStore stores the appearances the user chooses, one at a time and the
// last one last: storing waits for what the service is doing, and he may
// choose again meanwhile. From any goroutine.
type lookStore struct {
	mu      sync.Mutex
	chosen  string        // the last choice, until it is stored or refused
	waiting bool          // chosen is not carried out yet (LookChange)
	shown   string        // the last one carried out, until then
	due     string        // to be stored next
	stored  string        // the one stored, as last known
	idle    chan struct{} // closed once nothing is due; nil while nothing is
}

// Appearance is the user's appearance, "system", "light" or "dark": the one
// chosen last, stored or not. What offers another goes by it.
func (e *Env) Appearance() string {
	e.looks.mu.Lock()
	a := e.looks.chosen
	e.looks.mu.Unlock()
	return e.orStored(a)
}

// AppearanceShown is Appearance, but until the window begins to change the one
// before: what is in the picture of the old look goes by it.
func (e *Env) AppearanceShown() string {
	e.looks.mu.Lock()
	a := e.looks.shown
	e.looks.mu.Unlock()
	return e.orStored(a)
}

func (e *Env) orStored(a string) string {
	if a == "" {
		a, _ = e.StoredLook()
	}
	if a == "" {
		a = "system"
	}
	return a
}

// StoredLook returns the appearance stored. read is false where the settings
// cannot be read, as without the service: it is then the last one known, empty
// if none is.
func (e *Env) StoredLook() (appearance string, read bool) {
	return e.looks.know(e.API.Settings().Appearance)
}

// know notes the appearance the settings tell, empty if they were not read.
func (s *lookStore) know(appearance string) (stored string, read bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if appearance != "" {
		s.stored = appearance
	}
	return s.stored, appearance != ""
}

// LookUnsaved reports whether a choice is still to be stored: until then the
// settings tell the appearance before.
func (e *Env) LookUnsaved() bool {
	e.looks.mu.Lock()
	defer e.looks.mu.Unlock()
	return e.looks.chosen != ""
}

func (s *lookStore) choose(appearance string) {
	s.mu.Lock()
	s.chosen, s.waiting = appearance, true
	s.mu.Unlock()
}

// storeLook has the choice, now carried out, stored.
func (e *Env) storeLook(appearance string) {
	s := &e.looks
	s.mu.Lock()
	s.shown, s.due = appearance, appearance
	if s.chosen == appearance {
		s.waiting = false
	}
	e.startLooks()
}

// FlushLook has a choice still waiting for its change stored now: the app
// quits. It returns at once.
func (e *Env) FlushLook() {
	s := &e.looks
	s.mu.Lock()
	if s.waiting {
		s.waiting, s.due = false, s.chosen
	}
	e.startLooks()
}

// WaitLook waits, limit at most, for the choices being stored.
func (e *Env) WaitLook(limit time.Duration) {
	e.looks.mu.Lock()
	idle := e.looks.idle
	e.looks.mu.Unlock()
	if idle == nil {
		return
	}
	select {
	case <-idle:
	case <-time.After(limit):
	}
}

// startLooks stores what is due, unless that is under way. It unlocks looks.
func (e *Env) startLooks() {
	s := &e.looks
	start := s.idle == nil && s.due != ""
	if start {
		s.idle = make(chan struct{})
	}
	s.mu.Unlock()
	switch {
	case !start:
	case e.Go != nil:
		e.Go(e.storeLooks)
	default:
		e.storeLooks()
	}
}

func (e *Env) storeLooks() {
	s := &e.looks
	for {
		s.mu.Lock()
		a := s.due
		s.due = ""
		if a == "" {
			close(s.idle)
			s.idle = nil
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		// Stored whatever the settings say now: what differs from base is.
		base := e.API.Settings()
		e.looks.know(base.Appearance)
		next := base
		next.Appearance = a
		if base.Appearance == a {
			base.Appearance = ""
		}
		if err := e.API.UpdateSettings(base, next); err == nil {
			e.looks.know(a)
		} else {
			e.Failed(i18n.T("外观没有保存"), err)
		}

		s.mu.Lock()
		if s.due == "" {
			s.shown = ""
			if !s.waiting {
				s.chosen = ""
			}
		}
		s.mu.Unlock()
		if e.Look != nil && e.Look.Stored != nil {
			e.Look.Stored()
		}
	}
}
