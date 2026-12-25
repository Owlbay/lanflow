package app

import (
	"cmp"
	"encoding/json"
	"html"
	"net/http"
	"net/netip"
	"regexp"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// The marks and judges of 服务解锁, one block for each service. The marks were
// read off the sites from a US exit on 2026-12-23. How the sites answer a
// region they do not serve is known from public reports only, which is why
// the notes about it stay careful.

var (
	reTitle = regexp.MustCompile(`(?i)<title[^>]{0,200}>([^<]{0,500})</title>`)
	reColo  = regexp.MustCompile(`^[A-Za-z]{3}$`) // a data centre of Cloudflare

	// Gemini: the region Google places the visitor in (about 834 KB into the
	// page), the page's own name, and the flag for the region being served.
	reGeminiRegion = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)
	reGeminiServed = regexp.MustCompile(`45631641(?:\\?":|,null,)(true|false)`)

	// Netflix: whether the title can be played (about 725 KB) and where the
	// visitor is (680 KB).
	reNetflixAvailable = regexp.MustCompile(`"metaData":\{[^{}]{0,1000}?"isAvailable":(true|false)`)
	reNetflixCountry   = regexp.MustCompile(`"requestCountry":\{[^{}]{0,1000}?"id":"([A-Z]{2})"`)

	// YouTube: something to buy, not just the names of the components (900
	// KB), and the region (66 KB).
	reYouTubeOffer  = regexp.MustCompile(`"premiumPurchaseButtonRenderer":\{|"lpOfferCardViewModel":\{`)
	reYouTubeRegion = regexp.MustCompile(`"INNERTUBE_CONTEXT_GL":"([A-Z]{2})"`)

	// Disney+: the table of regions ends right before the visitor's (31 KB).
	reDisneyLocation = regexp.MustCompile(`"urlRegion":"[^"]{0,40}","location":"([A-Za-z]{2})"`)

	// TikTok: the region of its own object (112 KB); others in the page name
	// data centres.
	reTikTokRegion = regexp.MustCompile(`"webapp\.app-context":\{[^{}]{0,1000}?"region":"([A-Z]{2})"`)

	// Google: the list of results. What this program gets is a page without
	// one, which needs a browser to go on.
	reGoogleResults = regexp.MustCompile(`id="rso"`)
	reGoogleHost    = regexp.MustCompile(`^(?:www\.)?google(?:\.com?)?\.[a-z]{2}$`)

	// Bing: the country of the address and the market shown (124 KB).
	reBingIP     = regexp.MustCompile(`window\._G=\{[^{}]{0,1000}?\bRevIpCC:"([A-Za-z]{2})"`)
	reBingMarket = regexp.MustCompile(`window\._G=\{[^{}]{0,1000}?\bRegion:"([A-Za-z]{2})"`)
)

const (
	geminiPage         = "boq_gemini-web-uiserver"
	netflixUnavailable = `data-uia="locally-unavailable"`
	youtubeRefusal     = `Premium is not available in your country`
	disneyRegions      = `"countriesConfig":`
	tiktokHongKong     = `hknotfound-page`
	googleShell        = `/httpservice/retry/enablejs`
)

// found is what the group of re matched in body, "" when it did not match.
func found(re *regexp.Regexp, body string) string {
	if m := re.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

func titleOf(body string) string {
	return strings.TrimSpace(html.UnescapeString(found(reTitle, body)))
}

// whole reports whether the body was read to its end, so that what is not in
// it is not in the page either.
func (r unlockResp) whole() bool { return !r.Truncated && r.BodyErr == nil }

// answered reports whether r is a page (200) of domain.
func answered(r unlockResp, domain string) bool {
	return r.Err == nil && r.Status == http.StatusOK && onDomain(r.final(), domain)
}

// traceLoc reads the loc= line of a Cloudflare trace response: a country, or
// "" when it is not known, which XX and T1 (Tor) say in their own way.
func traceLoc(r unlockResp) string {
	if r.Err != nil || r.Status != http.StatusOK {
		return ""
	}
	for line := range strings.Lines(r.Body) {
		loc, ok := strings.CutPrefix(strings.TrimSpace(line), "loc=")
		if ok && len(loc) == 2 && loc != "XX" && loc != "T1" {
			return loc
		}
	}
	return ""
}

// traceExit reads the address, normalised, and the data centre of a
// Cloudflare trace response; "" for what is missing, not valid, or an address
// that public does not take.
func traceExit(r unlockResp, public func(netip.Addr) bool) (ip, colo string) {
	if r.Err != nil || r.Status != http.StatusOK {
		return "", ""
	}
	for line := range strings.Lines(r.Body) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch {
		// The start of an address can be another one: a line that broke off
		// does not count.
		case k == "ip" && ip == "" && (r.whole() || strings.HasSuffix(line, "\n")):
			if a, err := netip.ParseAddr(v); err == nil && a.Zone() == "" && public(a.Unmap()) {
				ip = a.Unmap().String()
			}
		case k == "colo" && colo == "" && reColo.MatchString(v):
			colo = strings.ToUpper(v)
		}
	}
	return ip, colo
}

