//go:build !windows

package helper

import (
	"context"
	"errors"
	"fmt"
	"net"

	"lanflow/internal/i18n"
	"lanflow/internal/platform/helper/protocol"
)

// platformDial connects to the helper unix socket and verifies that the peer
// process runs as root (UID 0).
func platformDial(ctx context.Context) (net.Conn, error) {
	return dialUnixVerified(ctx, protocol.SocketPath)
}

func dialUnixVerified(ctx context.Context, socketPath string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := verifyPeer(conn); err != nil {
		_ = conn.Close()
		return nil, &net.OpError{Op: "dial", Net: "unix", Err: err}
	}
	return conn, nil
}

func verifyPeer(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New(i18n.T("权限组件连接不是 unix socket"))
	}
	uid, err := unixPeerUID(uc)
	if err != nil {
		return fmt.Errorf(i18n.T("无法校验权限组件进程身份: %w"), err)
	}
	if uid != 0 {
		return fmt.Errorf(i18n.T("权限组件服务进程 UID %d 不是 root"), uid)
	}
	return nil
}
