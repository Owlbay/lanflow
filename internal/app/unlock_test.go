package app

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"lanflow/internal/geo"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

// hostRT sends every request to the test server, keeping the original
// host and path in the request so the handler can play the real sites. It
// logs why a request failed, which the verdict does not say.
type hostRT struct {
	t      *testing.T
	target string
	base   http.RoundTripper
}

func (r hostRT) RoundTrip(req *http.Request) (*http.Response, error) {
	u, err := url.Parse(r.target)
	if err != nil {
		return nil, err
	}
	req2 := req.Clone(req.Context())
	req2.Header.Set("X-Orig-Host", req.URL.Host)
	req2.URL.Scheme, req2.URL.Host = u.Scheme, u.Host
	resp, err := r.base.RoundTrip(req2)
	if err != nil {
		r.t.Logf("%s %s: %v", req.Method, req.URL, err)
	}
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// siteServer plays the sites: handler gets the original host and path.
// The client has the server's own transport, not http.DefaultTransport: any
// httptest.Server that closes, such as that of a parallel test, closes the
// idle connections of the latter. A connection counts as idle a moment before
// the response without a body that came over it is handed out, so a request
// under way could fail with "http: CloseIdleConnections called".
func siteServer(t *testing.T, handler func(w http.ResponseWriter, host, path string, r *http.Request)) *http.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, r.Header.Get("X-Orig-Host"), r.URL.Path, r)
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Transport: hostRT{t: t, target: srv.URL, base: srv.Client().Transport}, Timeout: 5 * time.Second}
}

// ---- the sites ----

// page is one answer; broken ends the connection before the body is
// complete.
type page struct {
	status int // 0 = 200
	head   http.Header
	body   string
	broken bool
}

// pages are answers by host and path; anything else is a 404.
type pages map[string]page

func (p pages) serve(w http.ResponseWriter, host, path string, _ *http.Request) {
	a, ok := p[host+path]
	if !ok {
		a.status = http.StatusNotFound
	}
	a.write(w)
}

func (a page) write(w http.ResponseWriter) {
	for k, v := range a.head {
		w.Header()[http.CanonicalHeaderKey(k)] = v
	}
	if a.broken {
		w.Header().Set("Content-Length", strconv.Itoa(len(a.body)+100))
	}
	if a.status != 0 {
		w.WriteHeader(a.status)
	}
	_, _ = io.WriteString(w, a.body)
}