// apiError is the error object both OpenAI and Anthropic answer with.
type apiError struct {
	Error struct {
		Type string `json:"type"`
		Code string `json:"code"`
	} `json:"error"`
}

// apiErrorOf is r's error when r is a complete one with the given status.
func apiErrorOf(r unlockResp, status int) (e apiError, ok bool) {
	ok = r.Err == nil && r.Status == status && json.Unmarshal([]byte(r.Body), &e) == nil
	return e, ok
}

// ---- ChatGPT ----

// The API and the website may leave through different exits, when the node
// or its provider routes by domain. The region is the website's.
func judgeChatGPT(rs []unlockResp) model.UnlockResult {
	api, web, app := rs[0], rs[1], rs[3]
	region := traceLoc(rs[2])
	webOK, refused, apiOK := chatGPTOpens(web), openAIRefuses(api), openAIServes(api)
	var res model.UnlockResult
	switch {
	case refused && webOK && region != "" && !openAIUnlisted[region]:
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("网页能打开，但接口提示所在地区不支持")}
	case refused:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}
	case apiOK && openAIUnlisted[region]:
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，但网页出口的地区不受支持")}
	case apiOK && webOK:
		res = model.UnlockResult{Status: model.UnlockYes}
		if chatGPTAppRefuses(app) {
			res.Note = i18n.T("手机 App 可能拒绝这个 IP")
		}
	case apiOK && web.Status == http.StatusForbidden && !challenged(web):
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，网页拒绝访问（HTTP 403）")}
	case apiOK || challenged(web):
		res = settle(web)
	default:
		res = settle(api)
	}
	res.Region = region
	return res
}

// openAIServes reports whether the API serves the exit: without a key, it
// gets as far as asking for one.
func openAIServes(r unlockResp) bool {
	e, ok := apiErrorOf(r, http.StatusUnauthorized)
	return ok && e.Error.Type == "invalid_request_error"
}

func openAIRefuses(r unlockResp) bool {
	e, ok := apiErrorOf(r, http.StatusForbidden)
	return ok && strings.Contains(e.Error.Code, "unsupported_country")
}

func chatGPTOpens(r unlockResp) bool {
	return answered(r, "chatgpt.com") && titleOf(r.Body) == "ChatGPT"
}

func chatGPTAppRefuses(r unlockResp) bool {
	return r.Err == nil && strings.Contains(r.Body, "disallowed ISP")
}

func openAISays(r unlockResp) (v model.UnlockResult, ok bool) {
	switch {
	case openAIServes(r):
		return model.UnlockResult{Status: model.UnlockYes}, true
	case openAIRefuses(r):
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}, true
	}
	return v, false
}

func chatGPTSays(r unlockResp) (v model.UnlockResult, ok bool) {
	return model.UnlockResult{Status: model.UnlockYes}, chatGPTOpens(r)
}

// The app's host answers 403 to any exit, so that only its words count. When
// they did not all arrive, nothing is known.
func chatGPTAppSays(r unlockResp) (v model.UnlockResult, ok bool) {
	switch {
	case chatGPTAppRefuses(r):
		return model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("可能拒绝这个 IP")}, true
	case r.Err == nil && r.BodyErr != nil:
		return failed(r.BodyErr), true
	}
	return v, r.Err == nil
}

// ---- Claude ----

