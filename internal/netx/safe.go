package netx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrBlockedTarget is returned when an HTTP request or redirect targets a
// forbidden scheme, address, hostname, or port.
var ErrBlockedTarget = errors.New("blocked target")

const defaultMaxRedirects = 10

// SafeOptions configures SSRF and redirect protection for SafeDirect and
// SafeViaPort.
type SafeOptions struct {
	// AllowExplicitLocal permits user-entered explicit loopback/LAN literal IPs
	// (127.0.0.1, ::1, 10/8, 172.16/12, 192.168/16, 100.64/10, fc00::/7) and
	// explicit local hostnames (localhost, *.localhost, *.local, *.lan,
	// *.home.arpa, *.localdomain).
	//
	// Even when true:
	//   - DNS rebinding from a public domain to a private/loopback/CGNAT/ULA IP
	//     is ALWAYS rejected.
	//   - Cloud metadata, link-local, multicast, unspecified, reserved IPs, and
	//     metadata hostnames are ALWAYS rejected.
	//   - Loopback requests targeting BlockedLoopbackPorts are ALWAYS rejected.
	//   - Redirects from a public host to a local/private target are ALWAYS rejected.
	AllowExplicitLocal bool

	// BlockedLoopbackPorts lists loopback TCP ports (such as Lanflow's own
	// Mixed/HTTP/Socks/PAC/Probe ports) that may never be targeted by
	// loopback requests or redirects.
	BlockedLoopbackPorts []int

	// AllowHTTPDowngrade permits https -> http redirects when true.
	// Defaults to false (rejects downgrades).
	AllowHTTPDowngrade bool

	// MaxRedirects is the maximum number of redirects to follow.
	// Defaults to 10 when <= 0.
	MaxRedirects int

	// LookupNetIP overrides DNS resolution in SafeDirect (primarily for tests).
	// Nil uses net.DefaultResolver.LookupNetIP.
	LookupNetIP func(ctx context.Context, network, host string) ([]netip.Addr, error)
}

var (
	prefixThisNetwork   = netip.MustParsePrefix("0.0.0.0/8")
	prefixReservedV4    = netip.MustParsePrefix("240.0.0.0/4")
	prefixCGNAT         = netip.MustParsePrefix("100.64.0.0/10")
	prefixAlibabaIMDS   = netip.MustParsePrefix("100.100.100.200/32")
	prefixAWSIMDSv6     = netip.MustParsePrefix("fd00:ec2::254/128")
	prefixDiscardV6     = netip.MustParsePrefix("100::/64")
	prefixNAT64WellKnwn = netip.MustParsePrefix("64:ff9b::/96")
	prefix6to4          = netip.MustParsePrefix("2002::/16")
	prefixCompatV6      = netip.MustParsePrefix("::/96")
)

// normalizeAddr unmaps IPv4-mapped IPv6 addresses (e.g. ::ffff:169.254.169.254)
// and strips any IPv6 zone identifier so prefix and class checks cannot be bypassed.
func normalizeAddr(addr netip.Addr) netip.Addr {
	if !addr.IsValid() {
		return addr
	}
	return addr.Unmap().WithZone("")
}

// IsMetadataOrSpecial reports whether addr belongs to an unconditionally
// forbidden range: invalid, unspecified (0.0.0.0/8, ::/128), link-local
// unicast (169.254.0.0/16, fe80::/10), multicast (224.0.0.0/4, ff00::/8),
// reserved/broadcast (240.0.0.0/4), AWS IPv6 IMDS (fd00:ec2::254), Alibaba
// Cloud IMDS (100.100.100.200), discard-only (100::/64), deprecated IPv4-
// compatible IPv6 (::/96 excluding ::1), or NAT64/6to4 embedding a non-public IPv4.
func IsMetadataOrSpecial(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = normalizeAddr(addr)
	if addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsMulticast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() {
		return prefixThisNetwork.Contains(addr) ||
			prefixReservedV4.Contains(addr) ||
			prefixAlibabaIMDS.Contains(addr)
	}
	if prefixAWSIMDSv6.Contains(addr) || prefixDiscardV6.Contains(addr) {
		return true
	}
	if prefixCompatV6.Contains(addr) && !addr.IsLoopback() {
		return true
	}
	if prefixNAT64WellKnwn.Contains(addr) {
		b := addr.As16()
		v4 := netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
		return IsMetadataOrSpecial(v4) || IsPrivateOrLoopback(v4)
	}
	if prefix6to4.Contains(addr) {
		b := addr.As16()
		v4 := netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]})
		return IsMetadataOrSpecial(v4) || IsPrivateOrLoopback(v4)
	}
	return false
}

