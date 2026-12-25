package probe

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

const (
	usualIP = "203.0.113.10"
	webIP   = "198.51.100.7"
)

func address(ip, country string) model.ExitAddress {
	a := model.ExitAddress{IP: ip}
	if country != "" {
		a.Place = &model.Place{Country: country}
	}
	return a
}

// service is a usable service whose website sees the exit as ip.
func service(name, ip, country string) model.UnlockResult {
	return model.UnlockResult{Service: name, Status: model.UnlockYes, Region: country, Evidence: []model.UnlockEvidence{
		{Kind: model.EvidenceExit, Host: "a.example", HTTP: 200, Millis: 98, IP: ip, Country: country, Colo: "SJC"}}}
}

// How the exit a website sees compares with the usual one: what the details
// say of it, and what stands under the tiles.
func TestWebExit(t *testing.T) {
	jp := address(usualIP, "JP")
	const differs = "网页从 198.51.100.7（美国）出去，常规出口是 203.0.113.10（日本）"
	for _, c := range []struct {
		name          string
		addrs         []model.ExitAddress
		ip, country   string // what the website saw
		change        func(s *state)
		detail, under string
	}{
		{"same", []model.ExitAddress{jp}, usualIP, "JP", nil, "与常规出口相同", ""},
		{"the second of the family", []model.ExitAddress{jp, address(webIP, "US")}, webIP, "US", nil, "与常规出口相同", ""},
		{"written in another way", []model.ExitAddress{address("2001:db8::a", "JP")}, "2001:0db8:0::A", "JP", nil, "与常规出口相同", ""},
		{"differs", []model.ExitAddress{jp, address("203.0.113.11", "HK")}, webIP, "US", nil, "与常规出口 203.0.113.10（日本）不同", differs},
		{"differs, of two families", []model.ExitAddress{address("2001:db8::a", "HK"), jp}, webIP, "US", nil, "与常规出口 203.0.113.10（日本）不同", differs},
		{"in the same country", []model.ExitAddress{jp}, webIP, "JP", nil, "与常规出口 203.0.113.10（日本）不同", "网页从 198.51.100.7（日本）出去，常规出口是 203.0.113.10（日本）"},
		{"countries not known", []model.ExitAddress{address(usualIP, "")}, webIP, "", nil, "与常规出口 203.0.113.10 不同", "网页从 198.51.100.7 出去，常规出口是 203.0.113.10"},
		{"another run", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.unlock.Round = 8 }, "与上次测到的 203.0.113.10 不同，两组不是同一次检测，出口可能已经变化", ""},
		{"another run, same", []model.ExitAddress{jp}, usualIP, "JP", func(s *state) { s.unlock.Round = 8 }, "与常规出口相同", ""},
		{"runs not known", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.unlock.Round, s.ip.Round = 0, 0 }, "与上次测到的 203.0.113.10 不同，两组不是同一次检测，出口可能已经变化", ""},
		{"no IPv4", []model.ExitAddress{address("2001:db8::a", "JP")}, webIP, "US", nil, "出口 IP 没有测到 IPv4 地址，无法比较", ""},
		{"no IPv6", []model.ExitAddress{jp}, "2001:db8::b", "US", nil, "出口 IP 没有测到 IPv6 地址，无法比较", ""},
		{"no address", nil, webIP, "US", nil, "出口 IP 没有测到 IPv4 地址，无法比较", ""},
		{"services out of date", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.unlock.Stale = "x" }, "", ""},
		{"exit out of date", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.ip.Stale = "x" }, "", ""},
		{"services running", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.unlock.Running = true }, "", ""},
		{"exit running", []model.ExitAddress{jp}, webIP, "US", func(s *state) { s.ip.Running = true }, "", ""},
		{"no report on the exit", nil, webIP, "US", func(s *state) { s.hasIP = false }, "", ""},
	} {
		s := state{hasIP: true, ip: model.IPReport{Round: 7, Addresses: c.addrs},
			hasUnlock: true, unlock: model.UnlockReport{Round: 7, Done: 1, Results: []model.UnlockResult{service("Claude", c.ip, c.country)}}}
		if c.change != nil {
			c.change(&s)
		}
		rows := s.unlockGroup().rows
		place := ""
		if c.country != "" {
			place = countryText(c.country)
		}
		if got, want := rows[0].evidence[0], (kv{k: "网页出口", v: join(c.ip, place, "SJC 机房", c.detail, "98 ms")}); got != want {
			t.Errorf("%s: %+v, want %+v", c.name, got, want)
		}
		under := ""
		for _, r := range reasons(rows) {
			if !r.aside {
				t.Errorf("%s: %+v is not aside", c.name, r)
			}
			under += r.who(10) + "：" + r.why
		}
		if want := strings.TrimSuffix("Claude："+c.under, "Claude："); under != want {
			t.Errorf("%s: under the tiles %q, want %q", c.name, under, want)
		}
	}

	// Services with the same exit share a line, after all else that is said,
	// their own notes included.
	claude := service("Claude", webIP, "US")
	claude.Note = "网页对检测程序要求人机验证，未确认能否打开"
	s := state{hasIP: true, ip: model.IPReport{Round: 7, Addresses: []model.ExitAddress{jp}}, hasUnlock: true,
		unlock: model.UnlockReport{Round: 7, Done: 4, Results: []model.UnlockResult{service("ChatGPT", webIP, "US"), claude, service("X", "198.51.100.8", "US"),
			{Service: "Netflix", Status: model.UnlockPartial, Note: "只能看到自制剧"}}}}
	var got []string
	for _, r := range reasons(s.unlockGroup().rows) {
		got = append(got, r.who(4)+"："+r.why)
	}
	if want := []string{"Netflix：只能看到自制剧", "Claude：" + claude.Note, "ChatGPT、Claude：" + differs,
		"X：网页从 198.51.100.8（美国）出去，常规出口是 203.0.113.10（日本）"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// Another exit of a website is only told: verdicts, counts and tags are as
// with the usual one.
func TestWebExitChangesNothing(t *testing.T) {
	api, p, _, _ := open(t, 1180, 1100)
	api.ShowProbe(node, fake.ProbeWebExit)
	other := p.read()
	usual := other
	usual.unlock.Results = slices.Clone(usual.unlock.Results)
	for i, r := range usual.unlock.Results {
		ev := slices.Clone(r.Evidence)
		for j := range ev {
			if ev[j].Kind == model.EvidenceExit {
				ev[j].IP = usual.ip.Addresses[0].IP
			}
		}
		usual.unlock.Results[i].Evidence = ev
	}
	a, b := other.unlockGroup(), usual.unlockGroup()
	if x, y := len(reasons(a.rows)), len(reasons(b.rows)); x != y+1 {
		t.Fatalf("%d and %d remarks under the tiles", x, y)
	}
	if x, y := other.verdict(), usual.verdict(); !reflect.DeepEqual(x, y) {
		t.Errorf("the verdict: %+v\n%+v", x, y)
	}
	if a.title != b.title || a.hint != b.hint || a.aside() != b.aside() || a.stale != b.stale || a.warn != b.warn {
		t.Errorf("the title: %+v\n%+v", a, b)
	}
	for i, r := range a.rows {
		if u := b.rows[i]; r.dot != u.dot || r.label() != u.label() || r.tileText() != u.tileText() || r.fine != u.fine || r.why != u.why || r.opens() != u.opens() {
			t.Errorf("%+v\n%+v", r, u)
		}
	}
}

// What each request got, in words.
func TestEvidenceText(t *testing.T) {
	for _, c := range []struct {
		group string
		e     model.UnlockEvidence
		want  string
	}{
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceAPI, Host: "api.a.example", Status: model.UnlockYes, HTTP: 401, Millis: 340}, "放行 · HTTP 401 · 340 ms · api.a.example"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceAPI, Host: "a", Status: model.UnlockNo, Note: "可能是地区或 IP 不受支持", HTTP: 403, Millis: 1, Retried: true}, "重试后拒绝 · 可能是地区或 IP 不受支持 · HTTP 403 · 1 ms · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockYes, HTTP: 200}, "能打开 · HTTP 200 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockReachable, HTTP: 200}, "能打开 · HTTP 200 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockNo, Note: "拒绝", HTTP: 451}, "拒绝 · HTTP 451 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockPartial}, "部分可用 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockChallenge, Note: "网站要求人机验证", HTTP: 403}, "需要验证 · 网站要求人机验证 · HTTP 403 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockError, Note: "超时", Millis: 10000}, "失败 · 超时 · 10000 ms · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceLicensed, Host: "a", Status: model.UnlockNo, HTTP: 200}, "不可看 · HTTP 200 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceOriginal, Host: "a", Status: model.UnlockYes, HTTP: 200}, "可看 · HTTP 200 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceApp, Host: "a", HTTP: 403}, "没有提示拒绝这个 IP · HTTP 403 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceApp, Host: "a", Status: model.UnlockUnknown, Note: "可能拒绝这个 IP", HTTP: 403}, "无法判断 · 可能拒绝这个 IP · HTTP 403 · a"},
		{groupUnlock, model.UnlockEvidence{Kind: model.EvidenceExit, Host: "a", Status: model.UnlockUnknown, Note: "没有给出出口地址", HTTP: 200, Country: "US"}, "无法判断 · 没有给出出口地址 · 美国 · HTTP 200 · a"},
		{groupReach, model.UnlockEvidence{Kind: model.EvidenceAPI, Host: "a", Status: model.UnlockReachable, HTTP: 401}, "能连上 · HTTP 401 · a"},
		{groupReach, model.UnlockEvidence{Kind: model.EvidenceWeb, Host: "a", Status: model.UnlockNo, Note: "疑似地区受限", HTTP: 302}, "拒绝 · 疑似地区受限 · HTTP 302 · a"},
	} {
		if got := evidenceText(c.group, c.e, webExit{}); got != c.want {
			t.Errorf("%+v: %q, want %q", c.e, got, c.want)
		}
	}
}