// claude.ai asks this program for a human check from any exit, so its 403
// says nothing about the region; the API and the trace do.
func judgeClaude(rs []unlockResp) model.UnlockResult {
	api, web := rs[0], rs[1]
	region := traceLoc(rs[2])
	apiOK, webRefuses, webOK := anthropicServes(api), claudeSendsAway(web), claudeOpens(web)
	var res model.UnlockResult
	switch {
	case apiOK && (webRefuses || anthropicUnlisted[region]):
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，但网页出口的地区不受支持")}
	case webRefuses:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}
	case anthropicRefuses(api):
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("接口拒绝了这个出口，可能是地区或 IP 不受支持")}
		if anthropicUnlisted[region] {
			res.Note = i18n.T("所在地区不支持")
		}
	case apiOK && webOK:
		res = model.UnlockResult{Status: model.UnlockYes}
	case apiOK && challenged(web) && region != "":
		res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("网页对检测程序要求人机验证，未确认能否打开")}
	case apiOK && web.Status == http.StatusForbidden && !challenged(web):
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，网页拒绝访问（HTTP 403）")}
	case apiOK || api.Err != nil && challenged(web):
		res = settle(web)
	default:
		res = settle(api) // the website's check hides nothing then
	}
	res.Region = region
	return res
}

// claudeForbids reports whether the API turns the exit away. It does so now
// and then to one it serves, so that only the second time counts.
func claudeForbids(r unlockResp) bool {
	e, ok := apiErrorOf(r, http.StatusForbidden)
	return ok && e.Error.Type == "forbidden"
}

// anthropicRefuses reports whether the API turned the exit away twice.
func anthropicRefuses(r unlockResp) bool {
	return claudeForbids(r) && r.Prev != nil && claudeForbids(*r.Prev)
}

func anthropicServes(r unlockResp) bool {
	e, ok := apiErrorOf(r, http.StatusUnauthorized)
	return ok && e.Error.Type == "authentication_error"
}

func claudeSendsAway(r unlockResp) bool {
	return strings.Contains(r.location().Path, "app-unavailable-in-region")
}

func claudeOpens(r unlockResp) bool {
	to := r.location()
	return onDomain(to, "claude.ai") && to.Path == "/login" ||
		answered(r, "claude.ai") && strings.Contains(titleOf(r.Body), "Claude")
}

func anthropicSays(r unlockResp) (v model.UnlockResult, ok bool) {
	switch {
	case anthropicServes(r):
		return model.UnlockResult{Status: model.UnlockYes}, true
	case anthropicRefuses(r):
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("可能是地区或 IP 不受支持")}, true
	}
	return v, false
}

func claudeSays(r unlockResp) (v model.UnlockResult, ok bool) {
	switch {
	case claudeSendsAway(r):
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}, true
	case claudeOpens(r):
		return model.UnlockResult{Status: model.UnlockYes}, true
	}
	return v, false
}

// ---- Gemini ----

func judgeGemini(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	const domain = "gemini.google.com"
	if res, ok := atConsent(r); ok {
		return res
	}
	if r.Err == nil && onDomain(r.final(), domain) && strings.TrimSuffix(r.final().Path, "/") == "/unsupported" {
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}
	}
	code := found(reGeminiRegion, r.Body)
	if !answered(r, domain) || !strings.Contains(r.Body, geminiPage) || code == "" {
		return settle(r)
	}
	if region := geminiExcluded[code]; region != "" {
		note := i18n.T("所在地区可能不受支持")
		if code == geminiChina {
			note = i18n.T("中国大陆仅 Workspace 账号可用")
		}
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: note}
	}
	region := geminiRegions[code]
	switch {
	case region == "":
		return model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.Tf("地区 %s 不在已知名单中", code)}
	case found(reGeminiServed, r.Body) == "false":
		return model.UnlockResult{Status: model.UnlockUnknown, Region: region, Note: i18n.T("地区在支持名单内，但页面标记显示可能受限")}
	}
	return model.UnlockResult{Status: model.UnlockYes, Region: region}
}

// ---- Netflix ----

type titleState int

const (
	titleUnknown titleState = iota
	titlePlayable
	titleUnplayable
)

