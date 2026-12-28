package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

func TestOnLocalNetwork(t *testing.T) {
	for host, want := range map[string]bool{
		"192.168.1.20": true, "10.0.0.2": true, "172.16.3.4": true, "169.254.1.1": true, "fd00::2": true, "fe80::1": true,
		"::ffff:192.168.1.2": true, "nas": true, "nas.local": true, "Nas.LAN.": true, "a.home.arpa": true,
		"127.0.0.1": false, "::1": false, "localhost": false, "100.64.0.1": false, "8.8.8.8": false,
		"dav.example.com": false, "example.ts.net": false, "": false,
	} {
		if got := onLocalNetwork(host); got != want {
			t.Errorf("onLocalNetwork(%q) = %v", host, got)
		}
	}
}

// macSystem gives h what macOS and iOS register: the local network, of which
// the system says nothing.
func macSystem(h *harness) {
	h.s.d.perms = perm.Items{perm.LocalNetwork: perm.NewFake(perm.Unknown).Items()[perm.LocalNetwork]}
}

func noRoute() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}
}

func listsLocalNetwork(h *harness) bool {
	return slices.ContainsFunc(h.s.Permissions(), func(p PermissionStatus) bool { return p.ID == perm.LocalNetwork })
}

// TestLocalNetworkSubscription: only a download from the local network that
// nothing answered says so, on Apple's systems.
func TestLocalNetworkSubscription(t *testing.T) {
	lost := fmt.Errorf("下载失败：%w", netx.ErrUnreachable)
	for name, c := range map[string]struct {
		url   string
		err   error
		apple bool
		want  string // the host, "" for the ordinary error
	}{
		"private":    {"http://192.168.1.20/sub", lost, true, "192.168.1.20"},
		"local name": {"http://nas.local/sub?token=x", lost, true, "nas.local"},
		"public":     {"https://sub.example.com/x", lost, true, ""},
		"refused":    {"http://192.168.1.20/sub", errors.New("拒绝连接"), true, ""},
		"elsewhere":  {"http://192.168.1.20/sub", lost, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil)
			if c.apple {
				macSystem(h)
			}
			h.prof.fetchErr = c.err
			_, err := h.s.ImportSubscriptionURL(c.url, "", "", false, false)
			host, ok := LocalNetworkHost(err)
			if err == nil || host != c.want || ok != (c.want != "") {
				t.Fatalf("import: %v (host %q)", err, host)
			}
			if listsLocalNetwork(h) != ok {
				t.Fatalf("listed: %v", h.s.Permissions())
			}

			sub, _ := h.store.Put(model.Subscription{Name: "家里", Source: "url", URL: c.url})
			err = h.s.UpdateSubscription(sub.ID)
			if host, _ := LocalNetworkHost(err); err == nil || host != c.want {
				t.Fatalf("update: %v (host %q)", err, host)
			}
			if got, _ := h.store.Get(sub.ID); c.want != "" && got.LastError != err.Error() {
				t.Fatalf("LastError = %q", got.LastError)
			}
		})
	}
}

func TestLocalNetworkWebDAV(t *testing.T) {
	for url, want := range map[string]string{
		"http://192.168.1.20/dav":     "192.168.1.20",
		"https://dav.example.com/dav": "",
	} {
		t.Run(url, func(t *testing.T) {
			h := newHarness(t, nil)
			macSystem(h)
			h.s.d.httpDirect = func(time.Duration) *http.Client {
				return &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, noRoute() })}
			}
			save(t, h, func(set *model.Settings) { set.WebDAV = model.WebDAVSettings{URL: url} })
			_, listErr := h.s.ListBackups()
			for name, err := range map[string]error{"test": h.s.TestWebDAV(), "backup": h.s.BackupNow(), "list": listErr} {
				if host, _ := LocalNetworkHost(err); err == nil || host != want {
					t.Errorf("%s: %v (host %q)", name, err, host)
				}
			}
		})
	}
}

// Installing apps is not allowed on any Android to begin with: it is listed
// once the user wanted it, or has allowed it.
func TestInstallAppsListedOnceUsed(t *testing.T) {
	h := newHarness(t, nil)
	f := perm.NewFake(perm.Blocked)
	h.s.d.perms = perm.Items{perm.InstallApps: f.Items()[perm.InstallApps]}
	listed := func() bool {
		h.s.lookAtPermission(perm.InstallApps)
		return slices.ContainsFunc(h.s.Permissions(), func(p PermissionStatus) bool { return p.ID == perm.InstallApps })
	}
	if listed() {
		t.Fatal("listed before the user wanted it")
	}
	err := h.s.RequestPermissions([]Permission{perm.InstallApps})
	if need, ok := AuthNeeded(err); !ok || need.State != perm.Blocked || need.CanAsk() {
		t.Fatalf("RequestPermissions = %v", err)
	}
	if !listed() {
		t.Fatal("not listed once wanted")
	}
	if len(f.Requests()) != 0 {
		t.Fatalf("prompted: %v", f.Requests())
	}

	h = newHarness(t, nil)
	h.s.d.perms = perm.Items{perm.InstallApps: perm.NewFake(perm.Allowed).Items()[perm.InstallApps]}
	if !listed() {
		t.Fatal("not listed though allowed")
	}
}

