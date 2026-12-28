package perm

import (
	"context"

	"golang.org/x/sys/windows/registry"

	"lanflow/internal/platform/notify"
)

func addNotifications(m Items) { m[Notifications] = notifications{} }

const (
	toastSwitch = `Software\Microsoft\Windows\CurrentVersion\PushNotifications`
	toastPolicy = `Software\Policies\Microsoft\Windows\CurrentVersion\PushNotifications`
)

// notifications takes no permission on Windows, but there are the switches in
// 系统 › 通知: the one for all of them, and Lanflow's own. That one Windows tells
// only while Lanflow has real notifications (notify.Use): the name that the
// balloons of the tray go by is made up by Windows.
type notifications struct{}

func (notifications) Query(ctx context.Context) State {
	st := toastState(registryNumber(toastPolicy, "NoToastApplicationNotification"), registryNumber(toastSwitch, "ToastEnabled"))
	if set, ok := notify.Setting(ctx); ok && st == NotNeeded {
		return toastSetting(set)
	}
	return st
}

// Request is never due: nothing is CanAsk.
func (n notifications) Request(ctx context.Context) (State, error) { return n.Query(ctx), nil }

func (notifications) OpenSettings(context.Context) error {
	return openSettings("ms-settings:notifications")
}

// registryNumber is the user's value name of key; nil when it is not there.
func registryNumber(key, name string) *uint64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return nil
	}
	return &v
}
