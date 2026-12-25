package perm

import (
	"context"
	"sync"

	"lanflow/internal/platform/tunnel/android"
)

func addNotifications(m Items) { m[Notifications] = notifications{} }

// notifications tells a prompt that was closed from one that was refused,
// which Android and MyGo's plugin do not (notifications.go).
type notifications struct{}

var androidNotifications = sync.OnceValues(android.NewNotifications)

// nativeNotifications is the androidSystem there is.
type nativeNotifications struct{ android.Notifications }

func (n nativeNotifications) access(ctx context.Context) (androidAccess, error) {
	a, err := n.Access(ctx)
	return androidAccess{asks: a.Asks, granted: a.Granted, enabled: a.Enabled, rationale: a.Rationale, refused: a.Refused}, err
}

func (n nativeNotifications) request(ctx context.Context) (bool, error) { return n.Request(ctx) }

func (n nativeNotifications) setRefused(ctx context.Context, on bool) error {
	return n.SetRefused(ctx, on)
}

func (notifications) Query(ctx context.Context) State {
	n, err := androidNotifications()
	if err != nil {
		return Unknown
	}
	sys := nativeNotifications{n}
	a, err := sys.access(ctx)
	if err != nil {
		return Unknown
	}
	keepRefused(ctx, sys, a, a.remember())
	return a.state()
}

func (notifications) Request(ctx context.Context) (State, error) {
	n, err := androidNotifications()
	if err != nil {
		return Unknown, err
	}
	return askAndroid(ctx, nativeNotifications{n}, notificationsPoll, notificationsGiveUp)
}

func (notifications) OpenSettings(ctx context.Context) error {
	n, err := androidNotifications()
	if err != nil {
		return err
	}
	return n.OpenSettings(ctx)
}