// with is p with the answers of o in place of its own.
func (p pages) with(o pages) pages {
	out := pages{}
	for _, m := range []pages{p, o} {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func body(s string) page { return page{body: s} }
func to(loc string) page {
	return page{status: http.StatusFound, head: http.Header{"Location": {loc}}}
}
func pad(n int) string { return strings.Repeat("<i></i>\n", n/8) }

// The addresses asked.
const (
	openaiAPI    = "api.openai.com/v1/models"
	chatgptWeb   = "chatgpt.com/"
	chatgptTrace = "chatgpt.com/cdn-cgi/trace"
	chatgptApp   = "ios.chat.openai.com/"
	claudeAPI    = "api.anthropic.com/v1/models"
	claudeWeb    = "claude.ai/"
	claudeTrace  = "claude.ai/cdn-cgi/trace"
	geminiWeb    = "gemini.google.com/"
	netflix1     = "www.netflix.com/title/" + netflixLicensed1
	netflix2     = "www.netflix.com/title/" + netflixLicensed2
	netflix3     = "www.netflix.com/title/" + netflixOriginal
	youtubeWeb   = "www.youtube.com/premium"
	disneyWeb    = "www.disneyplus.com/"
	tiktokWeb    = "www.tiktok.com/explore"
	spotifyAPI   = "spclient.wg.spotify.com/signup/public/v1/account"
	googleWeb    = "www.google.com/search"
	bingWeb      = "www.bing.com/"
)

// The pages have the shape of the real ones, shortened, with what decides
// about where it is found there.

func geminiPageOf(region, flag string) page {
	mark := ""
	if region != "" {
		mark = `"",2,1,200,"` + region + `",null,null,"1"`
	}
	return body(`<html><script>window.WIZ_global_data = {` + flag + `"cfb2h":"boq_gemini-web-uiserver_20260101.00_p0"};` + pad(830<<10) + mark + `</script></html>`)
}

func netflixPage(available, country, head, middle string) page {
	s := `<html><head><title>Title</title>` + head + `</head>` + pad(340<<10) + middle + pad(330<<10)
	if country != "" {
		s += `"requestCountry":{"supportedLocales":["en","ja"],"id":"` + country + `","countryName":"X"}`
	}
	if available != "" {
		s += pad(40<<10) + `"metaData":{"isIndexable":true,"isAvailable":` + available + `,"isOriginal":false},"isAvailable":true`
	}
	return body(s + `</html>`)
}

func youtubePage(region, end string) page {
	return body(`<html><script>{"INNERTUBE_CONTEXT_GL":"` + region + `","description":"ad-free","premiumText":"/month"}` + pad(880<<10) +
		`<title>YouTube Premium</title>var ytInitialData = {"components":["premiumPurchaseButtonRenderer","lpOfferCardViewModel"],` + end + `}</script></html>`)
}

func disneyPage(location string) string {
	return `<html><head><title data-next-head="">Disney+ | Stream Movies | U.S. Site</title></head>` + pad(4<<10) +
		`<script>window.langRegionRedirectProps = {"availableLocales":["en-us"],"countriesConfig":{` +
		`"AF":{"group":"APAC"},"JP":{"group":"JAPAN","marketing":{"name":"Japan & more","lang":"ja-jp"},"featureConfig":{}}` + strings.Repeat(" ", 24<<10) +
		`},"urlLanguage":"en","urlRegion":"us","location":"` + location + `","pathname":"/"};</script>` + pad(100<<10)
}

func tiktokPage(region string) page {
	return body(`<html><title>TikTok - Make Your Day</title><script>{"mssdk":{"region":"ttp2"},"store":{"region":"SG"}}</script>` + pad(110<<10) +
		`<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__">{"__DEFAULT_SCOPE__":{"webapp.app-context":{"language":"en","region":"` + region + `","appId":1}}}</script></html>`)
}

func spotifyPage(fields string) page {
	return body(`{` + fields + `"can_accept_licenses_in_one_step":false}`)
}

func bingPage(object string) page {
	return body(`<html><title>Search - Microsoft Bing</title>` + pad(120<<10) + `<script>window._G={` + object + `RTL:false};</script></html>`)
}

func apiErr(status int, typ, code string) page {
	return page{status: status, body: `{"type":"error","error":{"type":"` + typ + `","message":"m","code":"` + code + `"}}`}
}

var (
	challengePage = page{status: http.StatusForbidden, head: http.Header{"Cf-Mitigated": {"challenge"}}, body: "<html><head><title>Just a moment...</title>"}
	claudeRefusal = apiErr(http.StatusForbidden, "forbidden", "")
	// The scripts of a good page know the way to the human check.
	googleShellPage = body(`<html lang="en"><head><title>Google Search</title><meta content="0;url=/httpservice/retry/enablejs?sei=x" http-equiv="refresh">` +
		`<script>var a="/sorry/index",b="captcha-form";</script>` + pad(90<<10))
)

func trace(loc string) page { return body("ip=192.0.2.1\nloc=" + loc + "\ncolo=NRT\n") }

// openSites is an exit in Japan that every service accepts.
var openSites = pages{
	openaiAPI:    {status: http.StatusUnauthorized, body: `{"error":{"message":"Missing bearer","type":"invalid_request_error","param":null,"code":null}}`},
	chatgptWeb:   body(`<html><head><title>ChatGPT</title></head>` + pad(100<<10)),
	chatgptTrace: trace("JP"),
	chatgptApp:   {status: http.StatusForbidden, body: `{"cf_details":"Request is not allowed. Please try again later.", "type":"dc"}`},
	claudeAPI:    apiErr(http.StatusUnauthorized, "authentication_error", ""),
	claudeWeb:    challengePage,
	claudeTrace:  trace("JP"),
	geminiWeb:    geminiPageOf("JPN", ""),
	netflix1:     netflixPage("true", "JP", "", ""),
	netflix2:     netflixPage("true", "JP", "", ""),
	netflix3:     netflixPage("true", "JP", "", ""),
	youtubeWeb:   youtubePage("JP", `"primaryButton":{"premiumPurchaseButtonRenderer":{"key":"x"}}`),
	disneyWeb:    {head: http.Header{"Physical-Location": {"JP"}, "Region": {"us"}}, body: disneyPage("US")},
	tiktokWeb:    tiktokPage("JP"),
	spotifyAPI:   spotifyPage(`"status":1,"country":"JP","is_country_launched":true,`),
	googleWeb:    googleShellPage,
	bingWeb:      bingPage(`Region:"US",Lang:"en-US",ST:(typeof si_ST!=='undefined'?si_ST:new Date),RevIpCC:"jp",`),
}

func checkOf(t *testing.T, name string) []unlockCheck {
	t.Helper()
	for _, ck := range append(append([]unlockCheck(nil), unlockChecks...), reachChecks...) {
		if ck.Name == name {
			return []unlockCheck{ck}
		}
	}
	t.Fatalf("no service %q", name)
	return nil
}

// pageKey is r's key in pages.
func pageKey(r unlockReq) string {
	u := parseURL(r.URL)
	return u.Host + u.Path
}

func wantResult(t *testing.T, got model.UnlockResult, status, region, note string) {
	t.Helper()
	if got.Status != status || got.Region != region || got.Note != note {
		t.Errorf("%s = %s %q %q, want %s %q %q", got.Service, got.Status, got.Region, got.Note, status, region, note)
	}
}

// sameResult reports whether a and b are equal, evidence included.
func sameResult(a, b model.UnlockResult) bool {
	return a.Service == b.Service && a.Status == b.Status && a.Region == b.Region && a.Note == b.Note &&
		a.Millis == b.Millis && slices.Equal(a.Evidence, b.Evidence)
}

// ---- the judges ----

func TestUnlockJudges(t *testing.T) {
	const (
		yes, no, partial   = model.UnlockYes, model.UnlockNo, model.UnlockPartial
		challenge, limited = model.UnlockChallenge, model.UnlockLimited
		unknown, failure   = model.UnlockUnknown, model.UnlockError
		reachable          = model.UnlockReachable

		human      = "网站要求人机验证"
		tooMany    = "请求过于频繁，稍后再试"
		refused    = "拒绝访问，原因不明"
		unexpected = "页面内容不符，可能已改版"
		noRegion   = "所在地区不支持"
		notOpen    = "所在地区尚未开通"
		webRefuses = "接口可用，网页拒绝访问（HTTP 403）"
		webRegion  = "接口可用，但网页出口的地区不受支持"
		apiRegion  = "网页能打开，但接口提示所在地区不支持"
		unasked    = "网页对检测程序要求人机验证，未确认能否打开"
		licensed   = "可看授权片，不只是自制剧"
		incomplete = "只有部分影片有结果，不足以下结论"
		consent    = "停在 Cookie 同意页，没看到网站内容"
	)
	status := func(code int) page { return page{status: code, body: "<html>no</html>"} }
	unplayable := netflixPage("false", "JP", "", "")
	unlaunched := page{head: http.Header{"Physical-Location": {"AF"}}, body: disneyPage("AF")}
	openaiRefusal := apiErr(403, "request_forbidden", "unsupported_country_region_territory")
	claudeHome := body("<title>Claude</title>")
	cutOff := page{broken: true}

	for _, c := range []struct {
		service, name        string
		site                 pages
		status, region, note string
	}{
		{"ChatGPT", "usable", nil, yes, "JP", ""},
		{"ChatGPT", "unsupported", pages{openaiAPI: openaiRefusal, chatgptWeb: status(403)}, no, "JP", noRegion},
		{"ChatGPT", "unsupported, website asks", pages{openaiAPI: openaiRefusal, chatgptWeb: challengePage}, no, "JP", noRegion},
		{"ChatGPT", "unsupported, website opens there", pages{openaiAPI: openaiRefusal, chatgptTrace: trace("HK")}, no, "HK", noRegion},
		{"ChatGPT", "unsupported, website's region unknown", pages{openaiAPI: openaiRefusal, chatgptTrace: status(403)}, no, "", noRegion},
		{"ChatGPT", "unsupported, website's region XX", pages{openaiAPI: openaiRefusal, chatgptTrace: trace("XX")}, no, "", noRegion},
		{"ChatGPT", "unsupported, website through Tor", pages{openaiAPI: openaiRefusal, chatgptTrace: trace("T1")}, no, "", noRegion},
		{"ChatGPT", "only the website, elsewhere", pages{openaiAPI: openaiRefusal}, partial, "JP", apiRegion},
		{"ChatGPT", "only the API, website elsewhere", pages{chatgptTrace: trace("HK")}, partial, "HK", webRegion},
		{"ChatGPT", "only the API", pages{chatgptWeb: status(403)}, partial, "JP", webRefuses},
		{"ChatGPT", "not the app", pages{chatgptApp: {status: 403, body: `{"cf_details":"You may be connected to a disallowed ISP. If you are using VPN, try disabling it.","type":"isp"}`}}, yes, "JP", "手机 App 可能拒绝这个 IP"},
		{"ChatGPT", "website asks", pages{chatgptWeb: challengePage}, challenge, "JP", human},
		{"ChatGPT", "website 429", pages{chatgptWeb: status(429)}, limited, "JP", tooMany},
		{"ChatGPT", "website 503", pages{chatgptWeb: status(503)}, unknown, "JP", "服务器错误（HTTP 503）"},
		{"ChatGPT", "website of another", pages{chatgptWeb: body("<title>Welcome</title>")}, unknown, "JP", unexpected},
		{"ChatGPT", "API 403 of another kind", pages{openaiAPI: status(403)}, unknown, "JP", refused},
		{"ChatGPT", "API 503, website 429", pages{openaiAPI: status(503), chatgptWeb: status(429)}, unknown, "JP", "服务器错误（HTTP 503）"},
		{"ChatGPT", "no region", pages{chatgptTrace: status(403)}, yes, "", ""},

		{"Claude", "usable, website asks", nil, yes, "JP", unasked},
		{"Claude", "usable", pages{claudeWeb: claudeHome}, yes, "JP", ""},
		{"Claude", "usable, asked to sign in", pages{claudeWeb: to("/login?returnTo=%2F")}, yes, "JP", ""},
		{"Claude", "website's region unknown", pages{claudeWeb: claudeHome, claudeTrace: status(503)}, yes, "", ""},
		{"Claude", "website asks, region unknown", pages{claudeTrace: status(503)}, challenge, "", human},
		{"Claude", "website asks, region XX", pages{claudeTrace: trace("XX")}, challenge, "", human},
		{"Claude", "website asks, through Tor", pages{claudeTrace: trace("T1")}, challenge, "", human},
		{"Claude", "website elsewhere", pages{claudeTrace: trace("HK")}, partial, "HK", webRegion},
		{"Claude", "website sends away, API works", pages{claudeWeb: to("https://www.anthropic.com/app-unavailable-in-region")}, partial, "JP", webRegion},
		{"Claude", "website sends away", pages{claudeWeb: to("https://claude.com/app-unavailable-in-region"), claudeAPI: status(403)}, no, "JP", noRegion},
		{"Claude", "API refuses twice", pages{claudeAPI: claudeRefusal}, no, "JP", "接口拒绝了这个出口，可能是地区或 IP 不受支持"},
		{"Claude", "API refuses twice, in Hong Kong", pages{claudeAPI: claudeRefusal, claudeTrace: trace("HK")}, no, "HK", noRegion},
		{"Claude", "only the API", pages{claudeWeb: status(403)}, partial, "JP", webRefuses},
		{"Claude", "API 403 of another kind", pages{claudeAPI: status(403)}, unknown, "JP", refused},
		{"Claude", "API 503", pages{claudeAPI: status(503)}, unknown, "JP", "服务器错误（HTTP 503）"},
		{"Claude", "API failed, website asks", pages{claudeAPI: to("/v1/models")}, challenge, "JP", human},
		{"Claude", "name in an address", pages{claudeWeb: to("https://portal.example/login?next=app-unavailable-in-region")}, unknown, "JP", unexpected},

		{"Gemini", "usable", nil, yes, "JP", ""},
		{"Gemini", "usable, flag on", pages{geminiWeb: geminiPageOf("JPN", `"f":"{\"45631641\":true}",`)}, yes, "JP", ""},
		{"Gemini", "Hong Kong", pages{geminiWeb: geminiPageOf("HKG", "")}, yes, "HK", ""},
		{"Gemini", "Mali", pages{geminiWeb: geminiPageOf("MLI", "")}, yes, "ML", ""},
		{"Gemini", "excluded", pages{geminiWeb: geminiPageOf("AFG", "")}, no, "AF", "所在地区可能不受支持"},
		{"Gemini", "excluded, flag on", pages{geminiWeb: geminiPageOf("PRK", `"f":[45631641,null,true],`)}, no, "KP", "所在地区可能不受支持"},
		{"Gemini", "China", pages{geminiWeb: geminiPageOf("CHN", "")}, no, "CN", "中国大陆仅 Workspace 账号可用"},
		{"Gemini", "flag off", pages{geminiWeb: geminiPageOf("JPN", `"f":"{\"45631641\":false}",`)}, unknown, "JP", "地区在支持名单内，但页面标记显示可能受限"},
		{"Gemini", "sent away", pages{geminiWeb: to("/unsupported"), geminiWeb + "unsupported": body("no")}, no, "", noRegion},
		{"Gemini", "on no list", pages{geminiWeb: geminiPageOf("QQQ", "")}, unknown, "", "地区 QQQ 不在已知名单中"},
		{"Gemini", "flag without region", pages{geminiWeb: geminiPageOf("", `"f":"{\"45631641\":true}",`)}, unknown, "", unexpected},
		{"Gemini", "cookie notice", pages{geminiWeb: to("https://consent.google.com/m?gl=DE"), "consent.google.com/m": body("Before you continue")}, unknown, "DE", consent},
		{"Gemini", "asked by Google", pages{geminiWeb: to("https://www.google.com/sorry/index?continue=x"), "www.google.com/sorry/index": status(429)}, challenge, "", human},

		{"Netflix", "usable", nil, yes, "JP", licensed},
		{"Netflix", "one licensed title", pages{netflix1: unplayable, netflix3: status(503)}, yes, "JP", "两部测试授权片里能看到一部"},
		{"Netflix", "one licensed title, others asked", pages{netflix1: challengePage, netflix3: status(429)}, yes, "JP", "两部测试授权片里能看到一部"},
		{"Netflix", "originals", pages{netflix1: unplayable, netflix2: unplayable}, partial, "JP", "只能看到自制剧"},
		{"Netflix", "nothing", pages{netflix1: unplayable, netflix2: netflixPage("", "JP", "", `<div data-uia="locally-unavailable">`), netflix3: unplayable}, no, "JP", "三部测试影片在这个地区都看不到"},
		{"Netflix", "country without Netflix", pages{netflix1: netflixPage("", "CN", "", ""), netflix2: status(404), netflix3: status(404)}, no, "CN", "所在地区尚未开通"},
		{"Netflix", "trailers are no evidence", pages{netflix1: netflixPage("", "JP", `<meta property="og:video" content="x"/>`, ""), netflix2: netflixPage("", "JP", `<meta property="og:video" content="x"/>`, "")}, unknown, "JP", unexpected},
		{"Netflix", "one licensed title failed", pages{netflix1: unplayable, netflix2: cutOff}, unknown, "JP", incomplete},
		{"Netflix", "one licensed title limited", pages{netflix1: unplayable, netflix2: status(429)}, limited, "JP", tooMany},
		{"Netflix", "no such title", pages{netflix1: status(404), netflix2: status(404), netflix3: status(404)}, unknown, "", unexpected},
		{"Netflix", "no country", pages{netflix1: netflixPage("true", "", "", ""), netflix2: netflixPage("true", "", "", ""), netflix3: status(404)}, yes, "", licensed},
		{"Netflix", "two countries", pages{netflix1: netflixPage("true", "US", "", "")}, yes, "", licensed},

		{"YouTube Premium", "usable", nil, yes, "JP", ""},
		{"YouTube Premium", "usable by the cards", pages{youtubeWeb: youtubePage("JP", `"offerCards":[{"lpOfferCardViewModel":{"title":"Individual"}}]`)}, yes, "JP", ""},
		{"YouTube Premium", "not offered", pages{youtubeWeb: youtubePage("KP", `"text":"Premium is not available in your country"`)}, no, "KP", "所在地区没有 Premium"},
		{"YouTube Premium", "both", pages{youtubeWeb: youtubePage("JP", `"text":"Premium is not available in your country",{"lpOfferCardViewModel":{}}`)}, unknown, "JP", "页面同时有购买入口和不可用提示"},
		{"YouTube Premium", "China, nothing to buy", pages{youtubeWeb: youtubePage("CN", "")}, no, "CN", "所在地区没有 Premium"},
		{"YouTube Premium", "China, broken off", pages{youtubeWeb: {body: youtubePage("CN", "").body, broken: true}}, failure, "CN", "连接失败"},
		{"YouTube Premium", "google.cn", pages{youtubeWeb: to("https://www.google.cn/"), "www.google.cn/": body("Google")}, no, "CN", "跳转到了 google.cn"},
		{"YouTube Premium", "cookie notice", pages{youtubeWeb: to("https://consent.youtube.com/m?gl=DE"), "consent.youtube.com/m": body("Before you continue")}, unknown, "DE", consent},
		{"YouTube Premium", "asked by Google", pages{youtubeWeb: to("https://www.google.com/sorry/index"), "www.google.com/sorry/index": status(429)}, challenge, "", human},
		{"YouTube Premium", "names only", pages{youtubeWeb: youtubePage("JP", "")}, unknown, "JP", unexpected},

		{"Disney+", "usable", nil, yes, "JP", "地区已开通，是否拦截这个 IP 测不出来"},
		{"Disney+", "usable, region from the page", pages{disneyWeb: body(disneyPage("JP"))}, yes, "JP", "地区已开通，是否拦截这个 IP 测不出来"},
		{"Disney+", "sent away", pages{disneyWeb: to("/en-gb/welcome/unavailable"), disneyWeb + "en-gb/welcome/unavailable": {head: http.Header{"Physical-Location": {"AF"}}, body: "Disney+"}}, no, "AF", notOpen},
		{"Disney+", "says so", pages{disneyWeb: body("<title>Disney+ is not available in your region</title>")}, no, "", notOpen},
		{"Disney+", "region not listed", pages{disneyWeb: unlaunched}, unknown, "AF", "网站没有列出这个地区"},
		{"Disney+", "another site", pages{disneyWeb: to("https://www.hotstar.com/in"), "www.hotstar.com/in": body("Hotstar")}, unknown, "", "跳转到 www.hotstar.com"},

		{"TikTok", "usable", nil, yes, "JP", ""},
		{"TikTok", "Hong Kong", pages{tiktokWeb: to("/hk/notfound"), "www.tiktok.com/hk/notfound": body("<html>")}, no, "HK", "不在香港提供服务"},
		{"TikTok", "Hong Kong by the page", pages{tiktokWeb: body(`{"region":"ttp2"}<div class="hknotfound-page">`)}, no, "HK", "不在香港提供服务"},
		{"TikTok", "Hong Kong by the region", pages{tiktokWeb: tiktokPage("HK")}, no, "HK", "不在香港提供服务"},
		{"TikTok", "notice", pages{tiktokWeb: to("/about"), "www.tiktok.com/about": tiktokPage("JP")}, unknown, "JP", "转到了说明页，所在地区可能不提供服务"},
		{"TikTok", "landing page", pages{tiktokWeb: to("/landing/x"), "www.tiktok.com/landing/x": body("<html>")}, unknown, "", "转到了说明页，所在地区可能不提供服务"},
		{"TikTok", "India", pages{tiktokWeb: tiktokPage("IN")}, unknown, "IN", "网页能打开，但印度的封禁可能仍有效"},
		{"TikTok", "waiting page", pages{tiktokWeb: body("<html>Please wait...</html>")}, challenge, "", human},
		{"TikTok", "another region only", pages{tiktokWeb: body(`{"region":"US"}`)}, unknown, "", unexpected},
		{"TikTok", "UK", pages{tiktokWeb: tiktokPage("UK")}, yes, "GB", ""},

		{"Spotify", "usable", nil, yes, "JP", ""},
		{"Spotify", "not launched", pages{spotifyAPI: spotifyPage(`"status":1,"country":"CN","is_country_launched":false,`)}, no, "CN", notOpen},
		{"Spotify", "proxy", pages{spotifyAPI: spotifyPage(`"status":320,"country":"JP","is_country_launched":true,`)}, unknown, "JP", "注册接口返回状态 320，可能限制代理注册"},
		{"Spotify", "other status", pages{spotifyAPI: spotifyPage(`"status":311,"country":"JP","is_country_launched":true,`)}, unknown, "JP", "注册接口返回状态 311"},
		{"Spotify", "no status", pages{spotifyAPI: spotifyPage(`"country":"JP","is_country_launched":true,`)}, unknown, "JP", unexpected},
		{"Spotify", "field missing", pages{spotifyAPI: spotifyPage(`"status":1,"country":"JP",`)}, unknown, "JP", unexpected},

		{"Google 搜索", "page for browsers", nil, reachable, "", "搜索页能打开，没有当场要求验证"},
		{"Google 搜索", "results", pages{googleWeb: body(`<title>lanflow - Google Search</title><script>"/sorry/"</script><div id="rso">`)}, yes, "", ""},
		{"Google 搜索", "title only", pages{googleWeb: body(`<title>Google Search</title>`)}, unknown, "", unexpected},
		{"Google 搜索", "cookie notice", pages{googleWeb: to("https://consent.google.de/ml?continue=x&gl=DE&hl=en")}, reachable, "DE", "要先处理 Cookie 提示"},
		{"Google 搜索", "cookie notice, no country", pages{googleWeb: to("https://consent.google.com/ml")}, reachable, "", "要先处理 Cookie 提示"},
		{"Google 搜索", "another country's", pages{googleWeb: to("https://www.google.com.hk/search?q=lanflow")}, reachable, "", "跳转到 www.google.com.hk"},
		{"Google 搜索", "google.cn", pages{googleWeb: to("https://www.google.cn/search?q=lanflow")}, unknown, "", "跳转到了 google.cn"},
		{"Google 搜索", "sorry", pages{googleWeb: to("https://www.google.com/sorry/index?continue=x")}, challenge, "", human},
		{"Google 搜索", "unusual traffic", pages{googleWeb: {status: 429, body: `Our systems have detected unusual traffic from your computer network.`}}, challenge, "", human},
		{"Google 搜索", "elsewhere", pages{googleWeb: to("https://portal.example/search?u=consent.google.com/sorry/google.cn")}, unknown, "", unexpected},

		{"Bing", "usable", nil, yes, "JP", "国际版"},
		{"Bing", "usable by the market", pages{bingWeb: bingPage(`Region:"JP",`)}, yes, "JP", "国际版"},
		{"Bing", "no region", pages{bingWeb: bingPage("")}, yes, "", "首页能打开"},
		{"Bing", "China", pages{bingWeb: to("https://cn.bing.com:443/"), "cn.bing.com:443/": body("bing")}, partial, "CN", "跳转到国内版 cn.bing.com"},
		{"Bing", "China by the address", pages{bingWeb: bingPage(`Region:"US",RevIpCC:"cn",`)}, partial, "CN", "国内版"},
		{"Bing", "China by the market", pages{bingWeb: bingPage(`Region:"CN",RevIpCC:"us",`)}, partial, "CN", "国内版"},
		{"Bing", "elsewhere", pages{bingWeb: to("https://portal.example/"), "portal.example/": body("login")}, unknown, "", unexpected},
	} {
		t.Run(c.service+"/"+c.name, func(t *testing.T) {
			t.Parallel()
			client := siteServer(t, openSites.with(c.site).serve)
			got := runUnlockChecks(context.Background(), client, checkOf(t, c.service), ipquality.IsPublic, nil)
			wantResult(t, got[0], c.status, c.region, c.note)
		})
	}

	// What says nothing about a service, from every address it asks.
	cut := map[string]string{ // just before what decides
		"Gemini": `,2,1,200`, "Netflix": `"metaData"`, "YouTube Premium": `"primaryButton"`, "Disney+": `},"urlLanguage"`,
		"TikTok": `"webapp.app-context"`, "Bing": `RevIpCC`,
	}
	for _, ck := range unlockChecks {
		beforeMark := func(p page, end string, broken bool) page {
			at := len(p.body) / 2
			if mark := cut[ck.Name]; mark != "" {
				at = strings.Index(p.body, mark)
			}
			if ck.Name == "Bing" {
				p.body = strings.Replace(p.body, "Region:", "Other:", 1)
			}
			if p.head.Get("Cf-Mitigated") != "" { // claude.ai
				p = page{body: "<html><head>"}
				at = len(p.body)
			}
			return page{status: p.status, head: p.head, body: p.body[:at] + end, broken: broken}
		}
		for _, c := range []struct {
			name         string
			answer       func(p page) page
			status, note string
		}{
			{"challenge", func(page) page { return challengePage }, challenge, human},
			{"429", func(page) page { return status(429) }, limited, tooMany},
			{"403", func(page) page { return status(403) }, unknown, refused},
			{"503", func(page) page { return status(503) }, unknown, "服务器错误（HTTP 503）"},
			{"451", func(page) page { return status(451) }, no, "因法律原因不可用"},
			{"login page", func(page) page { return body("<html><title>Welcome</title>Success OK</html>") }, unknown, unexpected},
			{"broken off", func(p page) page { return beforeMark(p, "", true) }, failure, "连接失败"},
			{"too long", func(p page) page { return beforeMark(p, pad(2200<<10), false) }, unknown, "页面过长，没有读到判断依据"},
		} {
			t.Run(ck.Name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				site := pages{}
				for _, r := range ck.Reqs {
					addr := pageKey(r)
					site[addr] = openSites[addr]
					if !strings.HasSuffix(addr, "/trace") && addr != chatgptApp {
						site[addr] = c.answer(openSites[addr])
					}
				}
				client := siteServer(t, site.serve)
				got := runUnlockChecks(context.Background(), client, []unlockCheck{ck}, ipquality.IsPublic, nil)[0]
				if got.Status != c.status || got.Note != c.note {
					t.Errorf("%+v, want %s %q", got, c.status, c.note)
				}
			})
		}
	}
}

// A single refusal by Claude's API is not one: it is asked again.
func TestUnlockRetry(t *testing.T) {
	for _, c := range []struct {
		name          string
		service       string
		addr          string
		answers       []page // in turn, the last one from then on
		asked         int
		status, noted string
	}{
		{"Claude refuses once", "Claude", claudeAPI, []page{claudeRefusal, openSites[claudeAPI]}, 2, model.UnlockYes, "网页对检测程序要求人机验证，未确认能否打开"},
		{"Claude fails, then refuses", "Claude", claudeAPI, []page{{status: 503}, claudeRefusal}, 2, model.UnlockUnknown, "拒绝访问，原因不明"},
		{"5xx once", "Bing", bingWeb, []page{{status: 502}, openSites[bingWeb]}, 2, model.UnlockYes, "国际版"},
		{"5xx", "Bing", bingWeb, []page{{status: 502}}, 2, model.UnlockUnknown, "服务器错误（HTTP 502）"},
		{"429", "Bing", bingWeb, []page{{status: 429}}, 1, model.UnlockLimited, "请求过于频繁，稍后再试"},
		{"403", "Bing", bingWeb, []page{{status: 403}}, 1, model.UnlockUnknown, "拒绝访问，原因不明"},
		{"Google", "Google 搜索", googleWeb, []page{{status: 503}}, 1, model.UnlockUnknown, "服务器错误（HTTP 503）"},
		{"npm", "npm", "registry.npmjs.org/-/ping", []page{{status: 503}}, 1, model.UnlockUnknown, "服务器错误（HTTP 503）"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			asked := 0
			client := siteServer(t, func(w http.ResponseWriter, host, path string, r *http.Request) {
				if host+path != c.addr {
					openSites.serve(w, host, path, r)
					return
				}
				mu.Lock()
				a := c.answers[min(asked, len(c.answers)-1)]
				asked++
				mu.Unlock()
				a.write(w)
			})
			got := runUnlockChecks(context.Background(), client, checkOf(t, c.service), ipquality.IsPublic, nil)[0]
			if got.Status != c.status || got.Note != c.noted {
				t.Errorf("%+v", got)
			}
			if mu.Lock(); asked != c.asked {
				t.Errorf("asked %d times, want %d", asked, c.asked)
			}
			mu.Unlock()
		})
	}
}

