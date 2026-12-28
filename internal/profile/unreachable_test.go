package profile

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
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

// winsock is an error of a connection on a Windows of another language: its
// number, and the system's text of it.
type winsock struct {
	errno syscall.Errno
	text  string
}

func (e winsock) Error() string { return "wsarecv: " + e.text }
func (e winsock) Unwrap() error { return e.errno }

// A connection that failed is told with the reason and what to do; what the
// library said is kept beside it, without the link.
func TestTransportErrorWords(t *testing.T) {
	const (
		cut     = "下载失败：sub.example.com 中断了连接，请检查网络后重试"
		lost    = "下载失败：无法连接到 sub.example.com，请检查网络或链接"
		refused = "下载失败：sub.example.com 拒绝连接，请稍后重试"
		noName  = "下载失败：无法解析域名 sub.example.com，请检查订阅链接或网络"
	)
	u, _ := url.Parse("https://sub.example.com/sub?token=secret")
	for _, c := range []struct {
		err  error
		want string
	}{
		{io.EOF, cut},
		{io.ErrUnexpectedEOF, cut},
		{&net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, cut},
		{errors.New("wsarecv: An existing connection was forcibly closed by the remote host."), cut},
		{winsock{10054, "远程主机强迫关闭了一个现有的连接。"}, cut},
		{winsock{10053, "你的主机中的软件中止了一个已建立的连接。"}, cut},
		{winsock{10061, "由于目标计算机积极拒绝，无法连接。"}, refused},
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, refused},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "sub.example.com", IsNotFound: true}}, noName},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", Name: "sub.example.com", IsTemporary: true}}, noName},
		{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}, lost},
		{fmt.Errorf("odd answer to %s", u), lost},
	} {
		err := transportError(&url.Error{Op: "Get", URL: u.String(), Err: c.err}, u)
		if err.Error() != c.want {
			t.Errorf("%v: %q, want %q", c.err, err, c.want)
		}
		var o interface{ Original() string }
		if !errors.As(err, &o) || o.Original() == "" || strings.Contains(o.Original(), "secret") {
			t.Errorf("%v: the original text is %v", c.err, o)
		}
		if !errors.Is(err, c.err) {
			t.Errorf("%v: not in the chain of %v", c.err, err)
		}
	}
}
