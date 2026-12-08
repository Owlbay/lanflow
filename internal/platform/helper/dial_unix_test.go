//go:build darwin || linux

package helper

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDialUnixVerifiedRejectsNonRootPeer(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root; cannot test non-root peer rejection")
	}
	dir, err := os.MkdirTemp("/tmp", "lfh-peer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "h.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var b [1]byte
				_, _ = conn.Read(b[:])
			}(c)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Sanity check: unixPeerUID reads our own non-zero UID from the server peer.
	rawConn, err := (&net.Dialer{}).DialContext(ctx, "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := unixPeerUID(rawConn.(*net.UnixConn))
	_ = rawConn.Close()
	if err != nil {
		t.Fatalf("unixPeerUID: %v", err)
	}
	if int(uid) != os.Getuid() {
		t.Fatalf("unixPeerUID = %d, want %d", uid, os.Getuid())
	}

	// dialUnixVerified must reject the non-root server and wrap the error in
	// *net.OpError{Op: "dial", Net: "unix"} so isTransport classifies it.
	conn, err := dialUnixVerified(ctx, sock)
	if err == nil {
		_ = conn.Close()
		t.Fatal("non-root unix socket peer was accepted")
	}
	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Op != "dial" || opErr.Net != "unix" {
		t.Fatalf("err = %T (%v), want *net.OpError{Op: dial, Net: unix}", err, err)
	}
	if !isTransport(err) {
		t.Fatalf("isTransport(%v) = false, want true", err)
	}
	if !strings.Contains(err.Error(), "不是 root") {
		t.Fatalf("unexpected error message: %v", err)
	}
}
