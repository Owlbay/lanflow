package app

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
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

	// Gemini: the region Google places the visitor in (about 834 KB into the
	// page), the page's own name, and the flag for the region being served.
	reGeminiRegion = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)
	reGeminiServed = regexp.MustCompile(`45631641(?:\\?":|,null,)(true|false)`)

	// Netflix: whether the title can be played (about 725 KB) and where the
	// visitor is (680 KB).
	reNetflixAvailable = regexp.MustCompile(`"metaData":\{[^{}]{0,1000}?"isAvailable":(true|false)`)
	reNetflixDecided   = regexp.MustCompile(reNetflixAvailable.String() + `|` + netflixUnavailable)
	reNetflixCountry   = regexp.MustCompile(`"requestCountry":\{[^{}]{0,1000}?"id":"([A-Z]{2})"`)

	// YouTube: something to buy, not just the names of the components (900
	// KB), or the notice in its place; and the region (66 KB).
	reYouTubeOffer  = regexp.MustCompile(`"premiumPurchaseButtonRenderer":\{|"lpOfferCardViewModel":\{|` + youtubeRefusal)
	reYouTubeRegion = regexp.MustCompile(`"INNERTUBE_CONTEXT_GL":"([A-Z]{2})"`)

	// Disney+: the table of regions ends right before the visitor's (31 KB).
	reDisneyLocation = regexp.MustCompile(`"urlRegion":"[^"]{0,40}","location":"([A-Za-z]{2})"`)

	// TikTok: the region of its own object (112 KB); others in the page name
	// data centres.
	reTikTokRegion = regexp.MustCompile(`"webapp\.app-context":\{[^{}]{0,1000}?"region":"([A-Z]{2})"`)

	// Bing: the country of the address and the market shown (124 KB).
	reBingIP     = regexp.MustCompile(`window\._G=\{[^{}]{0,1000}?\bRevIpCC:"([A-Za-z]{2})"`)
	reBingMarket = regexp.MustCompile(`window\._G=\{[^{}]{0,1000}?\bRegion:"([A-Za-z]{2})"`)
)

const (
	geminiPage         = "boq_gemini-web-uiserver"
	netflixUnavailable = `data-uia="locally-unavailable"`
	netflixVideo       = `property="og:video"`
	youtubeRefusal     = `Premium is not available in your country`
	disneyRegions      = `"countriesConfig":`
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

// answered reports whether r is a page (200) of domain.
func answered(r unlockResp, domain string) bool {
	return r.Err == nil && r.Status == http.StatusOK && onDomain(r.final(), domain)
}

// traceLoc reads the loc= line of a Cloudflare trace response.
func traceLoc(r unlockResp) string {
	if r.Err != nil || r.Status != http.StatusOK {
		return ""
	}
	for line := range strings.Lines(r.Body) {
		if loc, ok := strings.CutPrefix(strings.TrimSpace(line), "loc="); ok {
			return loc
		}
	}
	return ""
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

func judgeChatGPT(rs []unlockResp) model.UnlockResult {
	api, web, app := rs[0], rs[1], rs[3]
	region := traceLoc(rs[2])
	webOK := answered(web, "chatgpt.com") && titleOf(web.Body) == "ChatGPT"

	if e, ok := apiErrorOf(api, http.StatusForbidden); ok && strings.Contains(e.Error.Code, "unsupported_country") {
		if webOK {
			return model.UnlockResult{Status: model.UnlockPartial, Region: region, Note: i18n.T("网页能打开，但接口提示所在地区不支持")}
		}
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("所在地区不支持")}
	}
	// Without a key, the API gets as far as asking for one.
	e, ok := apiErrorOf(api, http.StatusUnauthorized)
	apiOK := ok && e.Error.Type == "invalid_request_error"
	var res model.UnlockResult
	switch {
	case apiOK && webOK && chatGPTAppRefuses(app):
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("网页可用，手机 App 可能拒绝这个 IP")}
	case apiOK && webOK:
		res = model.UnlockResult{Status: model.UnlockYes}
	case apiOK && web.Status == http.StatusForbidden && !challenged(web):
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，网页拒绝访问（HTTP 403）")}
	case apiOK:
		res = settle(web)
	case webOK:
		res = settle(api)
	default:
		res = settle(api, web)
	}
	res.Region = region
	return res
}

// chatGPTAppRefuses reports whether the host of the phone app names the
// exit's network as the reason to refuse it. Its other refusal, of type
// "dc", is what this program gets everywhere.
func chatGPTAppRefuses(r unlockResp) bool {
	if r.Err != nil {
		return false
	}
	var refusal struct {
		Type string `json:"type"`
	}
	if json.Unmarshal([]byte(r.Body), &refusal) == nil && refusal.Type == "dc" {
		return false
	}
	return strings.Contains(r.Body, "disallowed ISP") || strings.Contains(r.Body, "VPN")
}

