package netx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"syscall"
)

// ErrUnreachable marks an error whose wording no longer says what Unreachable
// could tell of the one it is made of.
var ErrUnreachable = errors.New("unreachable")

// What Windows calls these: its own syscall.ECONN… are other numbers, which no
// connection there fails with. Elsewhere there are no such numbers.
const (
	wsaConnAborted = syscall.Errno(10053)
	wsaConnReset   = syscall.Errno(10054)
	wsaConnRefused = syscall.Errno(10061)
)

// isAny reports whether err is one of errs.
func isAny(err error, errs ...error) bool {
	return slices.ContainsFunc(errs, func(e error) bool { return errors.Is(err, e) })
}

// Refused reports whether err is of a server that refused the connection.
func Refused(err error) bool { return isAny(err, syscall.ECONNREFUSED, wsaConnRefused) }

// Reset reports whether err is of a connection that was broken off.
func Reset(err error) bool { return isAny(err, syscall.ECONNRESET, wsaConnReset, wsaConnAborted) }

// CutOff reports whether err is of a connection that ended before the answer
// was all there: broken off, or closed.
func CutOff(err error) bool {
	return Reset(err) || isAny(err, io.EOF, io.ErrUnexpectedEOF, syscall.EPIPE)
}

// Unreachable reports whether err is of a connection that nothing answered:
// the name could not be looked up, or the address not be dialed. A refusal or
// a reset is an answer.
func Unreachable(err error) bool {
	switch {
	case errors.Is(err, ErrUnreachable):
		return true
	case err == nil, isAny(err, context.Canceled,
		syscall.ECONNREFUSED, syscall.ECONNRESET, wsaConnRefused, wsaConnReset):
		return false
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial" // not "proxyconnect": that is the proxy's
}

// ErrProxyFailed marks an error whose wording no longer says what ProxyFailed
// could tell of the one it is made of.
var ErrProxyFailed = errors.New("proxy failed")

// ProxyFailed reports whether err, of a request sent through a proxy, may be
// the proxy's word that it did not reach the server: CONNECT answered with a
// bad gateway or a timeout of one, or the connection closed without a reply.
// An HTTP status of 502 or 504 says the same, which the caller sees itself.
func ProxyFailed(err error) bool {
	switch {
	case errors.Is(err, ErrProxyFailed):
		return true
	case err == nil, errors.Is(err, context.Canceled):
		return false
	case CutOff(err):
		return true
	}
	var ue *url.Error // net/http has the status line of a CONNECT as text
	if !errors.As(err, &ue) {
		return false
	}
	text := ue.Err.Error()
	return text == http.StatusText(http.StatusBadGateway) || text == http.StatusText(http.StatusGatewayTimeout)
}

// Failure is an error worded for the user that keeps what the wording loses:
// Mark (ErrUnreachable, ErrProxyFailed) and At, the address the request that
// failed was for, which after a redirect is not the one asked for. At has no
// more than the scheme and the host: the rest of a link may be a secret.
type Failure struct {
	Err, Mark error
	At        *url.URL
}

// Fail makes a Failure of err, keeping the scheme and host of at.
func Fail(err, mark error, at *url.URL) error {
	f := &Failure{Err: err, Mark: mark}
	if at != nil {
		f.At = &url.URL{Scheme: at.Scheme, Host: at.Host}
	}
	return f
}

func (f *Failure) Error() string   { return f.Err.Error() }
func (f *Failure) Unwrap() []error { return []error{f.Err, f.Mark} }
