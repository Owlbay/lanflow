package app

import (
	"slices"
	"sync"
	"time"
)

// Work is what the user clicked for and a permission is needed for: it runs
// at once when the permission is there, and is remembered while the user is
// in the system settings to give it (specs/permission-on-use/spec.md §1.4).
type Work struct {
	// Name is the feature, with what it is about when there are several
	// ("update s1"): a later click for the same takes the place of this one.
	Name string
	// Do is the work itself. It has not begun before the permission is there,
	// so refusing or cancelling leaves everything as it was, and its own time
	// limits do not count the wait. What more it needs a permission for, it
	// asks for as the Source it is given: that of the click, or, when it runs
	// later, a click of its own, for the first one ended with the refusal.
	// nil: nothing is remembered.
	Do func(Source) error
	// Done is told how Do ended when it ran after all, later: nobody waits
	// for it then. nil: the log is.
	Done func(error)
	// PageOpen reports whether the window or page the click was in is still
	// there; nil when it cannot go away. Not asked for a click in the tray:
	// the system's prompt closes the panel by taking its focus.
	PageOpen func() bool
	// Conflict reports whether something changed since the click that the
	// work would undo or no longer fits; nil when nothing can.
	Conflict func() bool

	at  time.Time // of the click
	src Source
}

// workKept is how long after the click the work is still what the user wants.
const workKept = 10 * time.Minute

// wanted reports whether w is still to be done.
func (w Work) wanted(now time.Time) bool {
	return now.Sub(w.at) <= workKept &&
		!w.src.gone() &&
		(w.src.kind == fromTray || w.PageOpen == nil || w.PageOpen()) &&
		(w.Conflict == nil || !w.Conflict())
}

// from is w of the click src at now.
func (w Work) from(src Source, now time.Time) Work {
	w.at, w.src = now, src
	return w
}

func (w Work) do() error {
	if w.Do == nil {
		return nil
	}
	return w.Do(w.src)
}

// Resume does w after all (Unfinished.Take), as a new click, and tells Done.
func (w Work) Resume() error {
	w.src = w.src.again()
	err := w.do()
	if w.Done != nil {
		w.Done(err)
	}
	return err
}

// Unfinished are works that wait for a permission, in memory only. The
// service has its own (Service.Authorize). A window in another process keeps
// one for its pages: what its closures refer to lives and ends with it.
type Unfinished struct {
	mu    sync.Mutex
	works map[Permission][]Work
}

// Keep remembers w, of the click src at now, until id is given. It takes the
// place of one with the same name.
func (u *Unfinished) Keep(src Source, id Permission, w Work, now time.Time) {
	u.keep(id, w.from(src, now))
}

func (u *Unfinished) keep(id Permission, w Work) {
	if w.Do == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.works == nil {
		u.works = map[Permission][]Work{}
	}
	u.works[id] = append(without(u.works[id], w.Name), w)
}

// Drop forgets the work called name.
func (u *Unfinished) Drop(id Permission, name string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if ws := without(u.works[id], name); len(ws) > 0 {
		u.works[id] = ws
	} else {
		delete(u.works, id)
	}
}

// Take hands out, once, the works that waited for id and are still wanted, and
// forgets all of them: Resume does them. As that may make the system
// prompt, it is not for a look in the background: the service takes them on
// RecheckPermissions and after the user's answer to a prompt, a window when it
// is in front.
func (u *Unfinished) Take(id Permission, now time.Time) []Work {
	u.mu.Lock()
	ws := u.works[id]
	delete(u.works, id)
	u.mu.Unlock()
	return slices.DeleteFunc(ws, func(w Work) bool { return !w.wanted(now) })
}

func without(ws []Work, name string) []Work {
	return slices.DeleteFunc(slices.Clone(ws), func(w Work) bool { return w.Name == name })
}
