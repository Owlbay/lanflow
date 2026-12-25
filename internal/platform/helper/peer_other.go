//go:build !windows && !darwin && !linux

package helper

import (
	"errors"
	"net"

	"lanflow/internal/i18n"
)

// Fail closed on platforms where unix peer credentials cannot be verified.
func unixPeerUID(*net.UnixConn) (uint32, error) {
	return 0, errors.New(i18n.T("当前平台不支持校验权限组件 peer UID"))
}
