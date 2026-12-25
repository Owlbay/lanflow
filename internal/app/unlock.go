package app

import (
	"net/http"
	"regexp"
	"time"

	"lanflow/internal/model"
)

// 服务解锁 (probe.go): can an exit use the streaming and AI services people
// switch nodes for? Every service is one entry of unlockChecks: the requests
// to make through the exit and a judge that turns the responses into a
// verdict. The checks are plain HTTP; nothing logs in and no account is
// touched, so they say how a site treats the exit, not whether an account
// works. They run only when the user asks (probe.go).
//
// A judge calls a service usable, partly usable or unusable only on a mark
// of the service's own, and leaves everything else to settle
// (unlock_common.go), which does so for a refusal on legal grounds alone. A
// status such as 200 is no mark: a login page of the network answers so, too.
//
//	unlock.go         the table: what is asked of whom
//	unlock_judges.go  the marks and the judges
//	unlock_data.go    what goes out of date: titles, lists of regions
//	unlock_common.go  the verdicts common to all services (reach.go as well)
//	unlock_run.go     making the requests

const (
	unlockTimeout   = 15 * time.Second // one service with all its requests
	unlockRetryWait = time.Second      // before the one retry a request may have
	unlockBodyMax   = 256 << 10        // of a body, unless the request says otherwise
	unlockBrowserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

	// unlockParallel is how many services of this table are asked at once.
	// With five, no more than about a dozen requests are under way (ChatGPT
	// makes four, Claude and Netflix three), near the ten there were when
	// each service made one at a time; the long pages would otherwise share
	// a slow node's bandwidth until none of them arrives in time. The time
	// of a service starts when its turn comes, and two turns fit into
	// probeUnlockTimeout.
	unlockParallel = 5
)

// unlockReq is one request of a check.
type unlockReq struct {
	Method     string // "" = GET
	URL        string
	Kind       string // what it is about (model.Evidence…)
	Headers    map[string]string
	NoRedirect bool // stop at the first response (judge its location)
	// Max is how much of the body is read at most, decompressed; 0 =
	// unlockBodyMax. The marks end the reading earlier, once each of them was
	// found. A mark matches at most unlockMarkMax bytes.
	Max   int
	Marks []*regexp.Regexp
	// Cookies keeps the cookies set on the way through the redirects of this
	// one request, and only those.
	Cookies bool
	// Retry says of a response that the request is to be made once more; nil
	// = never. The second response counts.
	Retry func(r unlockResp) bool
	// Says is what a response says by the service's own marks, which the
	// judge goes by as well; ok false = it has none. Only the requests of a
	// service that makes several need it, but for the trace (requestEvidence).
	Says func(r unlockResp) (v model.UnlockResult, ok bool)
}

// unlockResp is what a request got back. Err set means no response. BodyErr
// (it broke off) and Truncated (Max was reached before all marks were found)
// mean that Body is only a part, in which a missing mark says nothing.
type unlockResp struct {
	Status    int
	Header    http.Header
	Body      string
	FinalURL  string // after redirects (the request URL with NoRedirect)
	Err       error
	BodyErr   error
	Truncated bool
	Millis    int         // from sending the request to the end of reading, 0 = not sent
	Prev      *unlockResp // the first response, when this is the second
}

// unlockCheck is one service: the requests, made at the same time, and the
// judge. The judge sees one unlockResp per request and fills Status, Region
// and Note; runServices adds Service, Millis and Evidence and turns the
// region, which the judge takes as the site writes it (JPN, UK), into an ISO
// alpha-2 code.
type unlockCheck struct {
	Name  string
	Reqs  []unlockReq
	Judge func(rs []unlockResp) model.UnlockResult
}

var (
	browser        = map[string]string{"User-Agent": unlockBrowserUA}
	browserEnglish = map[string]string{"User-Agent": unlockBrowserUA, "Accept-Language": "en"}
	// SOCS skips the cookie notice that the EU gets instead of Google's pages.
	browserSOCS = map[string]string{"User-Agent": unlockBrowserUA, "Accept-Language": "en", "Cookie": "SOCS=CAI"}
)