// A site that sends its visitors around in circles did answer. Bing's
// redirects may need the cookie they set; nobody else gets one back.
func TestUnlockRedirects(t *testing.T) {
	for _, ck := range unlockChecks {
		for _, req := range ck.Reqs {
			if req.NoRedirect || strings.HasSuffix(req.URL, "/trace") || pageKey(req) == chatgptApp {
				continue
			}
			t.Run(ck.Name+"/"+pageKey(req), func(t *testing.T) {
				t.Parallel()
				site := pages{}
				for _, r := range ck.Reqs {
					if site[pageKey(r)] = openSites[pageKey(r)]; !strings.HasSuffix(r.URL, "/trace") && !r.NoRedirect {
						site[pageKey(r)] = to(parseURL(r.URL).Path)
					}
				}
				if ck.Name == "Claude" {
					site[claudeWeb] = page{status: 403}
				}
				client := siteServer(t, site.serve)
				got := runUnlockChecks(context.Background(), client, []unlockCheck{ck}, ipquality.IsPublic, nil)[0]
				if got.Status != model.UnlockUnknown || got.Note != "反复跳转" {
					t.Errorf("%+v", got)
				}
			})
		}
	}

	var sent []string
	client := siteServer(t, func(w http.ResponseWriter, host, path string, r *http.Request) {
		if c, err := r.Cookie("seen"); err == nil {
			sent = append(sent, c.Value)
			openSites.serve(w, host, path, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "seen", Value: "1", Path: "/"})
		to("https://www.bing.com/").write(w)
	})
	for range 2 {
		wantResult(t, runUnlockChecks(context.Background(), client, checkOf(t, "Bing"), ipquality.IsPublic, nil)[0], model.UnlockYes, "JP", "国际版")
	}
	if len(sent) != 2 || client.Jar != nil {
		t.Errorf("cookies sent: %q", sent)
	}
}