// IsPrivateOrLoopback reports whether addr is a loopback, RFC1918 private,
// IPv6 ULA (fc00::/7), or CGNAT (100.64.0.0/10) address.
func IsPrivateOrLoopback(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = normalizeAddr(addr)
	if addr.IsLoopback() || addr.IsPrivate() {
		return true
	}
	if addr.Is4() && prefixCGNAT.Contains(addr) {
		return true
	}
	return false
}

func normalizeHost(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.ToLower(h)
	h = strings.TrimRight(h, ".")
	return h
}

func isMetadataHostname(host string) bool {
	h := normalizeHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata", "instance-data", "instance-data.ec2.internal":
		return true
	}
	return strings.HasSuffix(h, ".metadata.google.internal")
}

func isLoopbackHostname(host string) bool {
	h := normalizeHost(host)
	return h == "localhost" || strings.HasSuffix(h, ".localhost")
}

func isLocalHostname(host string) bool {
	h := normalizeHost(host)
	if h == "" || isMetadataHostname(h) {
		return false
	}
	if isLoopbackHostname(h) {
		return true
	}
	return strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".localdomain") ||
		strings.HasSuffix(h, ".lan") ||
		strings.HasSuffix(h, ".home.arpa")
}

// IsExplicitLocalHost reports whether host is an explicit private/loopback IP
// literal or a local hostname (localhost, *.local, *.lan, *.home.arpa,
// *.localdomain). Metadata/special IPs and metadata hostnames return false.
func IsExplicitLocalHost(host string) bool {
	h := normalizeHost(host)
	if h == "" || isMetadataHostname(h) {
		return false
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		addr = normalizeAddr(addr)
		if IsMetadataOrSpecial(addr) {
			return false
		}
		return IsPrivateOrLoopback(addr)
	}
	return isLocalHostname(h)
}

// looksLikeNonCanonicalIPv4 detects obfuscated IPv4 literals (decimal
// 2130706433, hex 0x7f000001, octal 0177.0.0.1, shorthand 127.1) that
// netip.ParseAddr rejects but OS/proxy resolvers might still accept.
func looksLikeNonCanonicalIPv4(host string) bool {
	h := normalizeHost(host)
	if h == "" || strings.Contains(h, ":") {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return false
	}
	parts := strings.Split(h, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		if strings.HasPrefix(p, "0x") {
			if len(p) == 2 {
				return false
			}
			for i := 2; i < len(p); i++ {
				c := p[i]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
					return false
				}
			}
			continue
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}

func isBlockedPort(port int, blocked []int) bool {
	if port <= 0 {
		return false
	}
	for _, p := range blocked {
		if p == port {
			return true
		}
	}
	return false
}

// ValidateAddr validates a resolved or literal IP address and port against opts.
// explicitLocal must be true ONLY when the caller requested an explicit local
// IP literal or local hostname (never when a public domain resolved to a
// private/loopback address).
func ValidateAddr(addr netip.Addr, port int, opts SafeOptions, explicitLocal bool) error {
	if !addr.IsValid() {
		return fmt.Errorf("%w: invalid IP address", ErrBlockedTarget)
	}
	addr = normalizeAddr(addr)
	if IsMetadataOrSpecial(addr) {
		return fmt.Errorf("%w: metadata or special address %s is not allowed", ErrBlockedTarget, addr)
	}
	if addr.IsLoopback() && isBlockedPort(port, opts.BlockedLoopbackPorts) {
		return fmt.Errorf("%w: loopback port %d is blocked", ErrBlockedTarget, port)
	}
	if IsPrivateOrLoopback(addr) && !(opts.AllowExplicitLocal && explicitLocal) {
		return fmt.Errorf("%w: private or loopback address %s is not allowed", ErrBlockedTarget, addr)
	}
	return nil
}

func effectivePort(u *url.URL) (int, error) {
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return 0, fmt.Errorf("%w: invalid port %q", ErrBlockedTarget, p)
		}
		return n, nil
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return 80, nil
	case "https":
		return 443, nil
	default:
		return 0, fmt.Errorf("%w: unsupported scheme %q", ErrBlockedTarget, u.Scheme)
	}
}

