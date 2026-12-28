//go:build darwin && !ios

package perm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func addNotifications(m Items) { m[Notifications] = notifications{} }

const userNotificationsPath = "/System/Library/Frameworks/UserNotifications.framework/UserNotifications"

// Values of UNAuthorizationStatus.
const (
	unNotDetermined = 0
	unDenied        = 1
	unAuthorized    = 2
	unProvisional   = 3
)

// unOptions are the badge, sound and alert that MyGo asks for as well: only
// the first request counts.
const unOptions = 1<<0 | 1<<1 | 1<<2

// unNotAllowed is UNErrorCodeNotificationsNotAllowed.
const unNotAllowed = 1

// notificationsState is a UNAuthorizationStatus.
func notificationsState(status int) State {
	switch status {
	case unNotDetermined:
		return NotAsked
	case unDenied:
		return Blocked // macOS prompts once for an app
	case unAuthorized, unProvisional:
		return Allowed
	}
	return Unknown
}

// notifications is the permission of the process that sends them, the service
// (spec §5.2). Asking is apart from sending, which MyGo would do both of with
// the first notification.
type notifications struct{}

// inBundle reports whether exe is an app's program. The notification center
// ends any other process that asks for it.
func inBundle(exe string) bool { return strings.Contains(exe, ".app/Contents/MacOS/") }

// notificationCenter calls fn with the app's; false when it has none.
func notificationCenter(fn func(center objc.ID)) bool {
	if exe, err := os.Executable(); err != nil || !inBundle(exe) || loadUserNotifications() != nil {
		return false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))
	center := class("UNUserNotificationCenter").Send(sel("currentNotificationCenter"))
	if center == 0 {
		return false
	}
	fn(center)
	return true
}

var loadUserNotifications = sync.OnceValue(func() error {
	_, err := purego.Dlopen(userNotificationsPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

func (notifications) Query(ctx context.Context) State {
	out := make(chan State, 1)
	if !notificationCenter(func(center objc.ID) {
		done := objc.NewBlock(func(_ objc.Block, settings objc.ID) {
			out <- notificationsState(objc.Send[int](settings, sel("authorizationStatus")))
		})
		defer done.Release()
		center.Send(sel("getNotificationSettingsWithCompletionHandler:"), done)
	}) {
		return Unsupported
	}
	select {
	case st := <-out:
		return st
	case <-ctx.Done():
		return Unknown
	}
}

// errNotAllowed is what macOS says instead of prompting when it lets the app
// show none.
var errNotAllowed = errors.New("notifications are not allowed for this application")

func (n notifications) Request(ctx context.Context) (State, error) {
	answered := make(chan error, 1)
	if !notificationCenter(func(center objc.ID) {
		done := objc.NewBlock(func(_ objc.Block, _ bool, err objc.ID) { answered <- notificationsError(err) })
		defer done.Release()
		center.Send(sel("requestAuthorizationWithOptions:completionHandler:"), unOptions, done)
	}) {
		return Unsupported, nil
	}
	return awaitNotifications(ctx, answered, n.Query, notificationsPoll, notificationsGiveUp)
}

// awaitNotifications waits for the answer to the prompt: from answered, or as
// query sees it. Not until ctx ends: the prompt cannot be taken back.
func awaitNotifications(ctx context.Context, answered <-chan error, query func(context.Context) State, poll, giveUp time.Duration) (State, error) {
	look := func() State {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return query(c)
	}
	tick, over := time.NewTicker(poll), time.NewTimer(giveUp)
	defer tick.Stop()
	defer over.Stop()
	for {
		select {
		case err := <-answered:
			switch st := look(); {
			case !st.CanAsk():
				return st, nil
			case errors.Is(err, errNotAllowed):
				return Blocked, nil // there was no prompt, and none will come
			default:
				return st, err
			}
		case <-tick.C:
			if st := look(); !st.CanAsk() {
				return st, nil
			}
		case <-over.C:
			return NotAsked, ctx.Err()
		}
	}
}

// notificationsError is an NSError, which lives as long as the call that has it.
func notificationsError(err objc.ID) error {
	if err == 0 {
		return nil
	}
	text := func(name string) string { return objc.Send[string](err.Send(sel(name)), sel("UTF8String")) }
	if text("domain") == "UNErrorDomain" && objc.Send[int](err, sel("code")) == unNotAllowed {
		return errNotAllowed
	}
	return errors.New(text("localizedDescription"))
}

func (notifications) OpenSettings(ctx context.Context) error {
	return exec.CommandContext(ctx, "/usr/bin/open", notificationsSettings(macOSMajor())).Run()
}

// notificationsSettings is the page of Lanflow's notifications in the system
// settings of macOS major; before 13 it is the list of the apps.
func notificationsSettings(major int) string {
	if major < 13 {
		return "x-apple.systempreferences:com.apple.preference.notifications"
	}
	return "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=com.lanflow.app"
}