// What decides is far into these pages. It is read, and nothing after it:
// the server sees the connection close while it still has more to send.
func TestUnlockReadsUpToMark(t *testing.T) {
	for service, mark := range map[string]string{
		"Gemini": `"JPN"`, "Netflix": `"isAvailable":true`, "YouTube Premium": `"premiumPurchaseButtonRenderer":{`,
	} {
		t.Run(service, func(t *testing.T) {
			t.Parallel()
			ck := checkOf(t, service)
			closed := make(chan bool, len(ck[0].Reqs))
			client := siteServer(t, func(w http.ResponseWriter, host, path string, r *http.Request) {
				p := openSites[host+path].body
				end := strings.Index(p, mark) + len(mark)
				if end < 256<<10 {
					t.Errorf("the mark ends at %d", end)
				}
				w.Header().Set("Content-Encoding", "gzip")
				zw := gzip.NewWriter(w)
				_, _ = io.WriteString(zw, p[:end])
				_ = zw.Flush()
				_ = http.NewResponseController(w).Flush()
				select {
				case <-r.Context().Done():
					closed <- true
				case <-time.After(5 * time.Second):
					closed <- false
				}
			})
			got := runUnlockChecks(context.Background(), client, ck, ipquality.IsPublic, nil)[0]
			if got.Status != model.UnlockYes || got.Region != "JP" {
				t.Errorf("%+v", got)
			}
			for range ck[0].Reqs {
				if !<-closed {
					t.Error("the connection stayed open after the mark")
				}
			}
		})
	}
}

