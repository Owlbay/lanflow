package app

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"lanflow/internal/ipquality"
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
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	case "pypi.org":
		_, _ = w.Write([]byte(`{"files":[],"name":"six"}`))
	case "aistudio.google.com":
		_, _ = w.Write([]byte("<title>Google AI Studio</title>"))
	case "play.googleapis.com":
		w.WriteHeader(http.StatusNoContent)
	case "captive.apple.com":
		_, _ = w.Write([]byte("<HTML><HEAD><TITLE>Success</TITLE></HEAD><BODY>Success</BODY></HTML>"))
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
		{"403", refuse(http.StatusForbidden), model.UnlockUnknown, "拒绝访问，原因不明"},
		{"429", refuse(http.StatusTooManyRequests), model.UnlockLimited, "请求过于频繁，稍后再试"},
		{"451", refuse(http.StatusUnavailableForLegalReasons), model.UnlockNo, "因法律原因不可用"},
		{"challenge", func(w http.ResponseWriter, _ string) {
			w.Header().Set("Cf-Mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
		}, model.UnlockChallenge, "网站要求人机验证"},
		{"503", refuse(http.StatusServiceUnavailable), model.UnlockUnknown, "服务器错误（HTTP 503）"},
		// The login page of a network, or a gateway.
		{"other page", func(w http.ResponseWriter, _ string) {
			_, _ = w.Write([]byte(`<html><script>onSuccess("OK")</script>Success</html>`))
		}, model.UnlockUnknown, "页面内容不符，可能已改版"},
		{"other JSON", func(w http.ResponseWriter, _ string) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"error":"blocked"}`))
		}, model.UnlockUnknown, "页面内容不符，可能已改版"},
		{"sent elsewhere", func(w http.ResponseWriter, _ string) {
			w.Header().Set("Location", "https://portal.example/login")
			w.WriteHeader(http.StatusFound)
		}, model.UnlockUnknown, "页面内容不符，可能已改版"},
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
		results := runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, func(i int, r model.UnlockResult) {
			mu.Lock()
			arrived[i] = r
			mu.Unlock()
		})
		for i, r := range results {
			note := tc.note
			if r.Service == "Google AI Studio" && tc.status == model.UnlockReachable {
				note = "未登录，不能确认地区是否支持"
			}
			if r.Service != names[i] || r.Status != tc.status || r.Note != note || r.Region != "" || r.Millis <= 0 {
				t.Errorf("%s: %s = %+v", tc.name, names[i], r)
			}
			if !sameResult(arrived[i], r) {
				t.Errorf("%s: %s: callback got %+v", tc.name, names[i], arrived[i])
			}
		}
	}
}

// An intercepting page that answers each service's expected status without
// its marker is not the service.
func TestReachNeedsMarker(t *testing.T) {
	status := map[string]int{"registry-1.docker.io": http.StatusUnauthorized}
	client := siteServer(t, func(w http.ResponseWriter, host, _ string, _ *http.Request) {
		if s := status[host]; s != 0 {
			w.WriteHeader(s)
		}
		_, _ = w.Write([]byte("<html>blocked</html>"))
	})
	for _, r := range runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, nil) {
		wantResult(t, r, model.UnlockUnknown, "", "页面内容不符，可能已改版")
	}
}

func TestReachDockerExportControl(t *testing.T) {
	for body, want := range map[string]model.UnlockResult{
		"Since Docker is a US company, we must comply with US export control regulations.": {Status: model.UnlockNo, Note: "可能受美国出口管制限制"},
		"Docker: blocked": {Status: model.UnlockUnknown, Note: "拒绝访问，原因不明"},
	} {
		client := siteServer(t, func(w http.ResponseWriter, _, _ string, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(body))
		})
		got := runReachChecks(context.Background(), client, checkOf(t, "Docker Hub"), ipquality.IsPublic, nil)[0]
		wantResult(t, got, want.Status, "", want.Note)
	}
}

// AI Studio's redirects are read, not followed. The page about the regions
// is recognized before the site's own host, where it may be.
func TestReachAIStudioRedirect(t *testing.T) {
	reachable := model.UnlockResult{Status: model.UnlockReachable, Note: "未登录，不能确认地区是否支持"}
	restricted := model.UnlockResult{Status: model.UnlockNo, Note: "疑似地区受限"}
	other := model.UnlockResult{Status: model.UnlockUnknown, Note: "页面内容不符，可能已改版"}
	for _, c := range []struct {
		status int
		loc    string
		want   model.UnlockResult
	}{
		{302, "/welcome", reachable},
		{301, "/welcome", reachable},
		{303, "/welcome", reachable},
		{307, "https://aistudio.google.com/welcome", reachable},
		{308, "/welcome", reachable},
		{302, "https://accounts.google.com/ServiceLogin?continue=x", reachable},
		{302, "https://consent.google.com/ml?gl=DE", reachable},
		{302, "https://ai.google.dev/gemini-api/docs/available-regions", restricted},
		{302, "https://aistudio.google.com/docs/available-regions", restricted},
		{302, "/docs/available-regions", restricted},
		{302, "https://www.google.com/sorry/index", model.UnlockResult{Status: model.UnlockChallenge, Note: "网站要求人机验证"}},
		{302, "https://blocked.example/available-regions", other},
		{302, "https://blocked.example/?u=aistudio.google.com", other},
		{302, "http://aistudio.google.com/welcome", other},
	} {
		client := siteServer(t, func(w http.ResponseWriter, host, path string, _ *http.Request) {
			if host != "aistudio.google.com" || path != "/" {
				t.Errorf("followed to %s%s", host, path)
			}
			w.Header().Set("Location", c.loc)
			w.WriteHeader(c.status)
		})
		got := runReachChecks(context.Background(), client, checkOf(t, "Google AI Studio"), ipquality.IsPublic, nil)[0]
		if got.Status != c.want.Status || got.Note != c.want.Note {
			t.Errorf("Location %s = %+v", c.loc, got)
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
	for _, r := range runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, nil) {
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
	short, done := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer done()
	check("timeout", "超时", runServices(short, client, reachChecks, len(reachChecks), ipquality.IsPublic, nil))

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
	check("broken", "连接失败", runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, nil))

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
	check("stopped", "连接失败", runReachChecks(ctx, client, bodies, ipquality.IsPublic, nil))
}
