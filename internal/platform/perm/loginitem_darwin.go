//go:build !ios

package perm

import (
	"context"
	"os/exec"

	"lanflow/internal/autostart"
)

const loginItemSettings = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"

func addLoginItem(m Items) {
	m[LoginItem] = settingsItem{
		query: func(context.Context) State { return loginItemState(autostart.State()) },
		open: func(ctx context.Context) error {
			return exec.CommandContext(ctx, "/usr/bin/open", loginItemSettings).Run()
		},
	}
}