func judgeNetflix(rs []unlockResp) model.UnlockResult {
	var licensed [3]int // how many of the licensed titles are in each state
	var open []unlockResp
	for i, r := range rs {
		state := netflixTitleState(r)
		if i < 2 {
			licensed[state]++
		}
		if state == titleUnknown {
			open = append(open, r)
		}
	}
	original := netflixTitleState(rs[2])
	region := netflixRegion(rs)
	var res model.UnlockResult
	switch {
	case licensed[titlePlayable] == 2:
		res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("可看授权片，不只是自制剧")}
	case licensed[titlePlayable] == 1:
		res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("两部测试授权片里能看到一部")}
	case licensed[titleUnplayable] == 2 && original == titlePlayable:
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("只能看到自制剧")}
	case len(open) == 0: // none can be played
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("三部测试影片在这个地区都看不到")}
	case original != titlePlayable && netflixClosed[region]:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区尚未开通")}
	default:
		res = settle(open...)
		if res.Status == model.UnlockError && len(open) < len(rs) {
			res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("只有部分影片有结果，不足以下结论")}
		}
	}
	res.Region = region
	return res
}

// netflixTitleState says whether the title of r can be played. A trailer
// (og:video), or none, does not tell.
func netflixTitleState(r unlockResp) titleState {
	if !answered(r, "netflix.com") {
		return titleUnknown
	}
	switch available := found(reNetflixAvailable, r.Body); {
	case available == "true":
		return titlePlayable
	case available == "false", strings.Contains(r.Body, netflixUnavailable):
		return titleUnplayable
	}
	return titleUnknown
}

func netflixSays(r unlockResp) (v model.UnlockResult, ok bool) {
	switch netflixTitleState(r) {
	case titlePlayable:
		return model.UnlockResult{Status: model.UnlockYes}, true
	case titleUnplayable:
		return model.UnlockResult{Status: model.UnlockNo}, true
	}
	return v, false
}

// netflixRegion is the country the pages name, "" when they disagree.
func netflixRegion(rs []unlockResp) (region string) {
	for _, r := range rs {
		cc := found(reNetflixCountry, r.Body)
		if cc != "" && region != "" && cc != region {
			return ""
		}
		if cc != "" {
			region = cc
		}
	}
	return region
}

// ---- YouTube Premium ----

func judgeYouTube(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if res, ok := atConsent(r); ok {
		return res
	}
	if r.Err == nil && onDomain(r.final(), "google.cn") {
		return model.UnlockResult{Status: model.UnlockNo, Region: "CN", Note: i18n.T("跳转到了 google.cn")}
	}
	if !answered(r, "youtube.com") {
		return settle(r)
	}
	region := found(reYouTubeRegion, r.Body)
	offered, refused := reYouTubeOffer.MatchString(r.Body), strings.Contains(r.Body, youtubeRefusal)
	var res model.UnlockResult
	switch {
	case offered && refused:
		res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("页面同时有购买入口和不可用提示")}
	case offered:
		res = model.UnlockResult{Status: model.UnlockYes}
	case refused, region == "CN" && r.whole():
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区没有 Premium")}
	default:
		res = settle(r)
	}
	res.Region = region
	return res
}

// ---- Disney+ ----

func judgeDisney(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if !onDomain(r.final(), "disneyplus.com") {
		res := settle(r)
		if res.Status == model.UnlockUnknown && r.Err == nil {
			res.Note = i18n.Tf("跳转到 %s", r.final().Hostname())
		}
		return res
	}
	// Where the visitor is; the region header and the address name the
	// edition shown.
	region := strings.ToUpper(r.Header.Get("Physical-Location"))
	if region == "" {
		region = strings.ToUpper(found(reDisneyLocation, r.Body))
	}
	if strings.HasSuffix(strings.TrimSuffix(r.final().Path, "/"), "/welcome/unavailable") || strings.Contains(strings.ToLower(titleOf(r.Body)), "not available in your region") {
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("所在地区尚未开通")}
	}
	res := settle(r)
	if regions := disneyTable(r.Body); r.Status == http.StatusOK && region != "" && regions != nil {
		if regions[region].Marketing != nil {
			res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("地区已开通，是否拦截这个 IP 测不出来")}
		} else { // not a refusal: some regions that are served have no entry
			res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("网站没有列出这个地区")}
		}
	}
	res.Region = region
	return res
}

type disneyRegion struct {
	Marketing *struct{} `json:"marketing"`
}

// disneyTable is the page's table of regions, nil unless it is all there.
func disneyTable(body string) (out map[string]disneyRegion) {
	_, table, ok := strings.Cut(body, disneyRegions)
	if !ok || json.NewDecoder(strings.NewReader(table)).Decode(&out) != nil {
		return nil
	}
	return out
}

