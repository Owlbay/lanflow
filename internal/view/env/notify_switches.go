package env

import (
	"slices"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// NotifySpeed stands for 通知栏实时速度 among the categories: it is about the
// VPN's own notification on Android, which is no notice's.
const NotifySpeed app.NoticeCategory = "speed"

// NotifyCategories are the kinds of notifications of the system that 常规 has a
// switch for on this device (specs/notifications §9).
func (e *Env) NotifyCategories() []app.NoticeCategory {
	switch {
	case !e.Mobile:
		return []app.NoticeCategory{app.CategoryConn, app.CategorySubs, app.CategoryAsks}
	case Material():
		return []app.NoticeCategory{app.CategoryConn, app.CategorySubs}
	}
	return []app.NoticeCategory{app.CategoryConn}
}

// notifyAsk are the kinds of notifications the user has clicked on, wherever,
// while the system does not let Lanflow notify: once it does those are on, and
// no other. It is read off the UI thread too.
type notifyAsk struct {
	mu   sync.Mutex
	cats []app.NoticeCategory
}

func (a *notifyAsk) all() []app.NoticeCategory {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.cats)
}

func (a *notifyAsk) set(on bool, cats ...app.NoticeCategory) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cats = slices.DeleteFunc(a.cats, func(c app.NoticeCategory) bool { return slices.Contains(cats, c) })
	if on {
		a.cats = append(a.cats, cats...)
	}
}

// NotifyAsked are those clicked on that wait for the permission, or for 重试
// once that was refused (RetryNotify). UI thread.
func (e *Env) NotifyAsked() []app.NoticeCategory {
	switch st := e.API.NotificationPermission(); {
	case st.Given():
		e.notifyAsked = nil
	case st == perm.Denied, st == perm.Blocked, st == perm.Restricted:
	case e.notifyOver: // called off: nothing was answered
		e.notifyAsked = nil
	}
	return e.notifyAsked.all()
}

// AskNotify is a click that turns on cats while the system does not let Lanflow
// notify. The other switches show off without it, and stay that once it is
// given, but for NotifySpeed, which is as it was. UI thread, as the next two.
func (e *Env) AskNotify(cats ...app.NoticeCategory) {
	e.NotifyAsked()
	if e.notifyAsked == nil {
		e.notifyAsked = &notifyAsk{}
	}
	e.notifyAsked.set(true, cats...)
	e.RetryNotify()
}

// UnaskNotify takes back the click on cat while the system's answer is waited
// for, which cancel calls off: there is one for all of them.
func (e *Env) UnaskNotify(cat app.NoticeCategory, cancel func()) {
	a := e.notifyAsked
	if a == nil {
		return
	}
	a.set(false, cat)
	if len(a.all()) == 0 {
		e.notifyAsked = nil
		cancel()
	}
}

// RetryNotify asks for the permission again, for NotifyAsked.
func (e *Env) RetryNotify() {
	a := e.notifyAsked
	e.WithPermission(PermissionWork{Name: "notifications", Do: func() error {
		if st := e.API.NotificationPermission(); !st.Given() {
			return &app.AuthError{Permission: perm.Notifications, State: st}
		}
		on := a.all()
		if len(on) == 0 {
			return nil
		}
		was := e.API.Settings()
		s := was
		for _, c := range e.NotifyCategories() {
			app.SetNotify(&s, c, slices.Contains(on, c))
		}
		if slices.Contains(on, NotifySpeed) {
			s.Android.NotifySpeed = true
		}
		return e.API.UpdateSettings(was, s)
	}, Done: func(err error) {
		_, refused := app.AuthNeeded(err)
		if !refused && e.notifyAsked == a {
			e.notifyAsked = nil
		}
		if !refused {
			e.Failed(i18n.T("通知设置没有生效"), err)
		}
	}, Busy: func(on bool) { e.notifyOver = !on }}) // all there is to tell that it was called off
}
