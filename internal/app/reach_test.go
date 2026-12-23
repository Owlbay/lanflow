package app

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
)

// reachSite answers as each of the services does when it can be reached.
func reachSite(w http.ResponseWriter, host string) {
	switch host {
	case "github.com":
		w.Header().Set("X-GitHub-Request-Id", "A1B2")
	case "api.githubcopilot.com":
		_, _ = w.Write([]byte("OK\n"))
	case "registry-1.docker.io":
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`)
		w.WriteHeader(http.StatusUnauthorized)
	case "registry.npmjs.org":
		_, _ = w.Write([]byte(`{}`))
	case "pypi.org":
		_, _ = w.Write([]byte(`{"files":[],"name":"six"}`))
	case "aistudio.google.com":
		_, _ = w.Write([]byte("<title>Google AI Studio</title>"))
	case "play.googleapis.com":
		w.WriteHeader(http.StatusNoContent)
	case "captive.apple.com":
		_, _ = w.Write([]byte("<HTML><BODY>Success</BODY></HTML>"))
	}
}

func TestReachJudges(t *testing.T) {
	names := []string{"GitHub", "GitHub Copilot", "Docker Hub", "npm", "PyPI", "Google AI Studio", "Google 接口", "Apple 联网检查"}
	if len(reachChecks) != len(names) {
		t.Fatalf("%d checks, want %d", len(reachChecks), len(names))
	}
	refuse := func(status int) func(http.ResponseWriter, string) {
		return func(w http.ResponseWriter, _ string) { w.WriteHeader(status) }
	}
	cases := []struct {
		name         string
		site         func(http.ResponseWriter, string)
		status, note string
	}{
		{"reachable", reachSite, model.UnlockReachable, ""},
		{"403", refuse(http.StatusForbidden), model.UnlockNo, "拒绝访问，原因不明"},
		{"429", refuse(http.StatusTooManyRequests), model.UnlockNo, "限流"},
		{"451", refuse(http.StatusUnavailableForLegalReasons), model.UnlockNo, "因法律原因不可用"},
		{"challenge", func(w http.ResponseWriter, _ string) {
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
		}, model.UnlockChallenge, "需要验证"},
		{"500", refuse(http.StatusInternalServerError), model.UnlockNo, "HTTP 500"},
	}
	for _, tc := range cases {
		client := siteServer(t, func(w http.ResponseWriter, host, _ string, r *http.Request) {
			if ua := r.UserAgent(); ua != "Lanflow/0.1 unlock-check" {
				t.Errorf("%s: User-Agent %q", host, ua)
			}
			tc.site(w, host)
		})
		var mu sync.Mutex
		arrived := map[int]model.UnlockResult{}
		results := runReachChecks(context.Background(), client, reachChecks, func(i int, r model.UnlockResult) {
			mu.Lock()
			arrived[i] = r
			mu.Unlock()
		})
		for i, r := range results {
			if r.Service != names[i] || r.Status != tc.status || r.Note != tc.note || r.Region != "" || r.Millis <= 0 {
				t.Errorf("%s: %s = %+v", tc.name, names[i], r)
			}
			if arrived[i] != r {
				t.Errorf("%s: %s: callback got %+v", tc.name, names[i], arrived[i])
			}
		}
	}
}

// An intercepting page that answers each service's expected status without
// its marker is not the service.
func TestReachNeedsMarker(t *testing.T) {
	status := map[string]int{"registry-1.docker.io": http.StatusUnauthorized, "play.googleapis.com": http.StatusOK}
	client := siteServer(t, func(w http.ResponseWriter, host, _ string, _ *http.Request) {
		if s := status[host]; s != 0 {
			w.WriteHeader(s)
		}
		_, _ = w.Write([]byte("<html>blocked</html>"))
	})
	for _, r := range runReachChecks(context.Background(), client, reachChecks, nil) {
		want := "响应内容不符"
		if r.Service == "Google 接口" {
			want = "HTTP 200"
		}
		if r.Status != model.UnlockNo || r.Note != want {
			t.Errorf("%s = %+v", r.Service, r)
		}
	}
}

// AI Studio's redirects are read, not followed.
func TestReachAIStudioRedirect(t *testing.T) {
	for loc, want := range map[string]model.UnlockResult{
		"/welcome":                            {Status: model.UnlockReachable},
		"https://aistudio.google.com/welcome": {Status: model.UnlockReachable},
		"https://ai.google.dev/gemini-api/docs/available-regions": {Status: model.UnlockNo, Note: "疑似地区受限"},
		"https://blocked.example/":                                {Status: model.UnlockNo, Note: "HTTP 302"},
	} {
		client := siteServer(t, func(w http.ResponseWriter, host, path string, _ *http.Request) {
			if host != "aistudio.google.com" || path != "/" {
				t.Errorf("followed to %s%s", host, path)
			}
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusFound)
		})
		got := runReachChecks(context.Background(), client, reachChecks[5:6], nil)[0]
		if got.Status != want.Status || got.Note != want.Note {
			t.Errorf("Location %s = %+v", loc, got)
		}
	}
}

func TestReachParallelAndUnreachable(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if d, ok := r.Context().Deadline(); !ok || time.Until(d) > unlockTimeout {
			t.Errorf("%s: no %s deadline", r.URL.Host, unlockTimeout)
		}
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return nil, context.DeadlineExceeded
	})}
	for _, r := range runReachChecks(context.Background(), client, reachChecks, nil) {
		if r.Status != model.UnlockError || r.Note != "超时" {
			t.Errorf("%s = %+v", r.Service, r)
		}
	}
	if most != reachParallel {
		t.Errorf("%d requests at once, want %d", most, reachParallel)
	}
}

// An answer whose body does not arrive in full failed; it is not another
// site's page. What the status and the headers alone decide stands.
func TestReachBodyCutOff(t *testing.T) {
	decided := map[string]bool{"GitHub": true, "Docker Hub": true, "Google 接口": true}
	hang := func(started chan<- struct{}) func(http.ResponseWriter, string, string, *http.Request) {
		return func(w http.ResponseWriter, host, _ string, r *http.Request) {
			switch host {
			case "github.com", "registry-1.docker.io", "play.googleapis.com":
				reachSite(w, host)
				return
			}
			w.WriteHeader(http.StatusOK)
			_ = http.NewResponseController(w).Flush()
			if started != nil {
				started <- struct{}{}
			}
			<-r.Context().Done()
		}
	}
	check := func(how, note string, results []model.UnlockResult) {
		t.Helper()
		for _, r := range results {
			want := model.UnlockResult{Status: model.UnlockError, Note: note}
			if decided[r.Service] {
				want = model.UnlockResult{Status: model.UnlockReachable}
			}
			if r.Status != want.Status || r.Note != want.Note {
				t.Errorf("%s: %s = %+v", how, r.Service, r)
			}
		}
	}

	client := siteServer(t, hang(nil))
	client.Timeout = 200 * time.Millisecond
	check("timeout", "超时", runReachChecks(context.Background(), client, reachChecks, nil))

	// The connection breaks in the middle of the body.
	client = siteServer(t, func(w http.ResponseWriter, host, _ string, _ *http.Request) {
		switch host {
		case "github.com", "registry-1.docker.io", "play.googleapis.com":
			reachSite(w, host)
			return
		}
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("<html>"))
	})
	check("broken", "连接失败", runReachChecks(context.Background(), client, reachChecks, nil))

	// Stopped while the bodies are being read.
	var bodies []unlockCheck
	for _, ck := range reachChecks {
		if !decided[ck.Name] {
			bodies = append(bodies, ck)
		}
	}
	bodies = bodies[:reachParallel]
	started := make(chan struct{}, len(bodies))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client = siteServer(t, hang(started))
	go func() {
		for range bodies {
			<-started
		}
		time.Sleep(50 * time.Millisecond) // the headers reach the client
		cancel()
	}()
	check("stopped", "连接失败", runReachChecks(ctx, client, bodies, nil))
}
