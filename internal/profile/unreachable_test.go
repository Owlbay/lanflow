package profile

import (
	"errors"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"

	"lanflow/internal/netx"
)

// What netx.Unreachable tells stays told under the words of a download's
// failure, a timeout's too.
func TestTransportErrorKeepsUnreachable(t *testing.T) {
	u, _ := url.Parse("http://192.168.1.20/sub?token=secret")
	for name, c := range map[string]struct {
		errno syscall.Errno
		want  bool
	}{"no route": {syscall.EHOSTUNREACH, true}, "timeout": {syscall.ETIMEDOUT, true}, "refused": {syscall.ECONNREFUSED, false}} {
		in := &url.Error{Op: "Get", URL: u.String(), Err: &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", c.errno)}}
		err := transportError(in, u)
		if netx.Unreachable(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
		if name == "timeout" && !errors.Is(err, ErrTimeout) {
			t.Errorf("%s: %v is no longer ErrTimeout", name, err)
		}
	}
}
