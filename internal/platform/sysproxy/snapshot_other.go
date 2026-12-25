//go:build (!darwin || ios) && !windows && (!linux || android)

package sysproxy

import (
	"errors"

	"lanflow/internal/i18n"
)

func snapshot() (Saved, error) {
	return nil, errors.New(i18n.T("当前系统暂不支持设置系统代理"))
}

func restore(Saved) error { return errors.New(i18n.T("当前系统暂不支持设置系统代理")) }

func releaseDialUp(Saved, string, int, string) error { return nil }
