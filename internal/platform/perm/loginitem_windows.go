package perm

import (
	"context"

	"lanflow/internal/autostart"
)

func addLoginItem(m Items) {
	m[LoginItem] = settingsItem{
		query: func(context.Context) State { return loginItemState(autostart.State()) },
		open:  func(context.Context) error { return openSettings("ms-settings:startupapps") },
	}
}