func TestReadUntil(t *testing.T) {
	a, b := regexp.MustCompile(`"a":(\d)`), regexp.MustCompile(`"b":(\d)`)
	broken := errors.New("broken")
	for _, c := range []struct {
		name      string
		body      io.Reader
		limit     int
		marks     []*regexp.Regexp
		want      int // bytes read
		truncated bool
		err       error
	}{
		{"mark across reads", iotest.OneByteReader(strings.NewReader(`xx"a":1yy`)), 100, marks(a), 7, false, nil},
		{"both marks, in any order", iotest.OneByteReader(strings.NewReader(`"b":1xx"a":1yy`)), 100, marks(a, b), 12, false, nil},
		{"one mark missing", strings.NewReader(`"a":1yy`), 100, marks(a, b), 7, false, nil},
		{"no marks", strings.NewReader("12345"), 5, nil, 5, false, nil},
		{"too long", strings.NewReader("123456"), 5, nil, 5, true, nil},
		{"mark past the limit", strings.NewReader(`1234"a":1`), 8, marks(a), 8, true, nil},
		{"broken off", io.MultiReader(strings.NewReader("123"), iotest.ErrReader(broken)), 5, marks(a), 3, false, broken},
		{"broken off after the mark", io.MultiReader(strings.NewReader(`"a":1`), iotest.ErrReader(broken)), 9, marks(a), 5, false, nil},
	} {
		text, truncated, err := readUntil(c.body, c.limit, c.marks)
		if len(text) != c.want || truncated != c.truncated || err != c.err {
			t.Errorf("%s: %q %v %v", c.name, text, truncated, err)
		}
	}
}

