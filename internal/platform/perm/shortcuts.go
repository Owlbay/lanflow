package perm

import (
	"context"
	"maps"
	"os"
	"runtime"
	"sync"
)

// The global shortcuts need a permission on Wayland alone: the desktop asks
// the user about each one as it is bound, and may bind none. What it
// answered is told by whoever binds them (internal/view), in the same
// process.

// Wayland reports whether this is a Linux desktop on Wayland (a variable for
// tests).
var Wayland = func() bool {
	return runtime.GOOS == "linux" && (os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland")
}

var desktopShortcuts = newShortcuts()

// ShortcutAnswered says whether the desktop bound keys to action.
func ShortcutAnswered(action string, bound bool) { desktopShortcuts.answered(action, bound) }

// ShortcutForgotten says that action has no shortcut any more; it reports
// whether there was an answer about it to forget.
func ShortcutForgotten(action string) (forgot bool) { return desktopShortcuts.forget(action) }

// SetShortcutRetry sets what binds the declined shortcuts again, which has
// the desktop ask once more, one after the other: fn reports whether it asked
// about any, asking whether an answer is still to come, and unasked the actions
// that have a shortcut the desktop is not remembered to have confirmed.
func SetShortcutRetry(fn, asking func() bool, unasked func() []string) {
	desktopShortcuts.mu.Lock()
	defer desktopShortcuts.mu.Unlock()
	desktopShortcuts.retry, desktopShortcuts.asking, desktopShortcuts.unasked = fn, asking, unasked
}

func addShortcuts(m Items) {
	if Wayland() {
		m[Shortcuts] = desktopShortcuts
	}
}

type shortcuts struct {
	mu      sync.Mutex
	bound   map[string]bool // action → the desktop's latest answer
	retry   func() (asked bool)
	asking  func() bool     // an answer is still to come; nil for never
	unasked func() []string // SetShortcutRetry; nil for none
	told    chan struct{}   // closed by the next answer, or when one is not wanted any more
}

func newShortcuts() *shortcuts {
	return &shortcuts{bound: map[string]bool{}, told: make(chan struct{})}
}

func (s *shortcuts) answered(action string, bound bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bound[action] = bound
	s.tell()
}

// tell wakes Request; the caller holds s.mu.
func (s *shortcuts) tell() {
	close(s.told)
	s.told = make(chan struct{})
}

func (s *shortcuts) forget(action string) (forgot bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, forgot = s.bound[action]
	delete(s.bound, action)
	s.tell()
	return forgot
}

func (s *shortcuts) Query(context.Context) State {
	s.mu.Lock()
	bound, unasked := maps.Clone(s.bound), s.unasked
	s.mu.Unlock()
	for _, ok := range bound {
		if !ok {
			return Denied
		}
	}
	if len(bound) == 0 {
		return NotAsked
	}
	if unasked != nil {
		for _, action := range unasked() {
			if !bound[action] { // an answer counts before it is remembered
				return NotAsked
			}
		}
	}
	return Allowed
}

func (s *shortcuts) Request(ctx context.Context) (State, error) {
	s.mu.Lock()
	retry, asking, told := s.retry, s.asking, s.told
	s.mu.Unlock()
	for more := retry != nil && retry(); more; more = asking != nil && asking() {
		select {
		case <-told:
		case <-ctx.Done():
			return s.Query(ctx), nil
		}
		s.mu.Lock()
		told = s.told // before asking: the next answer is not missed
		s.mu.Unlock()
	}
	return s.Query(ctx), nil
}

// OpenSettings does nothing: desktops have no common page for it.
func (s *shortcuts) OpenSettings(context.Context) error { return nil }
