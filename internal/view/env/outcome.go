package env

// How an action of the user's ended (specs/notifications, appendix). Nothing is
// said where the page shows it already.

import (
	"errors"
	"runtime"
	"strings"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
)

// Failure is the card of what did not happen: title says which thing, err's
// reason stands under it, and its own text is behind 查看详情. The reason is that
// of a kind known here (app.Reason), else what Lanflow itself wrote of the error;
// what only the system or the core said is no reason to the user.
func Failure(title string, err error) Note {
	n := Note{Level: Attention, Title: title, Detail: app.Reason(err), Raw: err.Error()}
	if n.Detail == "" {
		n.Detail = i18n.Ours(n.Raw)
	}
	if first, _, more := strings.Cut(n.Raw, "\n"); n.Detail == "" && more {
		n.Detail = i18n.Ours(first)
	}
	if n.Raw == n.Detail {
		n.Raw = ""
	}
	return n
}

// Explained is an error whose text is its reason, written for the user: the
// card of it shows that under its title.
func Explained(text string) error { return explained(text) }

type explained string

func (e explained) Error() string  { return string(e) }
func (e explained) Reason() string { return string(e) }

// Failed shows the Failure of err, unless a notice told of it or the user knows:
// they called it off. What a permission of the system is missing for, and
// something on the local network that did not answer, come as ToastError says
// them, and so does what has no title.
func (e *Env) Failed(title string, err error) {
	if err == nil || app.Told(err) || errors.Is(err, app.ErrAuthCanceled) || errors.Is(err, app.ErrDelayTestsCancelled) {
		return
	}
	if _, ok := app.LocalNetworkHost(err); ok || title == "" || errors.Is(err, app.ErrAuthNeeded) {
		e.ToastError(err)
		return
	}
	e.Note(Failure(title, err))
}

// Try is Run for a job whose failure has a title: it runs job off the UI thread,
// has what it fails with Failed under failed, and tells done, when that is not
// nil, of a success on the UI thread. As Run it has the user asked about the
// keychain first where that is what job takes (AskAgain).
func (e *Env) Try(failed string, job func() error, done func()) {
	ended := e.Ended(failed, done)
	e.Then(job, func(err error) {
		if AsksFirst(err) && (e.InFront == nil || e.InFront()) { // not from the tray, over no window
			e.askAgain(err, KeyWork{Do: job, Done: ended})
			return
		}
		ended(err)
	})
}

// Ended is how Try tells the end of its job, for KeyWork.Done: a job that may
// need the keychain is WithKey's.
func (e *Env) Ended(failed string, done func()) func(err error) {
	return func(err error) {
		switch {
		case err != nil:
			e.Failed(failed, err)
		case done != nil:
			done()
		}
	}
}

// Unseen reports whether the user is on none of pages, on which what an action
// did shows by itself.
func (e *Env) Unseen(pages ...Page) bool {
	if e.Shows == nil {
		return false
	}
	for _, p := range pages {
		if e.Shows(p) {
			return false
		}
	}
	return true
}

// SayElsewhere is a done for Try: msg in a capsule once the user is on none of
// pages by the time the job is through.
func (e *Env) SayElsewhere(msg string, pages ...Page) func() {
	return func() {
		if e.Unseen(pages...) {
			e.Toast(msg, false)
		}
	}
}

// RevealLabel names the button that shows a file in the system's file manager.
func (e *Env) RevealLabel() string {
	switch {
	case e.Mac:
		return i18n.T("在访达中显示")
	case runtime.GOOS == "windows":
		return i18n.T("在资源管理器中显示")
	}
	return i18n.T("在文件管理器中显示")
}

// Exported says that a file is written, as title, "" for 「已导出」. With path,
// that of a file of SaveToShow's or SaveDialog's, a button shows it (ShowSaved):
// in the file manager, or, on a phone, in the share sheet, which comes up by
// itself too: nothing else gets the file out of the app.
func (e *Env) Exported(title, path string) {
	if title == "" {
		title = i18n.T("已导出")
	}
	n := Note{Level: Done, Title: title}
	if path != "" {
		n.Action = e.RevealLabel()
		if PhoneUI && e.Mobile {
			n.Action = i18n.T("分享")
			e.ShowSaved(path)
		}
		n.OnAction = func() { e.ShowSaved(path) }
	}
	e.Note(n)
}