// ValidateURL validates a request URL's scheme, host, and port against opts.
func ValidateURL(u *url.URL, opts SafeOptions) error {
	if u == nil {
		return fmt.Errorf("%w: nil URL", ErrBlockedTarget)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q", ErrBlockedTarget, u.Scheme)
	}
	if u.Opaque != "" {
		return fmt.Errorf("%w: opaque URL is not allowed", ErrBlockedTarget)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: empty host", ErrBlockedTarget)
	}
	port, err := effectivePort(u)
	if err != nil {
		return err
	}
	if isMetadataHostname(host) {
		return fmt.Errorf("%w: metadata hostname %q is not allowed", ErrBlockedTarget, host)
	}
	if looksLikeNonCanonicalIPv4(host) {
		return fmt.Errorf("%w: non-canonical IP address %q is not allowed", ErrBlockedTarget, host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return ValidateAddr(addr, port, opts, opts.AllowExplicitLocal)
	}
	if isLocalHostname(host) {
		if !opts.AllowExplicitLocal {
			return fmt.Errorf("%w: local hostname %q is not allowed", ErrBlockedTarget, host)
		}
		if isLoopbackHostname(host) && isBlockedPort(port, opts.BlockedLoopbackPorts) {
			return fmt.Errorf("%w: loopback port %d is blocked", ErrBlockedTarget, port)
		}
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	if normalizeHost(a.Hostname()) != normalizeHost(b.Hostname()) {
		return false
	}
	pa, errA := effectivePort(a)
	pb, errB := effectivePort(b)
	return errA == nil && errB == nil && pa == pb
}

func checkRedirect(opts SafeOptions) func(req *http.Request, via []*http.Request) error {
	maxRedir := opts.MaxRedirects
	if maxRedir <= 0 {
		maxRedir = defaultMaxRedirects
	}
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedir {
			return fmt.Errorf("%w: stopped after %d redirects", ErrBlockedTarget, maxRedir)
		}
		if err := ValidateURL(req.URL, opts); err != nil {
			return err
		}
		if !opts.AllowHTTPDowngrade && strings.EqualFold(req.URL.Scheme, "http") {
			for _, prev := range via {
				if prev != nil && prev.URL != nil && strings.EqualFold(prev.URL.Scheme, "https") {
					return fmt.Errorf("%w: https to http redirect downgrade is not allowed", ErrBlockedTarget)
				}
			}
		}
		// Never allow a public host to redirect to a local/private/loopback target.
		if IsExplicitLocalHost(req.URL.Hostname()) {
			for _, prev := range via {
				if prev != nil && prev.URL != nil && !IsExplicitLocalHost(prev.URL.Hostname()) {
					return fmt.Errorf("%w: redirect from public host to local target %q is not allowed", ErrBlockedTarget, req.URL.Hostname())
				}
			}
		}
		// Strip credentials on cross-origin redirects (check both initial and previous hop
		// so a bounce A -> B -> A cannot re-attach initial credentials).
		if len(via) > 0 {
			if !sameOrigin(via[0].URL, req.URL) || !sameOrigin(via[len(via)-1].URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Proxy-Authorization")
				req.Header.Del("Cookie")
			}
		}
		return nil
	}
}

type safeRoundTripper struct {
	base http.RoundTripper
	opts SafeOptions
}

func (rt *safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("%w: nil request", ErrBlockedTarget)
	}
	if err := ValidateURL(req.URL, rt.opts); err != nil {
		return nil, err
	}
	return rt.base.RoundTrip(req)
}