// ---- Claude ----

// claude.ai asks this program for a human check from any exit, so its 403
// says nothing about the region; the API does.
func judgeClaude(rs []unlockResp) model.UnlockResult {
	api, web := rs[0], rs[1]
	region := traceLoc(rs[2])
	e, ok := apiErrorOf(api, http.StatusUnauthorized)
	apiOK := ok && e.Error.Type == "authentication_error"
	var res model.UnlockResult
	switch {
	case claudeWebRefuses(web):
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}
	case claudeForbids(api) && api.Prev != nil && claudeForbids(*api.Prev):
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("接口拒绝了这个出口，可能是地区或 IP 不受支持")}
	case apiOK && answered(web, "claude.ai") && strings.Contains(titleOf(web.Body), "Claude"):
		res = model.UnlockResult{Status: model.UnlockYes}
	case apiOK && challenged(web):
		res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("网页可能先做人机验证")}
	case apiOK && web.Status == http.StatusForbidden:
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("接口可用，网页拒绝访问（HTTP 403）")}
	case apiOK:
		res = settle(web)
	case challenged(web) && api.Err == nil:
		res = settle(api) // the check hides nothing then
	default:
		res = settle(api, web)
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

func claudeWebRefuses(r unlockResp) bool {
	const page = "app-unavailable-in-region"
	if r.Err != nil || !onDomain(r.final(), "claude.ai") {
		return false
	}
	to := r.location()
	return strings.Contains(to.Path, page) && (onDomain(to, "claude.ai") || onDomain(to, "claude.com") || onDomain(to, "anthropic.com")) ||
		strings.HasPrefix(strings.ReplaceAll(strings.ToLower(titleOf(r.Body)), " ", "-"), page)
}

// ---- Gemini ----

func judgeGemini(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	const domain = "gemini.google.com"
	if r.Err == nil && onDomain(r.final(), domain) && strings.TrimSuffix(r.final().Path, "/") == "/unsupported" {
		return model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区不支持")}
	}
	if !answered(r, domain) || !strings.Contains(r.Body, geminiPage) {
		return settle(r)
	}
	region, served := found(reGeminiRegion, r.Body), found(reGeminiServed, r.Body)
	switch {
	case region == geminiChina:
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("中国大陆仅 Workspace 账号可用")}
	case served == "false" || geminiExcluded[region]:
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("所在地区可能不受支持")}
	case geminiRegions[region] || region == "" && served == "true":
		return model.UnlockResult{Status: model.UnlockYes, Region: region}
	case region != "":
		return model.UnlockResult{Status: model.UnlockUnknown, Region: region, Note: i18n.Tf("地区 %s 不在已知名单中", region)}
	}
	return settle(r)
}

// ---- Netflix ----

func judgeNetflix(rs []unlockResp) model.UnlockResult {
	const playable, unplayable = 1, 2
	var titles [3]int // licensed, licensed, original; 0 = not known
	var open []unlockResp
	for i, r := range rs {
		if titles[i] = netflixTitleState(r, playable, unplayable); titles[i] == 0 {
			open = append(open, r)
		}
	}
	var res model.UnlockResult
	switch {
	case titles[0] == playable || titles[1] == playable:
		res = model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("可看授权片，不只是自制剧")}
	case titles == [3]int{unplayable, unplayable, playable}:
		res = model.UnlockResult{Status: model.UnlockPartial, Note: i18n.T("只能看到自制剧")}
	case titles == [3]int{unplayable, unplayable, unplayable}:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("三部测试影片在这个地区都看不到")}
	default:
		res = settle(open...)
	}
	res.Region = netflixRegion(rs)
	return res
}

// netflixTitleState is playable, unplayable, or 0 when r shows neither: a
// title without a trailer lacks og:video, too.
func netflixTitleState(r unlockResp, playable, unplayable int) int {
	if !answered(r, "netflix.com") {
		return 0
	}
	switch available := found(reNetflixAvailable, r.Body); {
	case available == "true":
		return playable
	case available == "false", strings.Contains(r.Body, netflixUnavailable):
		return unplayable
	case strings.Contains(r.Body, netflixVideo):
		return playable
	}
	return 0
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
	at := r.final()
	region := found(reYouTubeRegion, r.Body)
	switch {
	case r.Err != nil:
		return settle(r)
	case onDomain(at, "google.cn"):
		return model.UnlockResult{Status: model.UnlockNo, Region: "CN", Note: i18n.T("跳转到了 google.cn")}
	case r.Status == http.StatusOK && strings.HasPrefix(at.Hostname(), "consent."):
		return model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("停在 Cookie 同意页，没看到 Premium 页面")}
	case !answered(r, "youtube.com"):
		return settle(r)
	case strings.Contains(r.Body, youtubeRefusal):
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("所在地区没有 Premium")}
	case reYouTubeOffer.MatchString(r.Body):
		return model.UnlockResult{Status: model.UnlockYes, Region: region}
	}
	res := settle(r)
	res.Region = region
	return res
}

