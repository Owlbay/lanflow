package view

import (
	"errors"
	"slices"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// trayJobs tells how what the user did in the tray's panel or menu, or with a
// shortcut, went (specs/notifications §2.3): in the window while that is in
// front, else beside the icon (tray.Flash), or, when it failed, by the system.
type trayJobs struct {
	tells noticer
	front func() bool
	flash func(text string)
	// beside is whether flash is beside the icon: elsewhere it is a notification,
	// in the place of a failure's.
	beside bool

	mu     sync.Mutex
	count  int           // of the failures so far
	failed []trayFailure // that still stand, each once
	last   func()        // does again what failed last, nil for nothing
	lastAt int           // which failure that was
}

// trayFailure is a failure the user was told of, the at-th.
type trayFailure struct {
	app.Notice
	at int
}

// run runs job, not on the main thread, and tells how it went: failed is the title
// of a failure; okMsg is "" where that is not known as job ends, or says nothing.
func (j *trayJobs) run(failed string, job func() error, okMsg string) {
	began := j.begin()
	err := job()
	front := j.front()
	switch {
	case errors.Is(err, app.ErrAuthCanceled), errors.Is(err, app.ErrDelayTestsCancelled): // the user knows
	case errors.Is(err, app.ErrTUNChanging): // the switches show it
	case app.Told(err) && (front || app.ToldAway(err)): // by a notice
	case err != nil:
		j.tell(trayFailed(env.Failure(failed, err)), func() { j.run(failed, job, okMsg) })
	default:
		j.done(began, front, okMsg)
	}
}

// begin is for something that begins now; done has what it returns.
func (j *trayJobs) begin() (began int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.count
}

// done tells that what began when begin returned began went well.
func (j *trayJobs) done(began int, front bool, okMsg string) {
	if okMsg == "" {
		return
	}
	stands := j.over(began)
	switch {
	case front:
		j.tells.Raise(app.NewNotice(app.EvTrayDone, okMsg, ""))
	case stands && !j.beside: // what failed since is the more to know
	default:
		j.flash(okMsg)
	}
}

// fail tells of, something that cannot be done again as it was.
func (j *trayJobs) fail(of env.Note) {
	n := trayFailed(of)
	n.Actions = [2]app.NoticeAction{}
	j.tell(n, nil)
}

// tell tells the failure n; again does it again, nil for nothing to do.
func (j *trayJobs) tell(n app.Notice, again func()) {
	j.tells.Raise(n) // before anything that works from now on takes it back
	j.mu.Lock()
	defer j.mu.Unlock()
	j.count++
	j.last, j.lastAt = again, j.count
	j.failed = append(slices.DeleteFunc(j.failed, func(f trayFailure) bool { return f.Same(n) }), trayFailure{n, j.count})
}

// over takes back the failures up to the began-th, as something done after them
// went well: the user has seen to them, or wants something else by now. It
// reports whether a later one stands.
func (j *trayJobs) over(began int) (stands bool) {
	j.mu.Lock()
	var over []app.Notice
	j.failed = slices.DeleteFunc(j.failed, func(f trayFailure) bool {
		if f.at <= began {
			over = append(over, f.Notice)
		}
		return f.at <= began
	})
	if j.lastAt <= began {
		j.last = nil
	}
	stands = len(j.failed) > 0
	j.mu.Unlock()
	for _, n := range over {
		j.tells.Withdraw(n)
	}
	return stands
}

// trayFailed is the notice of a failure (env.Failure).
func trayFailed(of env.Note) app.Notice {
	n := app.NewNotice(app.EvTrayFailed, of.Title, of.Detail)
	n.Raw = of.Raw
	return n
}

// retry does again what failed last. How that goes is told as before.
func (j *trayJobs) retry() error {
	j.mu.Lock()
	again := j.last
	j.last = nil
	j.mu.Unlock()
	if again == nil {
		return errors.New(i18n.T("没有可以重试的操作"))
	}
	go again()
	return nil
}
