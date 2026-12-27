package perm

import (
	"context"

	"github.com/egoist/mygo/plugins/permissionflow"

	"lanflow/internal/platform/plugin"
)

func addNotifications(m Items) { m[Notifications] = notifications{} }

// notifications go through MyGo's plugin, which has asking apart from sending.
type notifications struct{}

func iosState(st permissionflow.Status) State {
	switch st {
	case permissionflow.NotDetermined:
		return NotAsked
	case permissionflow.Denied:
		return Blocked // iOS prompts once for an app
	case permissionflow.Granted:
		return Allowed
	}
	return Unknown
}

func (notifications) Query(ctx context.Context) State {
	if plugin.Ready(ctx) != nil {
		return Unknown
	}
	out := make(chan State, 1)
	go func() { // it takes no ctx
		st, err := permissionflow.Check(permissionflow.Notifications)
		if err != nil {
			st = permissionflow.Unknown
		}
		out <- iosState(st)
	}()
	select {
	case st := <-out:
		return st
	case <-ctx.Done():
		return Unknown
	}
}

// Request goes on after ctx: iOS does not take its prompt back.
func (notifications) Request(ctx context.Context) (State, error) {
	if err := plugin.Ready(ctx); err != nil {
		return Unknown, err
	}
	st, err := permissionflow.Request(context.WithoutCancel(ctx), permissionflow.Notifications)
	return iosState(st), err
}

func (notifications) OpenSettings(ctx context.Context) error {
	if err := plugin.Ready(ctx); err != nil {
		return err
	}
	return permissionflow.OpenSettings(permissionflow.Notifications)
}