// ---- Disney+ ----

func judgeDisney(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if r.Err != nil || !onDomain(r.final(), "disneyplus.com") {
		return settle(r)
	}
	// Where the visitor is; the region header and the address name the
	// edition shown.
	region := strings.ToUpper(r.Header.Get("Physical-Location"))
	if region == "" {
		region = strings.ToUpper(found(reDisneyLocation, r.Body))
	}
	if strings.Contains(r.final().Path, "/welcome/unavailable") || strings.Contains(strings.ToLower(titleOf(r.Body)), "not available in your region") {
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("所在地区尚未开通")}
	}
	res := settle(r)
	if regions := disneyTable(r.Body); r.Status == http.StatusOK && region != "" && regions != nil {
		if regions[region].Marketing != nil {
			res = model.UnlockResult{Status: model.UnlockYes}
		} else {
			res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("网站没有列出这个地区")}
		}
	}
	res.Region = region
	return res
}

type disneyRegion struct {
	Marketing *struct{} `json:"marketing"` // nil = not launched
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
	case path == "/hk/notfound" || ok && (region == "HK" || strings.Contains(r.Body, "hknotfound-page") || strings.Contains(r.Body, "tiktok.com/hk/notfound")):
		return model.UnlockResult{Status: model.UnlockNo, Region: "HK", Note: i18n.T("TikTok 不在香港提供服务")}
	case strings.HasSuffix(path, "/about") || strings.Contains(path, "/status") || strings.Contains(path, "landing"):
		return model.UnlockResult{Status: model.UnlockNo, Region: region, Note: i18n.T("转到了停用说明页，所在地区可能不提供")}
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
	status := 0
	if signup.Status != nil {
		status = *signup.Status
	}
	var res model.UnlockResult
	switch {
	case signup.Launched != nil && !*signup.Launched:
		res = model.UnlockResult{Status: model.UnlockNo, Note: i18n.T("所在地区尚未开通")}
	case signup.Launched != nil && status == 1:
		res = model.UnlockResult{Status: model.UnlockYes}
	case status == 320 || status == 120:
		res = model.UnlockResult{Status: model.UnlockUnknown, Note: i18n.T("可能被识别为代理，注册会受限")}
	default:
		res = settle(r)
	}
	res.Region = signup.Country
	return res
}

// ---- Google 搜索 ----

func judgeGoogle(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	to := r.location()
	switch {
	case r.Err != nil || challenged(r):
		return settle(r)
	case onDomain(to, "google.cn"):
		return model.UnlockResult{Status: model.UnlockPartial, Region: "CN", Note: i18n.T("跳转到了 google.cn")}
	case strings.HasPrefix(to.Hostname(), "consent.google."):
		return model.UnlockResult{Status: model.UnlockYes, Region: consentRegion(to), Note: i18n.T("要先处理 Cookie 提示")}
	case r.Truncated || r.BodyErr != nil || !answered(r, "google.com"): // the check could be further down
		return settle(r)
	}
	if title := titleOf(r.Body); title == "Google Search" || strings.HasSuffix(title, "- Google Search") {
		return model.UnlockResult{Status: model.UnlockYes, Note: i18n.T("没有要求人机验证")}
	}
	return settle(r)
}

// consentRegion is the country in the address of Google's cookie notice.
func consentRegion(u *url.URL) string {
	if gl := u.Query().Get("gl"); len(gl) == 2 {
		return gl
	}
	return ""
}

// ---- Bing ----

func judgeBing(rs []unlockResp) model.UnlockResult {
	r := rs[0]
	if answered(r, "cn.bing.com") {
		return model.UnlockResult{Status: model.UnlockPartial, Region: "CN", Note: i18n.T("跳转到国内版 cn.bing.com")}
	}
	region := found(reBingIP, r.Body)
	if region == "" {
		region = found(reBingMarket, r.Body)
	}
	region = strings.ToUpper(region)
	switch {
	case !answered(r, "bing.com") || region == "":
		return settle(r)
	case region == "CN":
		return model.UnlockResult{Status: model.UnlockPartial, Region: region, Note: i18n.T("国内版")}
	}
	return model.UnlockResult{Status: model.UnlockYes, Region: region, Note: i18n.T("国际版")}
}