func lookupNetwork(dialNetwork string) string {
	switch dialNetwork {
	case "tcp4", "udp4":
		return "ip4"
	case "tcp6", "udp6":
		return "ip6"
	default:
		return "ip"
	}
}

func safeDialContext(opts SafeOptions) func(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	lookup := opts.LookupNetIP
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, portStr, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid address %q: %v", ErrBlockedTarget, address, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil {
			port, err = net.LookupPort(network, portStr)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid port %q: %v", ErrBlockedTarget, portStr, err)
			}
		}
		if isMetadataHostname(host) {
			return nil, fmt.Errorf("%w: metadata hostname %q is not allowed", ErrBlockedTarget, host)
		}
		if looksLikeNonCanonicalIPv4(host) {
			return nil, fmt.Errorf("%w: non-canonical IP address %q is not allowed", ErrBlockedTarget, host)
		}
		if addr, err := netip.ParseAddr(host); err == nil {
			if err := ValidateAddr(addr, port, opts, opts.AllowExplicitLocal); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(normalizeAddr(addr).String(), strconv.Itoa(port)))
		}
		explicitLocal := isLocalHostname(host)
		if explicitLocal && !opts.AllowExplicitLocal {
			return nil, fmt.Errorf("%w: local hostname %q is not allowed", ErrBlockedTarget, host)
		}
		// Resolve host ONCE, validate EVERY returned IP, and dial the validated
		// IP literal directly so DNS rebinding cannot occur between check and connect.
		addrs, err := lookup(ctx, lookupNetwork(network), host)
		if err != nil {
			return nil, err
		}
		if len(addrs) == 0 {
			return nil, fmt.Errorf("lookup %s: no such host", host)
		}
		validated := make([]netip.Addr, 0, len(addrs))
		for _, a := range addrs {
			if err := ValidateAddr(a, port, opts, explicitLocal); err != nil {
				return nil, err
			}
			validated = append(validated, normalizeAddr(a))
		}
		var lastErr error
		portText := strconv.Itoa(port)
		for _, ip := range validated {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), portText))
			if err == nil {
				return conn, nil
			}
			lastErr = err
			if ctx.Err() != nil {
				break
			}
		}
		return nil, lastErr
	}
}

// SafeDirect returns a direct HTTP client (ignoring system proxy / HTTP_PROXY)
// protected against SSRF, DNS rebinding, private/metadata IP access, blocked
// loopback ports, https->http downgrades, and cross-boundary redirects.
func SafeDirect(timeout time.Duration, opts SafeOptions) *http.Client {
	optsCopy := opts
	if len(opts.BlockedLoopbackPorts) > 0 {
		optsCopy.BlockedLoopbackPorts = append([]int(nil), opts.BlockedLoopbackPorts...)
	}
	t := transport(nil)
	t.DialContext = safeDialContext(optsCopy)
	t.MaxIdleConns = 4
	t.IdleConnTimeout = 15 * time.Second
	return &http.Client{
		Timeout:       timeout,
		Transport:     &safeRoundTripper{base: t, opts: optsCopy},
		CheckRedirect: checkRedirect(optsCopy),
	}
}

// SafeViaPort returns an HTTP client whose requests go through the local proxy
// at 127.0.0.1:port while validating every request URL and redirect against
// opts. DialContext is NOT restricted to avoid blocking 127.0.0.1:port itself.
func SafeViaPort(port int, timeout time.Duration, opts SafeOptions) *http.Client {
	optsCopy := opts
	if len(opts.BlockedLoopbackPorts) > 0 {
		optsCopy.BlockedLoopbackPorts = append([]int(nil), opts.BlockedLoopbackPorts...)
	}
	u := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	t := transport(http.ProxyURL(u))
	t.DisableKeepAlives = true
	return &http.Client{
		Timeout:       timeout,
		Transport:     &safeRoundTripper{base: t, opts: optsCopy},
		CheckRedirect: checkRedirect(optsCopy),
	}
}