// ---- TikTok ----

func judgeTikTok(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if r.Err != nil || !onDomain(r.final(), "tiktok.com") {
		return settle(r)
	}
	path := strings.TrimSuffix(r.final().Path, "/")
	region := found(reTikTokRegion, r.Body)
	ok := r.Status == http.StatusOK
	switch {
	case path == "/hk/notfound" || strings.Contains(r.Body, tiktokHongKong) || ok && region == "HK":
		return model.UnlockResult{Status: model.UnlockNo, Region: "HK", Note: i18n.T("不在香港提供服务")}
	case ok && (path == "/about" || path == "/status" || strings.Contains(path, "landing")):
		return model.UnlockResult{Status: model.UnlockUnknown, Region: region, Note: i18n.T("转到了说明页，所在地区可能不提供服务")}
	case ok && region == "IN":
		return model.UnlockResult{Status: model.UnlockUnknown, Region: region, Note: i18n.T("网页能打开，但印度的封禁可能仍有效")}
	case ok && region != "":
		return model.UnlockResult{Status: model.UnlockYes, Region: region}
	case ok && strings.Contains(r.Body, "Please wait..."):
		return model.UnlockResult{Status: model.UnlockChallenge, Note: i18n.T("网站要求人机验证")}
	}
	return settle(r)
}

// ---- Spotify ----

func judgeSpotify(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	var signup struct {
		Status   *int   `json:"status"`
		Country  string `json:"country"`
		Launched *bool  `json:"is_country_launched"`
	}
	if !answered(r, "spotify.com") || json.Unmarshal([]byte(r.Body), &signup) != nil {
		return settle(r)
	}
	var res model.UnlockResult
	switch {
	case signup.Launched != nil && !*signup.Launched:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区尚未开通")}
	case signup.Status == nil:
		res = settle(r)
	case *signup.Status == 320 || *signup.Status == 120:
		res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.Tf("注册接口返回状态 %d，可能限制代理注册", *signup.Status)}
	case *signup.Status != 1:
		res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.Tf("注册接口返回状态 %d", *signup.Status)}
	case signup.Launched != nil:
		res = model.UnlockResult{Status: model.UnlockYes}
	default:
		res = settle(r)
	}
	res.Region = signup.Country
	return res
}

// ---- Google 搜索 ----

// Without a browser, a search ends at a page that wants scripts to run. It
// shows that the site lets the exit in, not that it would return results.
func judgeGoogle(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	to := r.location()
	page := answered(r, "google.com")
	switch {
	case page && reGoogleResults.MatchString(r.Body):
		return model.UnlockResult{Status: model.UnlockYes}
	case page && r.whole() && titleOf(r.Body) == "Google Search" && strings.Contains(r.Body, googleShell):
		return model.UnlockResult{Status: model.UnlockReachable, Note: i18n.T("搜索页能打开，没有当场要求验证")}
	case onConsent(to):
		return model.UnlockResult{Status: model.UnlockReachable, Region: consentRegion(to), Note: i18n.T("要先处理 Cookie 提示")}
	case onDomain(to, "google.cn"):
		return model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("跳转到了 google.cn")}
	case reGoogleHost.MatchString(to.Hostname()) && to.Path == "/search":
		return model.UnlockResult{Status: model.UnlockReachable, Note: i18n.Tf("跳转到 %s", to.Hostname())}
	}
	return settle(r)
}

// ---- Bing ----

func judgeBing(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if answered(r, "cn.bing.com") {
		return model.UnlockResult{Status: model.UnlockPartial, Region: "CN", Note: i18n.T("跳转到国内版 cn.bing.com")}
	}
	if !answered(r, "bing.com") {
		return settle(r)
	}
	ip, market := strings.ToUpper(found(reBingIP, r.Body)), strings.ToUpper(found(reBingMarket, r.Body))
	switch {
	case ip == "CN" || market == "CN":
		return model.UnlockResult{Status: model.UnlockPartial, Region: "CN", Note: i18n.T("国内版")}
	case ip != "" || market != "":
		return model.UnlockResult{Status: model.UnlockYes, Region: cmp.Or(ip, market), Note: i18n.T("国际版")}
	case r.whole() && strings.Contains(titleOf(r.Body), "Microsoft Bing"):
		return model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("首页能打开")}
	}
	return settle(r)
}