// The marks are found although a page delivers them byte by byte, and match
// no more than readUntil looks back for.
func TestUnlockMarkLength(t *testing.T) {
	for _, ck := range unlockChecks {
		for _, r := range ck.Reqs {
			for _, m := range r.Marks {
				p := openSites[pageKey(r)].body
				absent := ck.Name == "Google 搜索" // the usual page has no results
				if ck.Name == "Claude" {
					p = "<title>Claude</title>"
				}
				if found := m.FindString(p); len(found) > unlockMarkMax || (found == "") != absent {
					t.Errorf("%s: %s matches %d bytes", ck.Name, m, len(found))
				}
			}
		}
	}
}

// ---- running them ----

func TestUnlockChecksOrder(t *testing.T) {
	client := siteServer(t, openSites.serve)
	var mu sync.Mutex
	arrived := map[int]model.UnlockResult{}
	results := runUnlockChecks(context.Background(), client, unlockChecks, ipquality.IsPublic, func(i int, r model.UnlockResult) {
		mu.Lock()
		arrived[i] = r
		mu.Unlock()
	})
	if len(results) != len(unlockChecks) || len(arrived) != len(unlockChecks) {
		t.Fatalf("%d results, %d callbacks", len(results), len(arrived))
	}
	for i, r := range results {
		status := model.UnlockYes
		if r.Service == "Google 搜索" {
			status = model.UnlockReachable
		}
		if r.Service != unlockChecks[i].Name || r.Status != status || r.Millis <= 0 || !sameResult(arrived[i], r) {
			t.Errorf("result %d = %+v, callback %+v", i, r, arrived[i])
		}
	}
}

// The requests of a service are made at the same time, those of too many
// services are not, and neither table sends the client's cookies.
func TestUnlockParallel(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	for _, ck := range append(append([]unlockCheck(nil), unlockChecks...), reachChecks...) {
		for _, r := range ck.Reqs {
			jar.SetCookies(parseURL(r.URL), []*http.Cookie{{Name: "seen", Value: "1"}})
		}
	}
	services, requests := map[string]string{}, map[string]int{}
	for _, ck := range unlockChecks {
		requests[ck.Name] = len(ck.Reqs)
		for _, r := range ck.Reqs {
			services[r.URL] = ck.Name
		}
	}
	var mu sync.Mutex
	running, most, mostServices := map[string]int{}, map[string]int{}, 0
	client := &http.Client{Jar: jar, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.Header.Get("Cookie"), "seen") {
			t.Errorf("%s: sent %q", r.URL, r.Header.Get("Cookie"))
		}
		if d, ok := r.Context().Deadline(); !ok || time.Until(d) > unlockTimeout {
			t.Errorf("%s: no %s deadline", r.URL, unlockTimeout)
		}
		name := services[r.URL.String()]
		mu.Lock()
		running[name]++
		most[name] = max(most[name], running[name])
		mostServices = max(mostServices, len(running))
		// Hold the request until all that may come beside it have.
		for wait := 0; wait < 1000 && name != "" && (most[name] < requests[name] || mostServices < unlockParallel); wait++ {
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
			mu.Lock()
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond) // and any that may not
		mu.Lock()
		if running[name]--; running[name] == 0 {
			delete(running, name)
		}
		mu.Unlock()
		return nil, context.DeadlineExceeded
	})}
	for _, r := range runUnlockChecks(context.Background(), client, unlockChecks, ipquality.IsPublic, nil) {
		wantResult(t, r, model.UnlockError, "", "超时")
	}
	if mostServices != unlockParallel {
		t.Errorf("%d services at once, want %d", mostServices, unlockParallel)
	}
	for _, ck := range unlockChecks {
		if most[ck.Name] != len(ck.Reqs) {
			t.Errorf("%s: %d requests at once, want %d", ck.Name, most[ck.Name], len(ck.Reqs))
		}
	}
	runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, nil)
}

// Stopping does not wait for the services whose turn has not come, nor for
// a retry.
func TestUnlockStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: 503, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	})}
	start := time.Now()
	results := runUnlockChecks(ctx, client, unlockChecks, ipquality.IsPublic, nil)
	if len(results) != len(unlockChecks) || time.Since(start) > unlockRetryWait/2 {
		t.Errorf("%d results after %s", len(results), time.Since(start))
	}
	for _, r := range results {
		if r.Status != model.UnlockError && r.Status != model.UnlockUnknown {
			t.Errorf("%+v", r)
		}
	}
}

// ---- the evidence ----

