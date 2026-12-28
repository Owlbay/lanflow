package env

// Deleting with a way back (specs/ui-redesign §6): what is deleted leaves
// the page at once, and is truly deleted once its notification goes. Until
// then nothing happened yet: 撤销, or a process that ends, leaves it be.

import (
	"slices"
	"sync"
	"time"

	"lanflow/internal/i18n"
)

// Undo is a deletion the user may still take back.
type Undo struct {
	Key    string       // what is deleted, as "sub:<id>"
	Title  string       // 「已删除「备用机场」」
	Commit func() error // deletes it, off the UI thread
	Revert func()       // what else 撤销 has to do, on the UI thread; may be nil
}

// undos are an Env's deletions that are not over.
type undos struct {
	mu    sync.Mutex
	list  []*undoing    // oldest first
	queue []*undoing    // to be committed, in turn
	idle  chan struct{} // closed once the queue is empty; nil while it is
}

type undoing struct {
	Undo
	committing bool
}

// Undoable shows u's notification and commits it once that is gone: its 8
// seconds over, which each further deletion starts anew for all, or closed by
// the user. Other notifications do not push it out. The page leaves out what
// Undoing names. A Key that is on its way already is not deleted again. Call
// it on the UI thread.
//
// Without a shell (Notify nil) nothing goes until FlushUndo.
func (e *Env) Undoable(u Undo) {
	p := &undoing{Undo: u}
	e.undo.mu.Lock()
	if e.undo.find(u.Key) != nil {
		e.undo.mu.Unlock()
		return
	}
	e.undo.list = append(e.undo.list, p)
	e.undo.mu.Unlock()
	if e.Notify != nil {
		e.Notify(Note{
			Level: Deleted, Title: u.Title, Key: "undo:" + u.Key,
			Action: i18n.T("撤销|删除"), OnAction: func() { e.takeBack(p) },
			OnClose: func() { e.commit(p) },
			Over:    func() bool { return !e.waits(p) },
		})
	}
	e.redraw()
}

// Undoing reports whether what key names is deleted as far as the page is
// concerned: it leaves it out. Safe from any goroutine.
func (e *Env) Undoing(key string) bool {
	e.undo.mu.Lock()
	defer e.undo.mu.Unlock()
	return e.undo.find(key) != nil
}

// CanUndo reports whether UndoLast has something to take back.
func (e *Env) CanUndo() bool { return e.lastWaiting() != nil }

// UndoLast takes the newest deletion back, as ⌘Z does. Call it on the UI
// thread.
func (e *Env) UndoLast() {
	if p := e.lastWaiting(); p != nil {
		e.takeBack(p)
	}
}

// FlushUndo commits all that waits, now. A page calls it before it changes
// what it deleted from in another way, as moving a rule after deleting one:
// the jobs of Run and RunThen that follow start once the commits are done.
// It returns at once; safe from any goroutine.
func (e *Env) FlushUndo() {
	e.undo.mu.Lock()
	all := slices.Clone(e.undo.list)
	e.undo.mu.Unlock()
	e.commit(all...)
}

// WaitUndo waits for the commits under way, limit at most (0: as long as
// they take), and reports whether they are done. Not for the UI thread but
// as the app quits.
func (e *Env) WaitUndo(limit time.Duration) bool {
	e.undo.mu.Lock()
	idle := e.undo.idle
	e.undo.mu.Unlock()
	if idle == nil {
		return true
	}
	if limit <= 0 {
		<-idle
		return true
	}
	select {
	case <-idle:
		return true
	case <-time.After(limit):
		return false
	}
}

func (u *undos) find(key string) *undoing {
	for _, p := range u.list {
		if p.Key == key {
			return p
		}
	}
	return nil
}

func (e *Env) lastWaiting() *undoing {
	e.undo.mu.Lock()
	defer e.undo.mu.Unlock()
	for _, p := range slices.Backward(e.undo.list) {
		if !p.committing {
			return p
		}
	}
	return nil
}

func (e *Env) waits(p *undoing) bool {
	e.undo.mu.Lock()
	defer e.undo.mu.Unlock()
	return !p.committing && slices.Contains(e.undo.list, p)
}

func (e *Env) takeBack(p *undoing) {
	e.undo.mu.Lock()
	i := slices.Index(e.undo.list, p)
	if i < 0 || p.committing {
		e.undo.mu.Unlock()
		return
	}
	e.undo.list = slices.Delete(e.undo.list, i, i+1)
	e.undo.mu.Unlock()
	if p.Revert != nil {
		p.Revert()
	}
	e.redraw()
}

// commit carries out those of ps that still wait, one after another.
func (e *Env) commit(ps ...*undoing) {
	e.undo.mu.Lock()
	for _, p := range ps {
		if !p.committing && slices.Contains(e.undo.list, p) {
			p.committing = true
			e.undo.queue = append(e.undo.queue, p)
		}
	}
	start := e.undo.idle == nil && len(e.undo.queue) > 0
	if start {
		e.undo.idle = make(chan struct{})
	}
	e.undo.mu.Unlock()
	if !start {
		return
	}
	if e.Go != nil {
		e.Go(e.runCommits)
	} else {
		e.runCommits()
	}
}

func (e *Env) runCommits() {
	for {
		e.undo.mu.Lock()
		if len(e.undo.queue) == 0 {
			close(e.undo.idle)
			e.undo.idle = nil
			e.undo.mu.Unlock()
			return
		}
		p := e.undo.queue[0]
		e.undo.queue = slices.Delete(e.undo.queue, 0, 1)
		e.undo.mu.Unlock()

		failed := i18n.T("删除没有完成")
		err := p.Commit()

		// Done or not, the page goes by the service's list again: without
		// it, or, failed, with it where it was.
		e.undo.mu.Lock()
		if i := slices.Index(e.undo.list, p); i >= 0 {
			e.undo.list = slices.Delete(e.undo.list, i, i+1)
		}
		e.undo.mu.Unlock()
		if NeedsKeychain(err) && e.Notify != nil { // the click is long over: nothing is asked by itself
			w := KeyWork{Name: "undo:" + p.Key, Do: p.Commit, Failed: failed}
			e.OnUI(func() { e.noteRefused(w.Name, err, func() { e.WithKey(w) }, true) })
		} else {
			e.Failed(failed, err)
		}
		e.redraw()
	}
}

func (e *Env) redraw() {
	if e.Redraw != nil {
		e.Redraw()
	}
}
