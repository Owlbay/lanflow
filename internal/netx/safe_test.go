package netx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsMetadataOrSpecial(t *testing.T) {
	t.Parallel()
	blocked := []string{
		"169.254.169.254",
		"::ffff:169.254.169.254",
		"::ffff:a9fe:a9fe",
		"169.254.170.2",
		"fe80::1",
		"fe80::1%en0",
		"fd00:ec2::254",
		"100.100.100.200",
		"::ffff:100.100.100.200",
		"0.0.0.0",
		"0.1.2.3",
		"::ffff:0.0.0.0",
		"::",
		"224.0.0.1",
		"239.255.255.250",
		"ff02::1",
		"255.255.255.255",
		"240.0.0.1",
		"100::1",
		"::169.254.169.254",
		"64:ff9b::169.254.169.254",
		"64:ff9b::127.0.0.1",
		"2002:a9fe:a9fe::1",
		"2002:7f00:1::1",
	}
	for _, s := range blocked {
		addr := netip.MustParseAddr(s)
		if !IsMetadataOrSpecial(addr) {
			t.Errorf("IsMetadataOrSpecial(%q) = false, want true", s)
		}
		if err := ValidateAddr(addr, 80, SafeOptions{AllowExplicitLocal: true}, true); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateAddr(%q, AllowExplicitLocal=true) = %v, want ErrBlockedTarget", s, err)
		}
	}

	if !IsMetadataOrSpecial(netip.Addr{}) {
		t.Error("invalid Addr must be treated as special/blocked")
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:4700:4700::1111",
		"127.0.0.1",
		"::1",
		"192.168.1.1",
		"10.0.0.1",
		"172.16.0.1",
		"100.64.0.1",
		"fd12:3456:789a::1",
	}
	for _, s := range allowed {
		addr := netip.MustParseAddr(s)
		if IsMetadataOrSpecial(addr) {
			t.Errorf("IsMetadataOrSpecial(%q) = true, want false", s)
		}
	}
}

func TestIsPrivateOrLoopbackAndUnmap(t *testing.T) {
	t.Parallel()
	priv := []string{
		"127.0.0.1",
		"::ffff:127.0.0.1",
		"::1",
		"10.0.0.1",
		"::ffff:10.0.0.1",
		"172.16.0.1",
		"192.168.1.10",
		"::ffff:192.168.1.10",
		"100.64.0.1",
		"::ffff:100.64.0.1",
		"fc00::1",
		"fd12:3456::1",
	}
	for _, s := range priv {
		addr := netip.MustParseAddr(s)
		if !IsPrivateOrLoopback(addr) {
			t.Errorf("IsPrivateOrLoopback(%q) = false, want true", s)
		}
		// Blocked when AllowExplicitLocal is false.
		if err := ValidateAddr(addr, 8080, SafeOptions{AllowExplicitLocal: false}, true); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateAddr(%q, AllowExplicitLocal=false) = %v, want ErrBlockedTarget", s, err)
		}
		// Blocked on DNS rebinding (explicitLocal=false) even when AllowExplicitLocal is true.
		if err := ValidateAddr(addr, 8080, SafeOptions{AllowExplicitLocal: true}, false); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateAddr(%q, explicitLocal=false) = %v, want ErrBlockedTarget", s, err)
		}
		// Allowed when explicitly requested and AllowExplicitLocal is true.
		if err := ValidateAddr(addr, 8080, SafeOptions{AllowExplicitLocal: true}, true); err != nil {
			t.Errorf("ValidateAddr(%q, explicitLocal=true) = %v, want nil", s, err)
		}
	}

	// Blocked self-ports on loopback (including IPv4-mapped IPv6).
	opts := SafeOptions{AllowExplicitLocal: true, BlockedLoopbackPorts: []int{7890, 11233}}
	for _, s := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1"} {
		addr := netip.MustParseAddr(s)
		if err := ValidateAddr(addr, 7890, opts, true); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateAddr(%q, port=7890) = %v, want ErrBlockedTarget", s, err)
		}
		if err := ValidateAddr(addr, 25500, opts, true); err != nil {
			t.Errorf("ValidateAddr(%q, port=25500) = %v, want nil", s, err)
		}
	}
}