// Each request says what it got: by the marks of its own where the service
// makes several, and what the verdict says where it is the only one.
func TestUnlockEvidence(t *testing.T) {
	const (
		yes, no, unknown = model.UnlockYes, model.UnlockNo, model.UnlockUnknown
		web, api, app    = model.EvidenceWeb, model.EvidenceAPI, model.EvidenceApp

		human    = "网站要求人机验证"
		refused  = "拒绝访问，原因不明"
		noRegion = "所在地区不支持"
		other    = "页面内容不符，可能已改版"
	)
	kinds := map[string][]string{
		"ChatGPT": {api, web, model.EvidenceExit, app}, "Claude": {api, web, model.EvidenceExit},
		"Netflix": {model.EvidenceLicensed, model.EvidenceLicensed, model.EvidenceOriginal},
		"Gemini":  {web}, "YouTube Premium": {web}, "Disney+": {web}, "TikTok": {web}, "Google 搜索": {web}, "Bing": {web}, "Spotify": {api},
		"GitHub": {web}, "Google AI Studio": {web}, "Apple 联网检查": {web},
		"GitHub Copilot": {api}, "Docker Hub": {api}, "npm": {api}, "PyPI": {api}, "Google 接口": {api},
	}
	all := append(append([]unlockCheck(nil), unlockChecks...), reachChecks...)
	if len(kinds) != len(all) {
		t.Errorf("%d services, want %d", len(all), len(kinds))
	}
	// check holds what is true of any evidence.
	check := func(t *testing.T, ck unlockCheck, res model.UnlockResult) {
		t.Helper()
		if len(res.Evidence) != len(ck.Reqs) {
			t.Fatalf("%s: %d pieces of evidence for %d requests", ck.Name, len(res.Evidence), len(ck.Reqs))
		}
		for i, e := range res.Evidence {
			if e.Kind != kinds[ck.Name][i] || e.Host != parseURL(ck.Reqs[i].URL).Host {
				t.Errorf("%s: request %d is %s of %s", ck.Name, i, e.Kind, e.Host)
			}
			if e.Kind != model.EvidenceExit && e.IP+e.Country+e.Colo != "" {
				t.Errorf("%s: an exit in %+v", ck.Name, e)
			}
			if len(res.Evidence) == 1 && (e.Status != res.Status || e.Note != res.Note) {
				t.Errorf("%s: %+v, the verdict is %s %q", ck.Name, e, res.Status, res.Note)
			}
		}
	}
	run := func(ctx context.Context, client *http.Client, ck unlockCheck) model.UnlockResult {
		return runServices(ctx, client, []unlockCheck{ck}, 1, ipquality.IsPublic, nil)[0]
	}

	for name, site := range map[string]func(w http.ResponseWriter, host, path string, r *http.Request){
		"open": func(w http.ResponseWriter, host, path string, r *http.Request) {
			if _, ok := openSites[host+path]; ok {
				openSites.serve(w, host, path, r)
				return
			}
			reachSite(w, host)
		},
		"403": func(w http.ResponseWriter, _, _ string, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"sent elsewhere": func(w http.ResponseWriter, _, _ string, _ *http.Request) {
			w.Header().Set("Location", "https://portal.example/?id=secret")
			w.WriteHeader(http.StatusFound)
		},
	} {
		client := siteServer(t, site)
		for _, ck := range all {
			res := run(context.Background(), client, ck)
			check(t, ck, res)
			for _, e := range res.Evidence {
				if name != "sent elsewhere" && (e.HTTP == 0 || e.Retried) || e.Millis <= 0 || strings.Contains(e.Host+e.Note, "portal") && ck.Name != "Disney+" {
					t.Errorf("%s/%s: %+v", ck.Name, name, e)
				}
			}
		}
	}

	type piece struct {
		addr, status, note string
		http               int
		retried            bool
	}
	status := func(code int) page { return page{status: code} }
	unplayable := netflixPage("false", "JP", "", "")
	isp := page{status: 403, body: `{"cf_details":"You may be connected to a disallowed ISP."}`}
	for _, c := range []struct {
		service, name string
		site          pages
		want          []piece
	}{
		{"ChatGPT", "usable", nil, []piece{{openaiAPI, yes, "", 401, false}, {chatgptWeb, yes, "", 200, false}, {chatgptApp, "", "", 403, false}}},
		{"ChatGPT", "refused", pages{openaiAPI: apiErr(403, "request_forbidden", "unsupported_country_region_territory"), chatgptWeb: challengePage, chatgptApp: isp},
			[]piece{{openaiAPI, no, noRegion, 403, false}, {chatgptWeb, model.UnlockChallenge, human, 403, false}, {chatgptApp, unknown, "可能拒绝这个 IP", 403, false}}},
		{"ChatGPT", "no marks", pages{openaiAPI: status(403), chatgptWeb: body("<title>Welcome</title>"), chatgptApp: status(200)},
			[]piece{{openaiAPI, unknown, refused, 403, false}, {chatgptWeb, unknown, other, 200, false}, {chatgptApp, "", "", 200, false}}},
		{"ChatGPT", "401 of another", pages{openaiAPI: status(401), chatgptWeb: status(403)},
			[]piece{{openaiAPI, unknown, other, 401, false}, {chatgptWeb, unknown, refused, 403, false}}},
		{"ChatGPT", "app's answer broke off", pages{chatgptApp: {status: 403, body: "{", broken: true}},
			[]piece{{chatgptApp, model.UnlockError, "连接失败", 403, false}}},
		{"ChatGPT", "503", pages{openaiAPI: status(503), chatgptWeb: status(503), chatgptApp: status(503)},
			[]piece{{openaiAPI, unknown, "服务器错误（HTTP 503）", 503, true}, {chatgptWeb, unknown, "服务器错误（HTTP 503）", 503, true}, {chatgptApp, "", "", 503, false}}},

		{"Claude", "website asks", nil, []piece{{claudeAPI, yes, "", 401, false}, {claudeWeb, model.UnlockChallenge, human, 403, false}}},
		{"Claude", "asked to sign in", pages{claudeWeb: to("/login?returnTo=%2F")}, []piece{{claudeWeb, yes, "", 302, false}}},
		{"Claude", "opens", pages{claudeWeb: body("<title>Claude</title>")}, []piece{{claudeWeb, yes, "", 200, false}}},
		{"Claude", "refused", pages{claudeAPI: claudeRefusal, claudeWeb: to("https://www.anthropic.com/app-unavailable-in-region")},
			[]piece{{claudeAPI, no, "可能是地区或 IP 不受支持", 403, true}, {claudeWeb, no, noRegion, 302, false}}},
		{"Claude", "no marks", pages{claudeAPI: status(403), claudeWeb: to("https://portal.example/login")},
			[]piece{{claudeAPI, unknown, refused, 403, false}, {claudeWeb, unknown, other, 302, false}}},

		{"Netflix", "playable", nil, []piece{{netflix1, yes, "", 200, false}, {netflix2, yes, "", 200, false}, {netflix3, yes, "", 200, false}}},
		{"Netflix", "each its own", pages{netflix1: unplayable, netflix2: status(404), netflix3: status(429)},
			[]piece{{netflix1, no, "", 200, false}, {netflix2, unknown, other, 404, false}, {netflix3, model.UnlockLimited, "请求过于频繁，稍后再试", 429, false}}},
	} {
		t.Run(c.service+"/"+c.name, func(t *testing.T) {
			t.Parallel()
			ck := checkOf(t, c.service)[0]
			res := run(context.Background(), siteServer(t, openSites.with(c.site).serve), ck)
			check(t, ck, res)
			for _, want := range c.want {
				i := slices.IndexFunc(ck.Reqs, func(r unlockReq) bool { return pageKey(r) == want.addr })
				if e := res.Evidence[i]; e.Status != want.status || e.Note != want.note || e.HTTP != want.http || e.Retried != want.retried || e.Millis <= 0 {
					t.Errorf("%s: %+v, want %+v", want.addr, e, want)
				}
			}
		})
	}

	// The second answer counts, and so does the time it took alone.
	t.Run("retry", func(t *testing.T) {
		t.Parallel()
		var asked atomic.Int32
		client := siteServer(t, func(w http.ResponseWriter, host, path string, r *http.Request) {
			if host+path == claudeAPI && asked.Add(1) == 1 {
				claudeRefusal.write(w)
				return
			}
			openSites.serve(w, host, path, r)
		})
		res := run(context.Background(), client, checkOf(t, "Claude")[0])
		wait := int(unlockRetryWait / time.Millisecond)
		if e := res.Evidence[0]; e.Status != yes || e.Note != "" || e.HTTP != 401 || !e.Retried || e.Millis <= 0 || e.Millis >= wait || res.Millis < wait {
			t.Errorf("%+v of %+v", e, res)
		}
	})

	// No response: nothing but how long it took, and not even that for what
	// was never sent.
	t.Run("no response", func(t *testing.T) {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })}
		stopped, cancel := context.WithCancel(context.Background())
		cancel()
		for _, ck := range all {
			res := run(context.Background(), client, ck)
			check(t, ck, res)
			for _, e := range res.Evidence {
				if e.Status != model.UnlockError || e.Note != "超时" || e.HTTP != 0 || e.Millis <= 0 || e.Retried || e.IP+e.Country+e.Colo != "" {
					t.Errorf("%s: timeout: %+v", ck.Name, e)
				}
			}
			for _, e := range run(stopped, client, ck).Evidence {
				if e.Status != model.UnlockError || e.HTTP != 0 || e.Millis != 0 {
					t.Errorf("%s: not sent: %+v", ck.Name, e)
				}
			}
		}
	})
}

