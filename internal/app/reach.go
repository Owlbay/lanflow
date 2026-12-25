package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// 更多服务: can an exit reach the developer and system services below? Only
// that is judged: no region is read and nothing is inferred about what an
// account may do. No request logs in, follows a redirect or is retried, and
// every verdict rests on a marker in the body or the headers as well as on
// the status, so that a block page does not count as the site. What has no
// marker is left to settle (unlock_common.go).

// reachParallel is how many services are asked at once, beside the
// unlockParallel of the other table.
const reachParallel = 4

var reAppleSuccess = regexp.MustCompile(`(?is)<title>\s*success\s*</title>.*<body>\s*success\s*</body>`)

// reachChecks is the service table, in display order. Each service makes
// one request.
var reachChecks = []unlockCheck{
	reachCheck("GitHub",
		unlockReq{Kind: model.EvidenceWeb, Method: http.MethodHead, URL: "https://github.com/robots.txt"},
		http.StatusOK,
		// HEAD has no body: the headers GitHub's own front end sets.
		func(r unlockResp) bool {
			return r.Header.Get("X-GitHub-Request-Id") != "" || strings.EqualFold(r.Header.Get("Server"), "GitHub.com")
		}),
	reachCheck("GitHub Copilot",
		unlockReq{Kind: model.EvidenceAPI, URL: "https://api.githubcopilot.com/_ping"},
		http.StatusOK,
		func(r unlockResp) bool { return strings.TrimSpace(r.Body) == "OK" }),
	{
		Name:  "Docker Hub",
		Reqs:  []unlockReq{{Kind: model.EvidenceAPI, URL: "https://registry-1.docker.io/v2/", NoRedirect: true}},
		Judge: judgeDockerHub,
	},
	reachCheck("npm",
		unlockReq{Kind: model.EvidenceAPI, URL: "https://registry.npmjs.org/-/ping"},
		http.StatusOK,
		func(r unlockResp) bool {
			var obj map[string]any
			return strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") &&
				json.Unmarshal([]byte(r.Body), &obj) == nil && obj != nil && len(obj) == 0
		}),
	reachCheck("PyPI",
		unlockReq{Kind: model.EvidenceAPI, URL: "https://pypi.org/simple/six/", Headers: map[string]string{"Accept": "application/vnd.pypi.simple.v1+json"}},
		http.StatusOK,
		func(r unlockResp) bool {
			var project struct {
				Name string `json:"name"`
			}
			return json.Unmarshal([]byte(r.Body), &project) == nil && project.Name == "six"
		}),
	{
		Name:  "Google AI Studio",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://aistudio.google.com/", NoRedirect: true}},
		Judge: judgeAIStudio,
	},
	reachCheck("Google 接口",
		unlockReq{Kind: model.EvidenceAPI, URL: "https://play.googleapis.com/generate_204"},
		http.StatusNoContent,
		func(r unlockResp) bool { return r.Body == "" }),
	reachCheck("Apple 联网检查",
		unlockReq{Kind: model.EvidenceWeb, URL: "https://captive.apple.com/hotspot-detect.html"},
		http.StatusOK,
		func(r unlockResp) bool { return reAppleSuccess.MatchString(r.Body) }),
}

// reachCheck is a service that is reachable when it answers status and
// marked recognizes the answer as its own.
func reachCheck(name string, req unlockReq, status int, marked func(unlockResp) bool) unlockCheck {
	req.NoRedirect = true
	return unlockCheck{
		Name: name,
		Reqs: []unlockReq{req},
		Judge: func(rs []unlockResp) model.UnlockResult {
			if r := rs[0]; r.Err == nil && r.Status == status && marked(r) {
				return model.UnlockResult{Status: model.UnlockReachable}
			}
			return settle(rs[0])
		},
	}
}

func judgeDockerHub(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	switch {
	case r.Err != nil:
	// The registry asks for a token first.
	case r.Status == http.StatusUnauthorized && strings.Contains(r.Header.Get("WWW-Authenticate"), `realm="https://auth.docker.io/`):
		return model.UnlockResult{Status: model.UnlockReachable}
	case r.Status == http.StatusForbidden && strings.Contains(strings.ToLower(r.Body), "docker") && strings.Contains(strings.ToLower(r.Body), "export control"):
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("可能受美国出口管制限制")}
	}
	return settle(r)
}

func judgeAIStudio(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	to := r.location()
	const host = "aistudio.google.com"
	switch {
	case r.Err != nil || challenged(r):
	// First: the page about the regions can be on the site's own host.
	case strings.Contains(to.Path, "available-regions") && (onDomain(to, "google.com") || onDomain(to, "google.dev")):
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("疑似地区受限")}
	case to.Scheme == "https" && (to.Host == host || to.Host == "accounts.google.com" || onConsent(to)),
		r.Status == http.StatusOK && strings.Contains(r.Body, "AI Studio"):
		return model.UnlockResult{Status: model.UnlockReachable, Note: i18n.T("未登录，不能确认地区是否支持")}
	}
	return settle(r)
}

// runReachChecks is runServices for reachChecks.
func runReachChecks(ctx context.Context, client *http.Client, checks []unlockCheck, public func(netip.Addr) bool, onResult func(i int, r model.UnlockResult)) []model.UnlockResult {
	return runServices(ctx, client, checks, reachParallel, public, onResult)
}
