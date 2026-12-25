package app

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// settle is the verdict on responses that hold none of a service's marks: of
// what they say in general, the most telling. It needs at least one.
func settle(rs ...unlockResp) model.UnlockResult {
	order := []string{model.UnlockChallenge, model.UnlockLimited, model.UnlockUnknown, model.UnlockError, model.UnlockNo}
	best := unmarked(rs[0])
	for _, r := range rs[1:] {
		if v := unmarked(r); slices.Index(order, v.Status) < slices.Index(order, best.Status) {
			best = v
		}
	}
	return best
}

// unmarked is the verdict on one response without a mark of the service.
// Only a refusal on legal grounds makes the service unusable.
func unmarked(r unlockResp) model.UnlockResult {
	unknown := func(note string) model.UnlockResult {
		return model.UnlockResult{Status: model.UnlockUnknown, Note: note}
	}
	switch {
	case errors.Is(r.Err, errRedirects):
		return unknown(i18n.T("反复跳转"))
	case r.Err != nil:
		return failed(r.Err)
	case challenged(r):
		return model.UnlockResult{Status: model.UnlockChallenge, Note: i18n.T("网站要求人机验证")}
	case r.Status == http.StatusTooManyRequests:
		return model.UnlockResult{Status: model.UnlockLimited, Note: i18n.T("请求过于频繁，稍后再试")}
	case r.Status == http.StatusUnavailableForLegalReasons:
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("因法律原因不可用")}
	case r.Status == http.StatusForbidden:
		return unknown(i18n.T("拒绝访问，原因不明"))
	case serverFailed(r):
		return unknown(i18n.Tf("服务器错误（HTTP %d）", r.Status))
	case r.BodyErr != nil:
		return failed(r.BodyErr)
	case r.Truncated:
		return unknown(i18n.T("页面过长，没有读到判断依据"))
	}
	return unknown(i18n.T("页面内容不符，可能已改版"))
}

// requestEvidence is what each request of ck got, given the responses and the
// verdict on them. A single request says what the verdict does.
func requestEvidence(ck unlockCheck, rs []unlockResp, res model.UnlockResult, public func(netip.Addr) bool) []model.UnlockEvidence {
	out := make([]model.UnlockEvidence, len(rs))
	for i, r := range rs {
		req, v := ck.Reqs[i], res
		e := model.UnlockEvidence{Kind: req.Kind, Host: parseURL(req.URL).Hostname(), HTTP: r.Status, Millis: r.Millis, Retried: r.Prev != nil}
		switch {
		case req.Kind == model.EvidenceExit:
			e.IP, e.Colo = traceExit(r, public)
			e.Country = geo.Alpha2(traceLoc(r))
			v = exitSays(r, e.IP)
		case len(rs) > 1:
			var marked bool
			if v, marked = req.Says(r); !marked {
				v = unmarked(r)
			}
		}
		e.Status, e.Note = v.Status, v.Note
		out[i] = e
	}
	return out
}

// exitSays is what the trace r says beside where the visitor is, ip being
// the address found in it.
func exitSays(r unlockResp, ip string) model.UnlockResult {
	switch {
	case ip != "":
		return model.UnlockResult{} // an observation
	case r.Err != nil || r.Status != http.StatusOK || r.BodyErr != nil:
		return unmarked(r)
	}
	return model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("没有给出出口地址")}
}

// failed is the verdict when a request, or reading its response, failed.
func failed(err error) model.UnlockResult {
	note := i18n.T("连接失败")
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		note = i18n.T("超时")
	}
	return model.UnlockResult{Status: model.UnlockError, Note: note}
}

// challenged reports whether r is a check that only a person passes:
// Cloudflare's, or the page Google sends unusual traffic to. The words of
// the latter count with its status only: the scripts of good pages have
// them, too.
func challenged(r unlockResp) bool {
	return r.Err == nil && (r.Header.Get("Cf-Mitigated") == "challenge" ||
		googleSorry(r.final()) || googleSorry(r.location()) ||
		r.Status == http.StatusTooManyRequests && (strings.Contains(r.Body, "captcha-form") || strings.Contains(r.Body, "unusual traffic")))
}

func googleSorry(u *url.URL) bool {
	return strings.Contains("."+u.Hostname(), ".google.") && strings.HasPrefix(u.Path, "/sorry/")
}

// onConsent reports whether u is the cookie notice Google puts before its
// sites in the EU.
func onConsent(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	return host == "consent.youtube.com" || strings.HasPrefix(host, "consent.google.")
}

// consentRegion is the country in the address of that notice.
func consentRegion(u *url.URL) string {
	if gl := u.Query().Get("gl"); len(gl) == 2 {
		return gl
	}
	return ""
}

// atConsent is the verdict when r ended at that notice; ok reports whether
// it did.
func atConsent(r unlockResp) (res model.UnlockResult, ok bool) {
	at := r.final()
	return model.UnlockResult{Status: model.UnlockUnknown, Region: consentRegion(at), Note: i18n.T("停在 Cookie 同意页，没看到网站内容")},
		r.Err == nil && r.Status == http.StatusOK && onConsent(at)
}

// serverFailed reports whether the server failed to answer (5xx), which may
// pass.
func serverFailed(r unlockResp) bool { return r.Err == nil && r.Status/100 == 5 }

// final is the address r came from, after the redirects that were followed.
func (r unlockResp) final() *url.URL { return parseURL(r.FinalURL) }

// location is where r redirects to, the empty URL when it does not.
func (r unlockResp) location() *url.URL {
	loc := r.Header.Get("Location")
	if r.Status/100 != 3 || loc == "" {
		return &url.URL{}
	}
	to, err := r.final().Parse(loc)
	if err != nil {
		return &url.URL{}
	}
	return to
}

func parseURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		return &url.URL{}
	}
	return u
}

// onDomain reports whether u is at domain or below it.
func onDomain(u *url.URL, domain string) bool {
	host := strings.ToLower(u.Hostname())
	return host == domain || strings.HasSuffix(host, "."+domain)
}
