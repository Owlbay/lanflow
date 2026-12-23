package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// 更多服务: can an exit reach the developer and system services below? Only
// that is judged: no region is read and nothing is inferred about what an
// account may do. No request logs in or follows a redirect, and every
// verdict rests on a marker in the body or the headers as well as on the
// status, so that a block page does not count as the site.

// reachParallel is how many services are asked at once.
const reachParallel = 4

const aiStudioURL = "https://aistudio.google.com/"

// reachChecks is the service table, in display order. Each service makes
// one request.
var reachChecks = []unlockCheck{
	reachCheck("GitHub",
		unlockReq{Method: http.MethodHead, URL: "https://github.com/robots.txt"},
		http.StatusOK,
		// HEAD has no body: the headers GitHub's own front end sets.
		func(r unlockResp) bool {
			return r.Header.Get("X-GitHub-Request-Id") != "" || strings.EqualFold(r.Header.Get("Server"), "GitHub.com")
		}),
	reachCheck("GitHub Copilot",
		unlockReq{URL: "https://api.githubcopilot.com/_ping"},
		http.StatusOK,
		func(r unlockResp) bool { return strings.TrimSpace(r.Body) == "OK" }),
	reachCheck("Docker Hub",
		unlockReq{URL: "https://registry-1.docker.io/v2/"},
		http.StatusUnauthorized, // the registry asks for a token first
		func(r unlockResp) bool {
			h := r.Header.Get("WWW-Authenticate")
			return strings.Contains(h, `realm="https://auth.docker.io/`)
		}),
	reachCheck("npm",
		unlockReq{URL: "https://registry.npmjs.org/-/ping"},
		http.StatusOK,
		func(r unlockResp) bool {
			var obj map[string]any
			return json.Unmarshal([]byte(r.Body), &obj) == nil && obj != nil
		}),
	reachCheck("PyPI",
		unlockReq{URL: "https://pypi.org/simple/six/", Headers: map[string]string{"Accept": "application/vnd.pypi.simple.v1+json"}},
		http.StatusOK,
		func(r unlockResp) bool {
			var project struct {
				Name string `json:"name"`
			}
			return json.Unmarshal([]byte(r.Body), &project) == nil && project.Name == "six"
		}),
	{
		Name: "Google AI Studio",
		Reqs: []unlockReq{{URL: aiStudioURL, NoRedirect: true}},
		Judge: func(rs []unlockResp) model.UnlockResult {
			r := rs[0]
			if res, done := reachRefused(r); done {
				return res
			}
			loc := r.Header.Get("Location")
			switch {
			case strings.Contains(loc, "available-regions"):
				return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("疑似地区受限")}
			case r.Status == http.StatusOK && strings.Contains(r.Body, "AI Studio"):
				return model.UnlockResult{Status: model.UnlockReachable}
			case r.Status == http.StatusFound && sameHost(aiStudioURL, loc):
				return model.UnlockResult{Status: model.UnlockReachable}
			}
			return reachUnexpected(r, http.StatusOK)
		},
	},
	reachCheck("Google 接口",
		unlockReq{URL: "https://play.googleapis.com/generate_204"},
		http.StatusNoContent,
		func(r unlockResp) bool { return r.Body == "" }),
	reachCheck("Apple 联网检查",
		unlockReq{URL: "https://captive.apple.com/hotspot-detect.html"},
		http.StatusOK,
		func(r unlockResp) bool { return strings.Contains(r.Body, "Success") }),
}

// reachCheck is a service that is reachable when it answers status and
// marked recognizes the answer as its own.
func reachCheck(name string, req unlockReq, status int, marked func(unlockResp) bool) unlockCheck {
	req.NoRedirect = true
	return unlockCheck{
		Name: name,
		Reqs: []unlockReq{req},
		Judge: func(rs []unlockResp) model.UnlockResult {
			if res, done := reachRefused(rs[0]); done {
				return res
			}
			if rs[0].Status == status && marked(rs[0]) {
				return model.UnlockResult{Status: model.UnlockReachable}
			}
			return reachUnexpected(rs[0], status)
		},
	}
}

// reachRefused is the verdict for a failed request and for the refusals
// that read the same from every service; done is false for other answers.
func reachRefused(r unlockResp) (res model.UnlockResult, done bool) {
	switch {
	case r.Err != nil:
		return reachErr(r.Err), true
	case r.Header.Get("Cf-Mitigated") == "challenge":
		return model.UnlockResult{Status: model.UnlockChallenge, Note: i18n.T("需要验证")}, true
	case r.Status == http.StatusUnavailableForLegalReasons:
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("因法律原因不可用")}, true
	case r.Status == http.StatusForbidden:
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("拒绝访问，原因不明")}, true
	case r.Status == http.StatusTooManyRequests:
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("限流")}, true
	}
	return model.UnlockResult{}, false
}

// reachErr is unlockErr that also knows a client's Timeout by its type: when
// that ends a read, the text may only say that the request was canceled.
func reachErr(err error) model.UnlockResult {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		err = context.DeadlineExceeded
	}
	return unlockErr(err)
}

// reachUnexpected is the verdict for an answer that is not the service's:
// the wrong status, or the right one without the marker. A marker missing
// from a body that broke off says nothing: the request failed.
func reachUnexpected(r unlockResp, want int) model.UnlockResult {
	if r.Status == want {
		if r.BodyErr != nil {
			return reachErr(r.BodyErr)
		}
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("响应内容不符")}
	}
	return model.UnlockResult{Status: model.UnlockNo, Note: i18n.Tf("HTTP %d", r.Status)}
}

// sameHost reports whether the Location loc of a response to from stays on
// the same HTTPS host.
func sameHost(from, loc string) bool {
	base, err := url.Parse(from)
	if err != nil || loc == "" {
		return false
	}
	to, err := base.Parse(loc)
	return err == nil && to.Scheme == "https" && to.Host == base.Host
}

// runReachChecks runs checks through client, at most reachParallel at a
// time, and returns the verdicts in table order; onResult, when set, is
// called as each lands (from several goroutines). Cookies the client may
// hold are not sent.
func runReachChecks(ctx context.Context, client *http.Client, checks []unlockCheck, onResult func(i int, r model.UnlockResult)) []model.UnlockResult {
	anonymous := *client
	anonymous.Jar = nil
	out := make([]model.UnlockResult, len(checks))
	slots := make(chan struct{}, reachParallel)
	var wg sync.WaitGroup
	for i, ck := range checks {
		slots <- struct{}{}
		wg.Add(1)
		go func(i int, ck unlockCheck) {
			defer wg.Done()
			defer func() { <-slots }()
			start := time.Now()
			cctx, cancel := context.WithTimeout(ctx, unlockTimeout)
			defer cancel()
			rs := make([]unlockResp, len(ck.Reqs))
			for j, r := range ck.Reqs {
				rs[j] = doUnlockReq(cctx, &anonymous, r)
			}
			res := ck.Judge(rs)
			res.Service = ck.Name
			res.Millis = max(1, int(time.Since(start)/time.Millisecond))
			out[i] = res
			if onResult != nil {
				onResult(i, res)
			}
		}(i, ck)
	}
	wg.Wait()
	return out
}
