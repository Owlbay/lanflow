package app

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/profile"
)

func TestIconDataRejectsArbitraryAndLocalURLs(t *testing.T) {
	var hits atomic.Int32
	png := []byte("\x89PNG\r\n\x1a\nfake-icon-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(png)
	}))
	defer srv.Close()

	h := newHarness(t, nil)

	// 1. Inline SVG and data: URLs still work without being in groupIcons.
	svg := `<svg xmlns="http://www.w3.org/2000/svg"></svg>`
	if d, ok := h.s.IconData(svg); !ok || string(d) != svg {
		t.Fatalf("inline svg failed: ok=%v data=%q", ok, d)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	if d, ok := h.s.IconData(dataURL); !ok || !bytes.Equal(d, png) {
		t.Fatalf("data url failed: ok=%v", ok)
	}

	// 2. Arbitrary remote URL NOT in groupIcons/Proxies() snapshot is rejected
	// without spawning any background fetch or hitting the server.
	if d, ok := h.s.IconData(srv.URL + "/arbitrary.png"); ok || d != nil {
		t.Fatalf("arbitrary URL must be rejected: ok=%v", ok)
	}
	if d, ok := h.s.IconData("http://169.254.169.254/latest/meta-data/"); ok || d != nil {
		t.Fatalf("arbitrary metadata URL must be rejected: ok=%v", ok)
	}
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("arbitrary URL triggered %d server hits", hits.Load())
	}

	// 3. Even when a malicious subscription registers a loopback/local URL in
	// groupIcons, the strict public-only SafeDirect icon client refuses to dial it.
	localIconURL := srv.URL + "/group.png"
	h.s.mu.Lock()
	h.s.state.groupIcons = map[string]string{"Proxy": localIconURL}
	h.s.mu.Unlock()

	if d, ok := h.s.IconData(localIconURL); ok || d != nil {
		t.Fatalf("initial call should not have data: ok=%v", ok)
	}
	// Wait for the background fetchIcon goroutine to record failure.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.s.mu.Lock()
		c := h.s.iconsLocked()
		h.s.mu.Unlock()
		c.mu.Lock()
		_, failed := c.failed[localIconURL]
		pending := c.pending[localIconURL]
		c.mu.Unlock()
		if failed && !pending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if hits.Load() != 0 {
		t.Fatalf("strict public-only icon client must not hit loopback server, got %d hits", hits.Load())
	}

	// 4. When a test injects a custom httpDirect client, a known snapshot icon downloads.
	knownURL := srv.URL + "/injected.png"
	h.s.d.httpDirect = func(time.Duration) *http.Client { return srv.Client() }
	h.s.mu.Lock()
	h.s.state.groupIcons["Injected"] = knownURL
	h.s.mu.Unlock()

	topics := make(chan Topic, 8)
	unsub := h.s.OnChange(func(tp Topic) {
		select {
		case topics <- tp:
		default:
		}
	})
	defer unsub()

	_, _ = h.s.IconData(knownURL)
	gotTopic := false
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for !gotTopic {
		select {
		case tp := <-topics:
			if tp == TopicProxies {
				gotTopic = true
			}
		case <-timer.C:
			t.Fatal("timed out waiting for TopicProxies after injected icon download")
		}
	}
	if d, ok := h.s.IconData(knownURL); !ok || !bytes.Equal(d, png) {
		t.Fatalf("injected icon fetch failed: ok=%v data=%q", ok, d)
	}
}

