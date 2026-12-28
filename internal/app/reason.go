package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"syscall"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/netx"
)

// What the user reads of an error (specs/notifications/spec.md §11): the
// common failures of the network as a sentence, the rest as it is, behind
// 查看详情; and whether the user has been told already.

// httpStatusRe finds the status a server answered with in an error's text.
var httpStatusRe = regexp.MustCompile(`(?i)\bHTTP[ /:]*(?:[12](?:\.\d)?[ ]+)?([45]\d\d)\b`)

// Reason says in a sentence why err happened, "" when it is of no kind known
// here: its own text is then all there is (Notice.Raw).
func Reason(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrInvalidConfig) {
		return "" // about the content, whatever its text mentions
	}
	var (
		dns     *net.DNSError
		ne      net.Error
		unknown x509.UnknownAuthorityError
		host    x509.HostnameError
		invalid x509.CertificateInvalidError
		verify  *tls.CertificateVerificationError
		carried interface{ Reason() string }
	)
	switch {
	case errors.As(err, &carried) && carried.Reason() != "":
		return carried.Reason() // the service's, over the wire (internal/rpc)
	case errors.As(err, new(*core.VPNConfigError)):
		return i18n.T("系统没能读取或保存 VPN 配置，请稍后重试。")
	case errors.Is(err, ErrLocalNetwork):
		return i18n.T("如果系统问过「本地网络」，请确认允许了 Lanflow。")
	case errors.As(err, &dns) && dns.IsNotFound:
		return i18n.T("找不到服务器，请检查网络和地址。")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return i18n.T("连接超时。")
	case netx.Refused(err):
		return i18n.T("服务器拒绝了连接。")
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETDOWN):
		return i18n.T("现在没有可用的网络。")
	case netx.Reset(err), errors.Is(err, io.ErrUnexpectedEOF):
		return i18n.T("连接被中断。")
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &verify):
		return i18n.T("服务器的证书无效。")
	}
	// Most errors come wrapped as text (%v), or from the core and the helper.
	// The words for the user leave out what the library said.
	text := strings.ToLower(errorText(err))
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	switch m := httpStatusRe.FindStringSubmatch(err.Error()); {
	case m != nil:
		return i18n.Tf("服务器返回了错误（HTTP %s）。", m[1])
	case has("no such host", "server misbehaving"):
		return i18n.T("找不到服务器，请检查网络和地址。")
	case has("i/o timeout", "deadline exceeded", "timeout exceeded", "handshake timeout", "operation timed out"):
		return i18n.T("连接超时。")
	case has("connection refused", "actively refused"):
		return i18n.T("服务器拒绝了连接。")
	case has("network is unreachable", "no route to host", "network is down"):
		return i18n.T("现在没有可用的网络。")
	case has("connection reset", "unexpected eof", "forcibly closed"):
		return i18n.T("连接被中断。")
	case has("x509:", "tls: failed to verify"):
		return i18n.T("服务器的证书无效。")
	}
	return ""
}

// toldError is an error whose notice was raised: what shows the errors of
// the user's own actions leaves it alone, or one failure shows twice.
type toldError struct {
	err    error
	system bool // that notice is one the system tells while the window is not in front
}

func (e *toldError) Error() string { return e.err.Error() }
func (e *toldError) Unwrap() error { return e.err }

// AsTold marks err as told by a notice.
func AsTold(err error) error {
	if err == nil || Told(err) {
		return err
	}
	return &toldError{err: err}
}

// asToldBy is AsTold where n told it.
func asToldBy(n Notice, err error) error {
	if err == nil || Told(err) {
		return err
	}
	return &toldError{err, n.System}
}

// ToldAway reports whether the notice that told the user of err gets to them
// while the window is not in front, too: the system tells it then (delivery).
// What came from another process does not know, and says no.
func ToldAway(err error) bool {
	var t *toldError
	return errors.As(err, &t) && t.system
}

// Told reports whether a notice told the user of err already.
func Told(err error) bool {
	var t *toldError
	return errors.As(err, &t)
}