// unlockChecks is the service table, in display order.
var unlockChecks = []unlockCheck{
	{
		Name: "ChatGPT",
		Reqs: []unlockReq{
			{Kind: model.EvidenceAPI, URL: "https://api.openai.com/v1/models", Retry: serverFailed, Says: openAISays},
			{Kind: model.EvidenceWeb, URL: "https://chatgpt.com/", Headers: browser, Max: 64 << 10, Marks: marks(reTitle), Retry: serverFailed, Says: chatGPTSays},
			{Kind: model.EvidenceExit, URL: "https://chatgpt.com/cdn-cgi/trace"},
			{Kind: model.EvidenceApp, URL: "https://ios.chat.openai.com/", Headers: browser, Says: chatGPTAppSays},
		},
		Judge: judgeChatGPT,
	},
	{
		Name: "Claude",
		Reqs: []unlockReq{
			{Kind: model.EvidenceAPI, URL: "https://api.anthropic.com/v1/models", Retry: func(r unlockResp) bool { return serverFailed(r) || claudeForbids(r) }, Says: anthropicSays},
			{Kind: model.EvidenceWeb, URL: "https://claude.ai/", Headers: browser, NoRedirect: true, Max: 16 << 10, Marks: marks(reTitle), Retry: serverFailed, Says: claudeSays},
			{Kind: model.EvidenceExit, URL: "https://claude.ai/cdn-cgi/trace"},
		},
		Judge: judgeClaude,
	},
	{
		Name:  "Gemini",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://gemini.google.com/", Headers: browserSOCS, Max: 2 << 20, Marks: marks(reGeminiRegion), Retry: serverFailed}},
		Judge: judgeGemini,
	},
	{
		Name:  "Netflix",
		Reqs:  []unlockReq{netflixTitle(model.EvidenceLicensed, netflixLicensed1), netflixTitle(model.EvidenceLicensed, netflixLicensed2), netflixTitle(model.EvidenceOriginal, netflixOriginal)},
		Judge: judgeNetflix,
	},
	{
		Name:  "YouTube Premium",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://www.youtube.com/premium?hl=en", Headers: browserSOCS, Max: 2 << 20, Marks: marks(reYouTubeOffer), Retry: serverFailed}},
		Judge: judgeYouTube,
	},
	{
		Name:  "Disney+",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://www.disneyplus.com/", Headers: browserEnglish, Max: 64 << 10, Marks: marks(reDisneyLocation), Retry: serverFailed}},
		Judge: judgeDisney,
	},
	{
		Name:  "TikTok",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://www.tiktok.com/explore", Headers: browserEnglish, Marks: marks(reTikTokRegion), Retry: serverFailed}},
		Judge: judgeTikTok,
	},
	{
		Name:  "Spotify",
		Reqs:  []unlockReq{{Kind: model.EvidenceAPI, URL: "https://spclient.wg.spotify.com/signup/public/v1/account?validate=1", Max: 64 << 10, Retry: serverFailed}},
		Judge: judgeSpotify,
	},
	{
		// Not retried: asking again makes a check by Google more likely.
		Name:  "Google 搜索",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://www.google.com/search?q=lanflow", Headers: browserEnglish, NoRedirect: true, Marks: marks(reGoogleResults)}},
		Judge: judgeGoogle,
	},
	{
		Name:  "Bing",
		Reqs:  []unlockReq{{Kind: model.EvidenceWeb, URL: "https://www.bing.com/", Headers: browser, Marks: marks(reBingIP), Cookies: true, Retry: serverFailed}},
		Judge: judgeBing,
	},
}

func marks(res ...*regexp.Regexp) []*regexp.Regexp { return res }

func netflixTitle(kind, id string) unlockReq {
	return unlockReq{
		Kind: kind, URL: "https://www.netflix.com/title/" + id, Headers: browserEnglish,
		Max: 1536 << 10, Marks: marks(reNetflixAvailable, reNetflixCountry), Retry: serverFailed, Says: netflixSays,
	}
}
