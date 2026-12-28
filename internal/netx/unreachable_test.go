package netx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
)

func TestUnreachable(t *testing.T) {
	dial := func(err error) error {
		return &url.Error{Op: "Get", URL: "http://192.168.1.2/", Err: &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", err)}}
	}
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"no route":                    {dial(syscall.EHOSTUNREACH), true},
		"not allowed":                 {dial(syscall.EPERM), true},
		"timed out":                   {dial(syscall.ETIMEDOUT), true},
		"no such name":                {&net.DNSError{Err: "no such host", Name: "nas.local"}, true},
		"marked":                      {fmt.Errorf("x: %w", ErrUnreachable), true},
		"refused":                     {dial(syscall.ECONNREFUSED), false},
		"reset":                       {dial(syscall.ECONNRESET), false},
		"refused, as Windows says it": {dial(syscall.Errno(10061)), false},
		"reset, as Windows says it":   {dial(syscall.Errno(10054)), false},
		"canceled":                    {&net.OpError{Op: "dial", Err: context.Canceled}, false},
		"read":                        {&net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, false},
		"the proxy's":                 {&net.OpError{Op: "proxyconnect", Err: &net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}}, false},
		"blocked":                     {ErrBlockedTarget, false},
		"other":                       {errors.New("HTTP 500"), false},
		"none":                        {nil, false},
	} {
		if got := Unreachable(c.err); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The three are told by number: on Windows the numbers are Winsock's, and the
// text may be in the system's language.
func TestHowAConnectionEnded(t *testing.T) {
	for name, c := range map[string]struct {
		err                    error
		refused, reset, cutOff bool
	}{
		"refused":                     {syscall.ECONNREFUSED, true, false, false},
		"refused, as Windows says it": {syscall.Errno(10061), true, false, false},
		"reset":                       {syscall.ECONNRESET, false, true, true},
		"reset, as Windows says it":   {syscall.Errno(10054), false, true, true},
		"aborted, as Windows says it": {syscall.Errno(10053), false, true, true},
		"broken pipe":                 {syscall.EPIPE, false, false, true},
		"closed":                      {io.EOF, false, false, true},
		"closed halfway":              {io.ErrUnexpectedEOF, false, false, true},
		"no route":                    {syscall.EHOSTUNREACH, false, false, false},
		"none":                        {nil, false, false, false},
	} {
		err := c.err
		if err != nil {
			err = fmt.Errorf("x: %w", err)
		}
		if Refused(err) != c.refused || Reset(err) != c.reset || CutOff(err) != c.cutOff {
			t.Errorf("%s: refused %v, reset %v, cut off %v", name, Refused(err), Reset(err), CutOff(err))
		}
	}
}

func TestProxyFailed(t *testing.T) {
	connect := func(status string) error {
		return &url.Error{Op: "Get", URL: "https://192.168.1.20/", Err: errors.New(status)}
	}
	read := func(err error) error {
		return &url.Error{Op: "Get", URL: "https://192.168.1.20/", Err: &net.OpError{Op: "read", Err: os.NewSyscallError("wsarecv", err)}}
	}
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"CONNECT 502":                {connect("Bad Gateway"), true},
		"CONNECT 504":                {connect("Gateway Timeout"), true},
		"CONNECT 407":                {connect("Proxy Authentication Required"), false},
		"closed":                     {io.EOF, true},
		"reset":                      {syscall.ECONNRESET, true},
		"reset, as Windows says it":  {read(syscall.Errno(10054)), true},
		"closed, as Windows says it": {read(syscall.Errno(10053)), true},
		"marked":                     {Fail(errors.New("HTTP 502"), ErrProxyFailed, nil), true},
		"canceled":                   {context.Canceled, false},
		"other":                      {errors.New("x"), false},
		"none":                       {nil, false},
	} {
		if got := ProxyFailed(c.err); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	at, _ := url.Parse("http://user:pw@nas:5000/dav?token=secret")
	var f *Failure
	if !errors.As(Fail(errors.New("x"), ErrUnreachable, at), &f) || f.At.String() != "http://nas:5000" {
		t.Errorf("At = %v", f.At)
	}
}