func TestValidateURLBlocksSchemesMetadataAndObfuscatedIPs(t *testing.T) {
	t.Parallel()
	opts := SafeOptions{AllowExplicitLocal: true, BlockedLoopbackPorts: []int{7890}}
	badURLs := []string{
		"file:///etc/passwd",
		"ftp://example.com/sub",
		"gopher://127.0.0.1:6379/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://[fe80::1]/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://0.0.0.0/",
		"http://0.1.2.3/",
		"http://100.100.100.200/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata.goog/",
		"http://127.0.0.1:7890/",
		"http://[::1]:7890/",
		"http://[::ffff:127.0.0.1]:7890/",
		"http://localhost:7890/",
		"http://sub.localhost:7890/",
		"http://2130706433/",
		"http://0x7f000001/",
		"http://0177.0.0.1/",
		"http://127.1/",
		"http://2852039166/",
	}
	for _, raw := range badURLs {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", raw, err)
		}
		if err := ValidateURL(u, opts); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateURL(%q) = %v, want ErrBlockedTarget", raw, err)
		}
	}

	// Explicit local allowed when AllowExplicitLocal is true and port not blocked.
	goodURLs := []string{
		"https://example.com/sub",
		"http://127.0.0.1:25500/sub",
		"http://localhost:25500/sub",
		"http://192.168.1.5:8080/sub",
		"http://mybox.local:8080/sub",
	}
	for _, raw := range goodURLs {
		u, _ := url.Parse(raw)
		if err := ValidateURL(u, opts); err != nil {
			t.Errorf("ValidateURL(%q, AllowExplicitLocal=true) = %v, want nil", raw, err)
		}
	}

	// Strict public-only blocks all local hosts.
	strictOpts := SafeOptions{AllowExplicitLocal: false}
	for _, raw := range []string{
		"http://127.0.0.1:25500/sub",
		"http://localhost:25500/sub",
		"http://192.168.1.5:8080/sub",
		"http://mybox.local:8080/sub",
	} {
		u, _ := url.Parse(raw)
		if err := ValidateURL(u, strictOpts); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("ValidateURL(%q, AllowExplicitLocal=false) = %v, want ErrBlockedTarget", raw, err)
		}
	}
}

func TestSafeDirectBlockedSelfPort(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	port := srv.Listener.Addr().(*net.TCPAddr).Port

	// Blocked when server's port is in BlockedLoopbackPorts.
	cBlocked := SafeDirect(3*time.Second, SafeOptions{
		AllowExplicitLocal:   true,
		BlockedLoopbackPorts: []int{port},
	})
	if _, err := cBlocked.Get(srv.URL); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("expected ErrBlockedTarget for blocked loopback port %d, got %v", port, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked server received %d hits", hits.Load())
	}

	// Allowed when server's port is not blocked.
	cAllowed := SafeDirect(3*time.Second, SafeOptions{
		AllowExplicitLocal:   true,
		BlockedLoopbackPorts: []int{port + 1},
	})
	resp, err := cAllowed.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected allowed local request to succeed, got %v", err)
	}
	resp.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("expected 1 hit, got %d", hits.Load())
	}
}

func TestSafeDirectDNSRebindingBlocked(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	// Public domain resolving to 127.0.0.1 must be rejected even with AllowExplicitLocal=true.
	rebindClient := SafeDirect(3*time.Second, SafeOptions{
		AllowExplicitLocal: true,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	})
	if _, err := rebindClient.Get(fmt.Sprintf("http://rebind.example.com:%d/sub", port)); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("DNS rebinding to 127.0.0.1 should be blocked, got %v", err)
	}

	// Public domain returning mixed public + private IPs must also be rejected.
	mixedClient := SafeDirect(3*time.Second, SafeOptions{
		AllowExplicitLocal: true,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			return []netip.Addr{
				netip.MustParseAddr("93.184.216.34"),
				netip.MustParseAddr("192.168.1.1"),
			}, nil
		},
	})
	if _, err := mixedClient.Get(fmt.Sprintf("http://mixed.example.com:%d/sub", port)); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("mixed public+private DNS answer should be blocked, got %v", err)
	}

	// Explicit local hostname resolving to 127.0.0.1 on non-blocked port succeeds once.
	var lookups atomic.Int32
	localClient := SafeDirect(3*time.Second, SafeOptions{
		AllowExplicitLocal: true,
		LookupNetIP: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			lookups.Add(1)
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		},
	})
	resp, err := localClient.Get(fmt.Sprintf("http://subconverter.local:%d/sub", port))
	if err != nil {
		t.Fatalf("explicit local hostname should succeed, got %v", err)
	}
	resp.Body.Close()
	if lookups.Load() != 1 {
		t.Fatalf("expected single DNS lookup (no TOCTOU), got %d", lookups.Load())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 hit on server, got %d", hits.Load())
	}
}

func TestSafeDirectRejectsHTTPSDowngradeAndPublicToLocalRedirect(t *testing.T) {
	t.Parallel()
	var localHits atomic.Int32
	localTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer localTarget.Close()

	// 1. HTTPS -> HTTP downgrade rejected.
	httpsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, localTarget.URL+"/plain", http.StatusFound)
	}))
	defer httpsSrv.Close()

	c := SafeDirect(3*time.Second, SafeOptions{AllowExplicitLocal: true})
	// Trust the httptest TLS certificate while keeping our safeRoundTripper + CheckRedirect.
	c.Transport.(*safeRoundTripper).base.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	if _, err := c.Get(httpsSrv.URL + "/start"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("https -> http redirect must be blocked, got %v", err)
	}
	if localHits.Load() != 0 {
		t.Fatalf("downgraded target received %d hits", localHits.Load())
	}

	// 2. Public -> 127.0.0.1 cross-boundary redirect rejected by CheckRedirect.
	cr := checkRedirect(SafeOptions{AllowExplicitLocal: true})
	pubReq, _ := http.NewRequest(http.MethodGet, "https://public.example.com/sub", nil)
	for _, target := range []string{
		"https://127.0.0.1:25500/secret",
		"https://[::1]:25500/secret",
		"https://[::ffff:127.0.0.1]:25500/secret",
		"https://localhost:25500/secret",
		"https://192.168.1.1/admin",
		"https://nas.local/admin",
		"https://169.254.169.254/latest/meta-data",
		"file:///etc/passwd",
	} {
		nextReq, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := cr(nextReq, []*http.Request{pubReq}); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("redirect public -> %q: got %v, want ErrBlockedTarget", target, err)
		}
	}
}

