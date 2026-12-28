package app

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/netx"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// The local network (specs/permission-on-use §2.1). macOS and iOS ask about it
// by themselves and do not tell what the answer was, so nothing is said until
// something of Lanflow's own on it cannot be reached.

// ErrLocalNetwork is what every LocalNetworkError is (errors.Is).
var ErrLocalNetwork = i18n.Error("连不上局域网里的地址")

// LocalNetworkError: Host, on the local network, did not answer, and the
// system may be keeping Lanflow from it.
type LocalNetworkError struct {
	Host string
	// cause is what failed, without the link or credentials: for the log and a
	// notice's details, which the sentence shown says nothing of.
	cause string
}

func (e *LocalNetworkError) Error() string {
	return i18n.Tf("连不上 %s。如果系统问过「本地网络」，请确认允许了 Lanflow。", e.Host)
}

// Original is what failed, for the log and the details.
func (e *LocalNetworkError) Original() string { return e.cause }

func (e *LocalNetworkError) Is(target error) bool { return target == ErrLocalNetwork }

// LocalNetworkHost finds the host of a LocalNetworkError in err, here and in
// the window's process.
func LocalNetworkHost(err error) (string, bool) {
	var e *LocalNetworkError
	if !errors.As(err, &e) {
		return "", false
	}
	return e.Host, true
}

// onLocalNetwork reports whether host is an address or a name of the local
// network. This machine is not, nor an overlay network (100.64.0.0/10).
func onLocalNetwork(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		return a.IsPrivate() || a.IsLinkLocalUnicast()
	}
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	for _, suf := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(host, suf) {
			return true
		}
	}
	return !strings.Contains(host, ".")
}

// directDialTimeout bounds the look at whether this machine reaches a server the
// core did not.
const directDialTimeout = 3 * time.Second

// localNetwork is err, of reaching rawURL, as a LocalNetworkError when it may
// be the system's doing; any other error comes back as it is. From then on
// 设置 › 授权 lists the local network.
//
// viaCore says the request went through the core, whose failure to reach a
// server is an answer of its own (netx.ProxyFailed). Whether Lanflow is kept
// from the server then shows only by dialing it: nothing is sent.
func (s *Service) localNetwork(err error, rawURL string, viaCore bool) error {
	failed := netx.Unreachable
	if viaCore {
		failed = netx.ProxyFailed
	}
	if s.d.perms[perm.LocalNetwork] == nil || !failed(err) {
		return err
	}
	at := failedAt(err, rawURL)
	if at == nil || !onLocalNetwork(at.Hostname()) {
		return err
	}
	cause := causeText(err)
	if viaCore {
		if s.coreRunsAsRoot() {
			return err // the system keeps nothing of root's from the network
		}
		perr := s.dialOnce(at)
		if !netx.Unreachable(perr) {
			return err
		}
		cause += "; " + causeText(perr)
	}
	s.alog.Infof("local network: cannot reach %s: %s", at.Hostname(), cause)
	s.noteAsked(perm.LocalNetwork)
	s.em.emit(TopicPerms)
	return &LocalNetworkError{Host: at.Hostname(), cause: cause}
}

// coreRunsAsRoot reports whether the core is the permission component's.
func (s *Service) coreRunsAsRoot() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.tunRunner && !onPhone()
}

// aggregateFailure is the failure of a whole build, for a source on the local
// network where err says it is: err's text alone does not tell the kind.
type aggregateFailure struct {
	error
	source error
}

func (e *aggregateFailure) Unwrap() []error { return []error{e.error, e.source} }

// withLocalSource is err, of building from inputs, with the LocalNetworkError
// it came from.
func withLocalSource(err error, inputs []profile.AggregateInput) error {
	for _, in := range inputs {
		if errors.Is(in.Err, ErrLocalNetwork) && strings.Contains(err.Error(), in.Err.Error()) {
			return &aggregateFailure{err, in.Err}
		}
	}
	return err
}

// noStop is a sentence to go on with: without its last stop.
func noStop(s string) string {
	const ideographic = 0x3002
	return strings.TrimRightFunc(s, func(r rune) bool { return r == '.' || r == ideographic })
}

// failedAt is where the request that failed with err was for, rawURL unless
// err tells of another (a redirect).
func failedAt(err error, rawURL string) *url.URL {
	var f *netx.Failure
	if errors.As(err, &f) && f.At != nil {
		return f.At
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		rawURL = ue.URL
	}
	u, perr := url.Parse(strings.TrimSpace(rawURL))
	if perr != nil {
		return nil
	}
	return u
}

// causeText is err without the link net/http puts before it.
func causeText(err error) string {
	if raw := originalText(err); raw != "" {
		return raw
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// originalText is what failed under the words err has for the user, "" where
// these say it.
func originalText(err error) string {
	var e interface{ Original() string }
	if errors.As(err, &e) {
		return e.Original()
	}
	return ""
}

// dialOnce connects to the server of at, and closes: nil when it answered.
func (s *Service) dialOnce(at *url.URL) error {
	port := at.Port()
	if port == "" {
		port = "80"
		if at.Scheme == "https" {
			port = "443"
		}
	}
	ctx, cancel := s.svcCtx(directDialTimeout)
	defer cancel()
	c, err := s.d.dial(ctx, "tcp", net.JoinHostPort(at.Hostname(), port))
	if err == nil {
		_ = c.Close()
	}
	return err
}

// errorText is err as a notice's details keep it: what the user read, then,
// where that does not say it, what failed.
func errorText(err error) string {
	if raw := originalText(err); raw != "" {
		return err.Error() + "\n" + raw
	}
	return err.Error()
}