// lost is a transport nothing answers.
func lost(*http.Request) (*http.Response, error) { return nil, noRoute() }

// downloadProf is a fakeProf whose downloads run for real, over rt.
type downloadProf struct {
	*fakeProf
	rt http.RoundTripper
}

func (p downloadProf) Fetch(ctx context.Context, c *http.Client, url, ua string) (profile.Fetched, error) {
	if p.rt != nil {
		c = &http.Client{Transport: p.rt}
	}
	return profile.Fetch(ctx, c, url, ua)
}

func (p downloadProf) FetchRaw(ctx context.Context, c *http.Client, url, ua string) (profile.Fetched, error) {
	if p.rt != nil {
		c = &http.Client{Transport: p.rt}
	}
	return profile.FetchRaw(ctx, c, url, ua)
}

// What runs on its own says why in the notice too, and keeps what failed,
// without the link, in its details.
func TestLocalNetworkNoticeSaysWhy(t *testing.T) {
	const why = "如果系统问过「本地网络」，请确认允许了 Lanflow。"
	check := func(t *testing.T, h *harness, ev EventID) {
		t.Helper()
		n, ok := h.s.standing(ev)
		if !ok || n.Detail != why || !strings.Contains(n.Raw, "no route to host") {
			t.Fatalf("%v: detail %q, raw %q", ok, n.Detail, n.Raw)
		}
		if strings.Contains(n.Raw, "secret") || strings.Contains(n.Raw, "/dav") || strings.Contains(n.Raw, "/sub") {
			t.Fatalf("the link is in the details: %q", n.Raw)
		}
	}
	t.Run("subscription", func(t *testing.T) {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(lost)}
		_, _ = h.store.Put(model.Subscription{Name: "家里", Source: "url", URL: "http://192.168.1.20/sub?token=secret", AutoUpdateHours: 6})
		h.s.runAutoUpdates()
		check(t, h, EvSubFailed)
	})
	t.Run("backup", func(t *testing.T) {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.httpDirect = func(time.Duration) *http.Client { return &http.Client{Transport: roundTripFunc(lost)} }
		save(t, h, func(set *model.Settings) { set.WebDAV = model.WebDAVSettings{URL: "http://192.168.1.20/dav"} })
		h.s.tellBackupFailed(h.s.backup(true))
		check(t, h, EvBackupFailed)
	})
	// The server went away between the folder and the file.
	t.Run("backup upload", func(t *testing.T) {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.httpDirect = func(time.Duration) *http.Client {
			return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPut {
					return lost(r)
				}
				return &http.Response{StatusCode: http.StatusCreated, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
			})}
		}
		save(t, h, func(set *model.Settings) { set.WebDAV = model.WebDAVSettings{URL: "http://192.168.1.20/dav"} })
		h.s.tellBackupFailed(h.s.backup(true))
		check(t, h, EvBackupFailed)
	})
	t.Run("aggregate", func(t *testing.T) {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(lost)}
		sub, _ := h.store.Put(model.Subscription{Name: "聚合", Source: model.SourceAggregate, AutoUpdateHours: 6})
		_ = h.store.SetAggregateSpec(sub.ID, model.AggregateSpec{Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "http://192.168.1.20/sub?token=secret"}}})
		h.s.runAutoUpdates()
		check(t, h, EvSubFailed)
		cur, _ := h.store.Get(sub.ID)
		if !strings.HasSuffix(cur.LastError, "请确认允许了 Lanflow。仍在使用上次的配置。") {
			t.Fatalf("%q", cur.LastError)
		}
	})
}

// The permission component's core runs as root, which the system lets on the
// local network: what it cannot reach is down, and nothing is dialed.
func TestLocalNetworkThroughRootCore(t *testing.T) {
	h := newHarness(t, nil)
	macSystem(h)
	h.s.d.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		t.Errorf("dialed %s", addr)
		return nil, noRoute()
	}
	client := deadEndProxy(t, 0)
	h.s.d.httpVia = func(int, time.Duration) *http.Client { return client }
	save(t, h, func(set *model.Settings) { set.WebDAV = model.WebDAVSettings{URL: "http://192.168.1.20/dav"} })
	h.s.mu.Lock()
	h.s.state.st.Core, h.s.state.tunRunner = model.CoreRunning, true
	h.s.mu.Unlock()
	err := h.s.TestWebDAV()
	if _, ok := LocalNetworkHost(err); ok || err == nil || !strings.Contains(err.Error(), "502") || listsLocalNetwork(h) {
		t.Fatalf("%v, listed %v", err, listsLocalNetwork(h))
	}
}