// The report has under the table what each verdict rests on.
func TestReportEvidence(t *testing.T) {
	api, p, _, _ := open(t, 1180, 1100)
	setChecks(t, api.Fake, model.ProbeSettings{MoreServices: true})
	api.ShowProbe(node, fake.ProbeWebExit)
	rep := p.reportOf(node, true)
	last := 0
	for _, s := range []string{
		"## 服务解锁", "| Bing | ", "\n\n### ChatGPT\n\n- 接口: 放行 · HTTP 401 · ", "- 手机 App: 没有提示拒绝这个 IP · HTTP 403 · ",
		"\n\n### Claude\n\n- 接口: 放行 · HTTP 401 · ", " · api.anthropic.com\n- 网页: 需要验证 · 网站要求人机验证 · HTTP 403 · ",
		"- 网页出口: 104.28.157.42 · 美国 · LAX 机房 · 与常规出口 45.76.211.38（", "不同 · ",
		"\n\n> 接口没有回显地址，它的出口可能与网页不同。\n", "\n> 没有登录时，接口正常返回 401。\n",
		"\n\n### Netflix\n\n- 授权片 1: 不可看", "- 授权片 2: 不可看", "- 自制剧: 可看",
		"## 更多服务", "\n\n### GitHub\n\n- 网页: 能连上 · HTTP 200 · ", " · github.com\n",
	} {
		i := strings.Index(rep[last:], s)
		if i < 0 {
			t.Fatalf("%q is missing or out of order:\n%s", s, rep)
		}
		last += i
	}
	// Nothing was asked yet, or it was stopped before: nothing to say.
	api.ShowProbe(node, fake.ProbeInProgress)
	if err := api.StopProbe(); err != nil {
		t.Fatal(err)
	}
	if rep := p.reportOf(node, true); strings.Contains(rep, "### Bing") || !strings.Contains(rep, "### Netflix") {
		t.Errorf("stopped:\n%s", rep)
	}
}