// The trace shows where the website sees the visitor, when it can be
// trusted to.
func TestUnlockEvidenceExit(t *testing.T) {
	const missing = "没有给出出口地址"
	for _, c := range []struct {
		name string
		page page
		want model.UnlockEvidence
	}{
		{"IPv4", body("fl=1\nip=" + ipA + "\r\nloc=JP\r\ncolo=NRT\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Country: "JP", Colo: "NRT"}},
		{"IPv6", body("ip=2606:4700:0:0::1111\nloc=US\ncolo=sjc\n"), model.UnlockEvidence{HTTP: 200, IP: "2606:4700::1111", Country: "US", Colo: "SJC"}},
		{"mapped", body("ip=::ffff:" + ipA + "\nloc=JP\ncolo=NRT"), model.UnlockEvidence{HTTP: 200, IP: ipA, Country: "JP", Colo: "NRT"}},
		{"last line", body("loc=JP\nip=" + ipA), model.UnlockEvidence{HTTP: 200, IP: ipA, Country: "JP"}},
		{"no address", body("loc=JP\ncolo=NRT\n"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing, Country: "JP", Colo: "NRT"}},
		{"private", body("ip=192.168.1.2\nloc=JP\n"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing, Country: "JP"}},
		{"private, mapped", body("ip=::ffff:10.0.0.1\nloc=JP\n"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing, Country: "JP"}},
		{"documentation", trace("JP"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing, Country: "JP", Colo: "NRT"}},
		{"with a zone", body("ip=2606:4700::1111%en0\n"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing}},
		{"not an address", body("ip=<b>x</b>\nloc=JP\n"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing, Country: "JP"}},
		{"XX", body("ip=" + ipA + "\nloc=XX\ncolo=NRT\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Colo: "NRT"}},
		{"Tor", body("ip=" + ipA + "\nloc=T1\ncolo=NRT\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Colo: "NRT"}},
		{"not a country", body("ip=" + ipA + "\nloc=<b\ncolo=NRT\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Colo: "NRT"}},
		{"not a data centre", body("ip=" + ipA + "\nloc=JP\ncolo=N1T\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Country: "JP"}},
		{"data centre too long", body("ip=" + ipA + "\nloc=JP\ncolo=NRTX\n"), model.UnlockEvidence{HTTP: 200, IP: ipA, Country: "JP"}},
		{"web page", body("<html>login</html>"), model.UnlockEvidence{HTTP: 200, Status: model.UnlockUnknown, Note: missing}},
		// What arrived may be only the start of the address.
		{"broke off", page{body: "loc=JP\nip=45.76.211.3", broken: true}, model.UnlockEvidence{HTTP: 200, Status: model.UnlockError, Note: "连接失败", Country: "JP"}},
		{"challenge", page{status: 403, head: challengePage.head, body: "ip=" + ipA + "\nloc=JP\n"}, model.UnlockEvidence{HTTP: 403, Status: model.UnlockChallenge, Note: "网站要求人机验证"}},
		{"503", page{status: 503}, model.UnlockEvidence{HTTP: 503, Status: model.UnlockUnknown, Note: "服务器错误（HTTP 503）"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			client := siteServer(t, openSites.with(pages{chatgptTrace: c.page, claudeTrace: c.page}).serve)
			for service, host := range map[string]string{"ChatGPT": "chatgpt.com", "Claude": "claude.ai"} {
				got := runUnlockChecks(context.Background(), client, checkOf(t, service), ipquality.IsPublic, nil)[0].Evidence[2]
				want := c.want
				want.Kind, want.Host, want.Millis = model.EvidenceExit, host, got.Millis
				if got != want || got.Millis <= 0 {
					t.Errorf("%s: %+v, want %+v", service, got, want)
				}
			}
		})
	}

	// The service decides which addresses are public (Service.publicAddr).
	st := newSites()
	st.answer = func(r *http.Request) string {
		if r.URL.Host+r.URL.Path == claudeTrace {
			return "ip=192.0.2.1\nloc=JP\n"
		}
		return ""
	}
	h := probeHarness(t, st)
	h.s.probePublic = func(ip netip.Addr) bool { return ip == netip.MustParseAddr("192.0.2.1") }
	startCore(t, h)
	if err := h.s.ProbeUnlock(node); err != nil {
		t.Fatal(err)
	}
	if e := waitRuns(t, h).Unlock[node].Results[1].Evidence; len(e) != 3 || e[2].IP != "192.0.2.1" {
		t.Errorf("evidence = %+v", e)
	}
}

// What the tables ask for, by method and address, and how often. It is
// spelled out here so that a change of the tables does not go unnoticed.
func TestUnlockRequestsUnchanged(t *testing.T) {
	once := []string{ // never made again
		"GET https://chatgpt.com/cdn-cgi/trace",
		"GET https://ios.chat.openai.com/",
		"GET https://claude.ai/cdn-cgi/trace",
		"GET https://www.google.com/search?q=lanflow",
		"HEAD https://github.com/robots.txt",
		"GET https://api.githubcopilot.com/_ping",
		"GET https://registry-1.docker.io/v2/",
		"GET https://registry.npmjs.org/-/ping",
		"GET https://pypi.org/simple/six/",
		"GET https://aistudio.google.com/",
		"GET https://play.googleapis.com/generate_204",
		"GET https://captive.apple.com/hotspot-detect.html",
	}
	again := []string{ // when the server failed
		"GET https://api.openai.com/v1/models",
		"GET https://chatgpt.com/",
		"GET https://api.anthropic.com/v1/models",
		"GET https://claude.ai/",
		"GET https://gemini.google.com/",
		"GET https://www.netflix.com/title/" + netflixLicensed1,
		"GET https://www.netflix.com/title/" + netflixLicensed2,
		"GET https://www.netflix.com/title/" + netflixOriginal,
		"GET https://www.youtube.com/premium?hl=en",
		"GET https://www.disneyplus.com/",
		"GET https://www.tiktok.com/explore",
		"GET https://spclient.wg.spotify.com/signup/public/v1/account?validate=1",
		"GET https://www.bing.com/",
	}
	for _, c := range []struct {
		name  string
		serve func(w http.ResponseWriter, host, path string, r *http.Request)
		again []string
	}{
		{"open", func(w http.ResponseWriter, host, path string, r *http.Request) {
			if _, ok := openSites[host+path]; ok {
				openSites.serve(w, host, path, r)
				return
			}
			reachSite(w, host)
		}, nil},
		{"403", func(w http.ResponseWriter, _, _ string, _ *http.Request) { w.WriteHeader(403) }, nil},
		{"Claude refuses", openSites.with(pages{claudeAPI: claudeRefusal}).serve, []string{"GET https://api.anthropic.com/v1/models"}},
		{"503", func(w http.ResponseWriter, _, _ string, _ *http.Request) { w.WriteHeader(503) }, again},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			client := siteServer(t, c.serve)
			var mu sync.Mutex
			var got []string
			base := client.Transport
			client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				got = append(got, r.Method+" "+r.URL.String())
				mu.Unlock()
				return base.RoundTrip(r)
			})
			runUnlockChecks(context.Background(), client, unlockChecks, ipquality.IsPublic, nil)
			runReachChecks(context.Background(), client, reachChecks, ipquality.IsPublic, nil)
			want := slices.Concat(once, again, c.again)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

func TestTraceLoc(t *testing.T) {
	for body, want := range map[string]string{
		"fl=1\nip=192.0.2.1\r\nloc=JP\r\n": "JP", "loc=\n": "", "loc=XX\n": "", "loc=T1\n": "", "<html>": "",
	} {
		if got := traceLoc(unlockResp{Status: 200, Body: body}); got != want {
			t.Errorf("traceLoc(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestGeminiRegions(t *testing.T) {
	for _, list := range []map[string]string{geminiRegions, geminiExcluded} {
		for alpha3, alpha2 := range list {
			if len(alpha3) != 3 || len(alpha2) != 2 || geo.Alpha2(alpha2) != alpha2 {
				t.Errorf("%s: %q", alpha3, alpha2)
			}
			// Where the country table knows the code, both agree.
			if known := geo.Alpha2(alpha3); known != "" && known != alpha2 {
				t.Errorf("%s is %s, not %s", alpha3, known, alpha2)
			}
		}
	}
	for code := range geminiExcluded {
		if geminiRegions[code] != "" {
			t.Errorf("%s is on both lists", code)
		}
	}
}