func TestSSRFSubscriptionOverrideAggregateBlockMetadataAndSelfPorts(t *testing.T) {
	var selfHits atomic.Int32
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		_, _ = w.Write([]byte("log-level: warning\n"))
	}))
	defer selfSrv.Close()
	selfPort := selfSrv.Listener.Addr().(*net.TCPAddr).Port

	var redirHits atomic.Int32
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirHits.Add(1)
		switch r.URL.Path {
		case "/to-meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/to-self":
			http.Redirect(w, r, selfSrv.URL+"/secret", http.StatusFound)
		default:
			_, _ = w.Write([]byte("log-level: warning\n"))
		}
	}))
	defer redirSrv.Close()

	h := newHarness(t, nil)
	// Mark selfPort as Lanflow's MixedPort so it is in BlockedLoopbackPorts.
	h.s.mu.Lock()
	h.s.state.settings.MixedPort = selfPort
	h.s.state.st.MixedPort = selfPort
	h.s.mu.Unlock()

	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://[fe80::1]/sub",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://0.0.0.0/sub",
		fmt.Sprintf("http://127.0.0.1:%d/sub", selfPort),
		fmt.Sprintf("http://[::1]:%d/sub", selfPort),
		fmt.Sprintf("http://localhost:%d/sub", selfPort),
	}

	cur, _ := h.store.Current()
	for _, u := range blockedURLs {
		if _, err := h.s.ImportSubscriptionURL(u, "evil", "", false, false); err == nil {
			t.Errorf("ImportSubscriptionURL(%q) must fail", u)
		}
		edit := cur
		edit.URL = u
		if err := h.s.EditSubscription(edit); err == nil {
			t.Errorf("EditSubscription(%q) must fail", u)
		}
		if _, err := h.s.SaveOverrideEntry(model.Override{Name: "evil", Enabled: true, Global: true, Source: model.OverrideURL, URL: u}); err == nil {
			t.Errorf("SaveOverrideEntry(%q) must fail", u)
		}
		spec := profile.DefaultAggregateSpec()
		spec.Sources = []model.AggregateSource{{Kind: model.AggSourceURL, URL: u}}
		if _, err := h.s.PreviewAggregate(model.Subscription{}, spec); err == nil {
			t.Errorf("PreviewAggregate(%q) must fail", u)
		}
	}

	// Redirect from an allowed local server to metadata IP or to Lanflow's own MixedPort is blocked.
	if _, err := h.s.SaveOverrideEntry(model.Override{Name: "r1", Enabled: true, Global: true, Source: model.OverrideURL, URL: redirSrv.URL + "/to-meta"}); err == nil {
		t.Fatal("override redirect to metadata must be blocked")
	}
	if _, err := h.s.SaveOverrideEntry(model.Override{Name: "r2", Enabled: true, Global: true, Source: model.OverrideURL, URL: redirSrv.URL + "/to-self"}); err == nil {
		t.Fatal("override redirect to Lanflow MixedPort must be blocked")
	}
	if selfHits.Load() != 0 {
		t.Fatalf("Lanflow self-port received %d hits", selfHits.Load())
	}

	// Non-blocked local server still works (e.g. local subconverter/override).
	if _, err := h.s.SaveOverrideEntry(model.Override{Name: "ok-local", Enabled: true, Global: true, Source: model.OverrideURL, URL: redirSrv.URL + "/ok.yaml"}); err != nil {
		t.Fatalf("allowed local override failed: %v", err)
	}
}

func TestSafeFetchClientViaPort(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("via-ok"))
	}))
	defer target.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), nil)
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
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxySrv.Close()
	proxyPort := proxySrv.Listener.Addr().(*net.TCPAddr).Port

	h := newHarness(t, nil)
	h.s.d.httpVia = netx.ViaPort
	h.s.mu.Lock()
	h.s.state.st.Core = model.CoreRunning
	h.s.state.settings.MixedPort = proxyPort
	h.s.state.st.MixedPort = proxyPort
	h.s.mu.Unlock()

	c := h.s.fetchClient(true, 5*time.Second)

	// Allowed target through proxy works even though proxyPort is in BlockedLoopbackPorts.
	resp, err := c.Get(target.URL)
	if err != nil {
		t.Fatalf("fetchClient(viaProxy=true) failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "via-ok" {
		t.Fatalf("body = %q, want via-ok", body)
	}

	// Self-port and metadata targets are blocked.
	if _, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", proxyPort)); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected self-port block via proxy, got %v", err)
	}
	if _, err := c.Get("http://169.254.169.254/latest/meta-data/"); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected metadata block via proxy, got %v", err)
	}
}