// In English the country is in the language's own brackets.
func TestWebExitEnglish(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	i18n.SetLang(i18n.EN)
	w := webExit{ip: webIP, country: "US", match: webDiffers, usual: usualIP, place: "JP"}
	if got := webReasons([]row{{name: "Claude", web: w}})[0].why; got != "the website is reached from 198.51.100.7 (US), the usual exit is 203.0.113.10 (JP)" {
		t.Errorf("%q", got)
	}
}

// A service with something to see of its check opens it under its row of tiles:
// one at a time in each group, by the mouse, a finger or the keyboard, without
// asking anything. A run takes it away and brings it back.
func TestServiceDetails(t *testing.T) {
	for _, phone := range []bool{false, true} {
		w, form := 1180, env.FormDesktop
		if phone {
			w, form = 390, env.FormPhone
		}
		api, p, _, tt := open(t, w, 5000)
		checks := online
		checks.MoreServices = true
		setChecks(t, api.Fake, checks)
		p.e.SetForm(form)
		tt.Frame()
		// opened are the services that say they are open, checked against what
		// the page shows of them.
		opened := func() string {
			t.Helper()
			var names []string
			for _, g := range []group{p.read().unlockGroup(), p.read().reachGroup()} {
				for _, r := range g.rows {
					a, ok := tile(tt, r)
					if !ok {
						t.Fatalf("phone %v: no tile %q", phone, r.label())
					}
					if can := len(r.evidence) > 0; a.Focusable != can {
						t.Errorf("phone %v: %s, with details %v, takes the focus: %v", phone, r.id, can, a.Focusable)
					}
					if len(r.evidence) > 0 && (a.Bounds.H < env.TouchSize || a.Bounds.W < env.TouchSize) {
						t.Errorf("phone %v: %s is %+v", phone, r.id, a.Bounds)
					}
					if a.Expanded {
						names = append(names, r.name)
					}
					if n := count(tt, r.name); a.Expanded != (n == 2) { // its tile's and its details'
						t.Errorf("phone %v: %s, open %v, is named %d times", phone, r.id, a.Expanded, n)
					}
					if a.Expanded {
						for _, d := range r.evidence {
							want(t, tt, d.k, d.v)
						}
						want(t, tt, r.evidenceNotes...)
					}
				}
			}
			return strings.Join(names, " ")
		}
		check := func(what, names string) {
			t.Helper()
			settle(tt)
			if got := opened(); got != names {
				t.Errorf("phone %v: %s: %q open, want %q", phone, what, got, names)
			}
		}
		press := func(id string) {
			t.Helper()
			click(t, tt, find(t, p, id).label())
		}

		check("before a check", "")
		if err := tt.Click("Claude · 未检测 · 所在地区能否使用"); err == nil {
			check("Claude pressed before a check", "")
		}
		api.ShowProbe(node, fake.ProbeInProgress) // the first four are there
		check("in a run", "")
		press("unlock:Netflix")
		check("in a run, Netflix pressed", "Netflix")
		_ = tt.Click(find(t, p, "unlock:TikTok").label())
		check("one still out pressed", "Netflix")

		api.ShowProbe(node, fake.ProbeWebExit)
		check("the results", "Netflix")
		press("unlock:Claude") // in the row of Netflix, on a computer
		check("another", "Claude")
		want(t, tt, "网页出口", "接口没有回显地址，它的出口可能与网页不同。", "没有登录时，接口正常返回 401。")
		claude, _ := tile(tt, find(t, p, "unlock:Claude"))
		spotify, _ := tile(tt, find(t, p, "unlock:Spotify"))
		note, _ := tt.Find("没有登录时，接口正常返回 401。")
		if note.Y < claude.Bounds.Y+claude.Bounds.H || note.Y+note.H > spotify.Bounds.Y {
			t.Errorf("phone %v: the details at %+v are not between the rows %+v and %+v", phone, note, claude.Bounds, spotify.Bounds)
		}
		press("unlock:Spotify") // in another row
		check("another row", "Spotify")
		press("reach:npm")
		check("the other group", "Spotify npm")
		press("unlock:Spotify")
		check("pressed again", "npm")

		// The keyboard: the focus is where the last press was.
		tt.Key(0, ui.KeyEnter)
		check("Enter", "Spotify npm")
		tt.Key(0, ui.KeySpace)
		check("Space", "npm")
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Key(0, ui.KeySpace)
		check("Space on the one before", "TikTok npm")

		// Out of date it still opens.
		api.ShowProbe(node, fake.ProbeStale)
		check("out of date", "TikTok npm")
		press("unlock:ChatGPT")
		check("out of date, another", "ChatGPT npm")

		// Another exit has the same open; leaving the page leaves them.
		p.target = other
		tt.Frame()
		check("another exit", "")
		p.target = ""
		p.Hidden()
		check("back", "ChatGPT npm")

		if len(api.made) != 0 {
			t.Fatalf("phone %v: asked: %q", phone, api.made)
		}
		if phone {
			continue
		}
		// While the service has nothing to show of it, neither has the page.
		api.ShowProbe(node, fake.ProbeNotRun)
		check("no results", "")
		api.ShowProbe(node, fake.ProbeOneAddress)
		check("results again", "ChatGPT npm")
	}
}
