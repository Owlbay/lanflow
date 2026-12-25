//go:build (!darwin || ios) && !windows && (!linux || android)

package helper

import (
	"context"

	"lanflow/internal/i18n"
)

var errUnsupported = i18n.Error("当前平台不支持权限组件")

func install(context.Context, InstallOptions) error { return errUnsupported }
func uninstall(context.Context) error               { return errUnsupported }

func runInstalledHelper(context.Context, []string) error { return errUnsupported }
func userID() (string, error)                            { return "", errUnsupported }