func TestSafeDirectCrossOriginStripsAuthAndCookie(t *testing.T) {
	t.Parallel()
	var gotAuth, gotCookie string
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCookie = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusOK)
	}))
	defer dst.Close()

	var sameAuth, sameCookie string
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, dst.URL+"/land", http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/same-land", http.StatusFound)
		case "/same-land":
			sameAuth = r.Header.Get("Authorization")
			sameCookie = r.Header.Get("Cookie")
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer src.Close()

	c := SafeDirect(3*time.Second, SafeOptions{AllowExplicitLocal: true})

	// Cross-origin (different port on 127.0.0.1): headers stripped.
	req, _ := http.NewRequest(http.MethodGet, src.URL+"/cross", nil)
	req.Header.Set("Authorization", "Bearer top-secret")
	req.Header.Set("Cookie", "session=xyz")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("cross-origin redirect failed: %v", err)
	}
	resp.Body.Close()
	if gotAuth != "" || gotCookie != "" {
		t.Fatalf("cross-origin leaked credentials: auth=%q cookie=%q", gotAuth, gotCookie)
	}

	// Same-origin: headers preserved.
	req2, _ := http.NewRequest(http.MethodGet, src.URL+"/same", nil)
	req2.Header.Set("Authorization", "Bearer same-origin")
	req2.Header.Set("Cookie", "session=ok")
	resp2, err := c.Do(req2)
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	resp2.Body.Close()
	if sameAuth != "Bearer same-origin" || sameCookie != "session=ok" {
		t.Fatalf("same-origin lost credentials: auth=%q cookie=%q", sameAuth, sameCookie)
	}
}

func TestSafeViaPortDialsLocalProxyAndBlocksUnsafeTargets(t *testing.T) {
	t.Parallel()
	// Target server that serves /ok and /redir-meta and /redir-local.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("proxied-ok"))
		case "/redir-meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
		case "/redir-local":
			http.Redirect(w, r, "http://127.0.0.1:25500/secret", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer target.Close()

	// Minimal HTTP forward proxy on 127.0.0.1:<proxyPort>.
	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		// Forward public.example.com to our local target server so we can test
		// public -> local redirect through the proxy without external network.
		dest := r.URL.String()
		if r.URL.Hostname() == "public.example.com" {
			dest = target.URL + r.URL.RequestURI()
			if r.URL.Path != "" {
				dest = target.URL + r.URL.Path
			}
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, dest, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxySrv.Close()
	proxyPort := proxySrv.Listener.Addr().(*net.TCPAddr).Port

	// Include proxyPort itself in BlockedLoopbackPorts: SafeViaPort must still
	// dial the proxy itself, while blocking requests targeting 127.0.0.1:<proxyPort>.
	c := SafeViaPort(proxyPort, 5*time.Second, SafeOptions{
		AllowExplicitLocal:   true,
		BlockedLoopbackPorts: []int{proxyPort},
	})

	// 1. Valid request through local proxy succeeds!
	resp, err := c.Get(target.URL + "/ok")
	if err != nil {
		t.Fatalf("SafeViaPort valid request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "proxied-ok" {
		t.Fatalf("body = %q, want proxied-ok", body)
	}
	before := proxyHits.Load()
	if before != 1 {
		t.Fatalf("expected 1 proxy hit, got %d", before)
	}

	// 2. Request targeting metadata IP is blocked before hitting proxy.
	if _, err := c.Get("http://169.254.169.254/latest/meta-data"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("metadata request via proxy: got %v, want ErrBlockedTarget", err)
	}
	if _, err := c.Get("http://[::ffff:169.254.169.254]/latest/meta-data"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("v4-mapped metadata request via proxy: got %v, want ErrBlockedTarget", err)
	}

	// 3. Request targeting the proxy's own port is blocked before hitting proxy.
	if _, err := c.Get("http://127.0.0.1:" + strconv.Itoa(proxyPort) + "/self"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("self-port request via proxy: got %v, want ErrBlockedTarget", err)
	}
	if proxyHits.Load() != before {
		t.Fatalf("blocked requests must not reach proxy: hits %d -> %d", before, proxyHits.Load())
	}

	// 4. Redirect to metadata IP is blocked by CheckRedirect.
	if _, err := c.Get(target.URL + "/redir-meta"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("redirect to metadata via proxy: got %v, want ErrBlockedTarget", err)
	}

	// 5. Public host redirecting to 127.0.0.1 is blocked by CheckRedirect.
	if _, err := c.Get("http://public.example.com/redir-local"); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("public -> local redirect via proxy: got %v, want ErrBlockedTarget", err)
	}
}
