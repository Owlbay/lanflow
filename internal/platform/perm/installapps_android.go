package perm

import (
	"context"

	"lanflow/internal/platform/tunnel/android"
)

// addInstallApps: installing an update of Lanflow needs Android's 安装未知应用.
func addInstallApps(m Items) {
	m[InstallApps] = settingsItem{
		query: func(context.Context) State {
			v, err := android.NewVPN()
			if err != nil {
				return Unknown
			}
			return installState(v.CanInstallAPK())
		},
		open: func(context.Context) error {
			v, err := android.NewVPN()
			if err != nil {
				return err
			}
			return v.OpenInstallSettings()
		},
	}
}