// The details tell a name that was not found from no route and from no answer.
func TestLocalNetworkCause(t *testing.T) {
	for want, fail := range map[string]error{
		"no such host":     &net.DNSError{Err: "no such host", Name: "nas.local", IsNotFound: true},
		"no route to host": noRoute(),
		"下载超时":             &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded},
	} {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, fail })}
		_, err := h.s.ImportSubscriptionURL("http://nas.local/sub", "", "", false, false)
		if _, ok := LocalNetworkHost(err); !ok || !strings.Contains(errorText(err), want) || strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, details %q", want, err, errorText(err))
		}
	}
}

// deadEndProxy is a proxy on the loopback that reaches nothing, the way mihomo
// answers for what it cannot dial.
func deadEndProxy(t *testing.T, connect int) *http.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || connect != http.StatusOK {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		_, _ = c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
		_ = c.Close() // and nothing behind it
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	tr := &http.Transport{Proxy: http.ProxyURL(u)}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr}
}

// Through the core a server that cannot be reached is a bad gateway or a
// closed tunnel: a dial from here tells whether it is this machine that cannot.
func TestLocalNetworkThroughCore(t *testing.T) {
	for name, c := range map[string]struct {
		url     string
		connect int   // what CONNECT is answered
		dial    error // of this machine's own dial, nil: it connects
		want    string
		dialed  string
	}{
		"http":             {"http://192.168.1.20/dav", 0, noRoute(), "192.168.1.20", "192.168.1.20:80"},
		"https closed":     {"https://192.168.1.20/dav", http.StatusOK, noRoute(), "192.168.1.20", "192.168.1.20:443"},
		"https refused":    {"https://nas.local:5006/dav", http.StatusBadGateway, noRoute(), "nas.local", "nas.local:5006"},
		"reached directly": {"http://192.168.1.20/dav", 0, nil, "", "192.168.1.20:80"},
		"refused directly": {"http://192.168.1.20/dav", 0, syscall.ECONNREFUSED, "", "192.168.1.20:80"},
		"public":           {"https://dav.example.com/dav", http.StatusOK, noRoute(), "", ""},
	} {
		for _, what := range []string{"webdav", "subscription"} {
			t.Run(what+" "+name, func(t *testing.T) {
				h := newHarness(t, nil)
				macSystem(h)
				var dialed []string
				h.s.d.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
					dialed = append(dialed, addr)
					if c.dial != nil {
						return nil, c.dial
					}
					a, b := net.Pipe()
					_ = b.Close()
					return a, nil
				}
				client := deadEndProxy(t, c.connect)
				h.s.d.httpVia = func(int, time.Duration) *http.Client { return client }
				h.s.mu.Lock()
				h.s.state.st.Core = model.CoreRunning
				h.s.mu.Unlock()
				var err error
				if what == "webdav" {
					save(t, h, func(set *model.Settings) { set.WebDAV = model.WebDAVSettings{URL: c.url} })
					err = h.s.TestWebDAV()
				} else {
					// The real client of a download through the proxy is
					// guarded against dialing a test server.
					h.s.d.prof = downloadProf{h.prof, client.Transport}
					_, err = h.s.ImportSubscriptionURL(c.url, "", "", true, false)
				}
				host, _ := LocalNetworkHost(err)
				if err == nil || host != c.want {
					t.Fatalf("%v (host %q)", err, host)
				}
				if c.want == "" && c.connect == 0 && !strings.Contains(err.Error(), "502") {
					t.Fatalf("the 502 is gone: %v", err)
				}
				if got := strings.Join(slices.Compact(dialed), ","); got != c.dialed {
					t.Fatalf("dialed %q", got)
				}
			})
		}
	}
}

// After a redirect the failure is the other server's: it is the one judged,
// and named.
func TestLocalNetworkRedirect(t *testing.T) {
	for to, want := range map[string]string{
		"https://sub.example.com/x": "",
		"http://192.168.1.30/x":     "192.168.1.30",
	} {
		h := newHarness(t, nil)
		macSystem(h)
		h.s.d.prof = downloadProf{h.prof, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "192.168.1.20" {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {to}}, Body: http.NoBody, Request: r}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: r.URL.Hostname(), IsNotFound: true}
		})}
		_, err := h.s.ImportSubscriptionURL("http://192.168.1.20/sub", "", "", false, false)
		if host, _ := LocalNetworkHost(err); err == nil || host != want || listsLocalNetwork(h) != (want != "") {
			t.Errorf("to %s: %v (host %q)", to, err, host)
		}
	}
}

func TestLocalNetworkAggregate(t *testing.T) {
	h := newHarness(t, nil)
	macSystem(h)
	h.s.d.prof = downloadProf{h.prof, roundTripFunc(lost)}
	spec := model.AggregateSpec{Sources: []model.AggregateSource{{ID: "s1", Kind: model.AggSourceURL, URL: "http://192.168.1.20/sub"}}}
	in := h.s.gatherAggregate(model.Subscription{Name: "聚合"}, spec)
	if host, _ := LocalNetworkHost(in[0].Err); host != "192.168.1.20" || !listsLocalNetwork(h) {
		t.Fatalf("%v", in[0].Err)
	}
}
