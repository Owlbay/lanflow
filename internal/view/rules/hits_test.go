package rules

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// coreAPI is a service whose core reports the rules of a real one: in the
// core's spelling, at the positions the config gave them, with hits that
// grow each time they are fetched.
type coreAPI struct {
	*fake.Fake

	mu        sync.Mutex
	rules     []model.Rule
	custom    []model.CustomRule
	grow      map[int]int64 // hits added by each fetch, by index
	refreshes int
	reads     int
	block     chan struct{} // a fetch waits for it, nil = no
	fns       []func(app.Topic)
	match     model.RuleMatch
}

func (a *coreAPI) Rules() []model.Rule {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reads++
	return append([]model.Rule(nil), a.rules...)
}

func (a *coreAPI) CustomRules() []model.CustomRule {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]model.CustomRule(nil), a.custom...)
}

func (a *coreAPI) OnChange(fn func(app.Topic)) func() {
	a.fns = append(a.fns, fn)
	return a.Fake.OnChange(fn)
}

func (a *coreAPI) emit(t app.Topic) {
	for _, fn := range a.fns {
		fn(t)
	}
}

func (a *coreAPI) RefreshRules() {
	if a.block != nil {
		<-a.block
	}
	a.mu.Lock()
	a.refreshes++
	for i := range a.rules {
		if n := a.grow[a.rules[i].Index]; n > 0 {
			a.rules[i].HitCount += n
			a.rules[i].HitAt = time.Now()
		}
	}
	a.mu.Unlock()
	if len(a.grow) > 0 {
		a.emit(app.TopicRuleHits)
	}
}

func (a *coreAPI) TestRule(string) (model.RuleMatch, error) { return a.match, nil }

func (a *coreAPI) set(rules []model.Rule) {
	a.mu.Lock()
	a.rules = rules
	a.mu.Unlock()
}

func (a *coreAPI) counts() (refreshes, reads int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refreshes, a.reads
}

// newCoreAPI has a Tailscale rule before the custom ones, two custom rules
// of the same content and different targets, and one the user typed in
// capitals.
func newCoreAPI() *coreAPI {
	return &coreAPI{
		Fake: fake.NewInstant(),
		custom: []model.CustomRule{
			{ID: "a", Type: "DOMAIN", Payload: "x.com", Target: "节点选择"},
			{ID: "b", Type: "DOMAIN", Payload: "x.com", Target: "DIRECT"},
			{ID: "c", Type: "DOMAIN-SUFFIX", Payload: "OpenAI.com", Target: "节点选择"},
			{ID: "d", Type: "PROCESS-NAME", Payload: "Steam", Target: "DIRECT"},
		},
		rules: []model.Rule{
			{Index: 0, Type: "IPCIDR", Payload: "100.64.0.0/10", Proxy: "Tailscale", Size: -1, HitCount: 700},
			{Index: 1, Type: "Domain", Payload: "x.com", Proxy: "节点选择", Size: -1, Custom: true, CustomID: "a", HitCount: 91},
			{Index: 2, Type: "Domain", Payload: "x.com", Proxy: "DIRECT", Size: -1, Custom: true, CustomID: "b", HitCount: 42},
			{Index: 3, Type: "DomainSuffix", Payload: "openai.com", Proxy: "节点选择", Size: -1, Custom: true, CustomID: "c", HitCount: 128},
			{Index: 4, Type: "DomainSuffix", Payload: "google.com", Proxy: "节点选择", Size: -1, HitCount: 5},
			{Index: 5, Type: "Match", Proxy: "节点选择", Size: -1},
		},
	}
}

// eachLayout runs fn with the page on the desktop and on a phone.
func eachLayout(t *testing.T, fn func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester)) {
	for _, phone := range []bool{false, true} {
		t.Run(fmt.Sprintf("phone=%v", phone), func(t *testing.T) {
			api := newCoreAPI()
			e, _ := testEnv(api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
			p := New(e)
			w, h := 1000, 800
			if phone {
				w, h = 390, 1400
			}
			fn(t, api, p, newTester(p, w, h))
		})
	}
}

// hasPart reports whether a text on the page contains s.
func hasPart(tt *ui.Tester, s string) bool {
	return strings.Contains(strings.Join(tt.Texts(), "\n"), s)
}

// hasHits reports whether a rule shows n hits, "1,128": on the desktop in its
// column, on a phone in a line, there with when the last was if ago is given.
func hasHits(tt *ui.Tester, n string, ago ...string) bool {
	texts := tt.Texts()
	if len(ago) > 0 && hasPart(tt, "命中 "+n+" · "+ago[0]) {
		return true
	}
	for i, s := range texts {
		if len(ago) == 0 && strings.Contains(s, "命中 "+n) {
			return true
		}
		if s == n && (len(ago) == 0 || i+1 < len(texts) && texts[i+1] == ago[0]) {
			return true
		}
	}
	return false
}

func TestCustomHitsByID(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		for _, want := range []string{"91", "42", "128", "0"} {
			if !hasHits(tt, want) {
				t.Errorf("no %q: %q", want, tt.Texts())
			}
		}
		// The rule the app put first is shown with the subscription's.
		if pos := p.subRows(p.rules); len(pos) != 3 || p.rules[pos[0]].Index != 0 || !hasPart(tt, "100.64.0.0/10") {
			t.Errorf("subscription rules: %v", pos)
		}
	})
}

func TestHitsRefreshWhileShown(t *testing.T) {
	for _, phone := range []bool{false, true} {
		t.Run(fmt.Sprintf("phone=%v", phone), func(t *testing.T) {
			api := newCoreAPI()
			api.grow = map[int]int64{3: 1000, 4: 10}
			e, _ := testEnv(api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = api, phone, phone, phone
			p := New(e)
			shown := true
			w, h := 1000, 800
			if phone {
				w, h = 390, 1400
			}
			tt := ui.NewTester(func(c *ui.Context) {
				if shown {
					p.View(c)
				}
			}, w, h)
			want := func(refreshes int, hits string) {
				t.Helper()
				if n, _ := api.counts(); n != refreshes {
					t.Fatalf("%d fetches, want %d", n, refreshes)
				}
				if hits != "" && !hasHits(tt, hits) {
					t.Fatalf("no 命中 %s: %q", hits, tt.Texts())
				}
			}
			want(1, "1,128") // at once
			tt.Frame()
			tt.Advance(9 * time.Second)
			want(1, "1,128")
			tt.Advance(time.Second + 50*time.Millisecond)
			want(2, "2,128")
			tt.Advance(20 * time.Second)
			want(4, "4,128")

			// Another page is shown: no more fetches; back, one at once.
			p.Hidden()
			shown = false
			tt.Frame()
			tt.Advance(time.Minute)
			want(4, "")
			shown = true
			tt.Frame()
			want(5, "5,128")
			// So it is after a short look elsewhere.
			p.Hidden()
			tt.Frame()
			want(6, "6,128")

			// The window is out of sight.
			tt.SetWindowHidden(true)
			tt.Advance(time.Minute)
			want(6, "")
			tt.SetWindowHidden(false)
			tt.Advance(time.Second)
			want(7, "7,128")

			// The core stops, and starts again.
			if err := api.StopCore(); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(time.Minute)
			want(7, "")
			if err := api.StartCore(); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			want(8, "8,128")
		})
	}
}

// The fetch is a call to the service's process: a slow one must not hold
// the window, nor pile up.
func TestHitsRefreshOffUIThread(t *testing.T) {
	api := newCoreAPI()
	api.block = make(chan struct{})
	e, _ := testEnv(api.Fake)
	e.API = api
	var wg sync.WaitGroup
	started := 0
	e.Run = func(job func() error, _ string) {
		started++
		wg.Go(func() { _ = job() })
	}
	p := New(e)
	tt := newTester(p, 1000, 800)
	tt.Advance(35 * time.Second)
	if !hasHits(tt, "128") || started != 1 {
		t.Fatalf("%d fetches started, want 1; %q", started, tt.Texts())
	}
	close(api.block)
	wg.Wait()
	tt.Advance(10 * time.Second)
	wg.Wait()
	if n, _ := api.counts(); n != 2 {
		t.Fatalf("%d fetches after the slow one, want 2", n)
	}
}

func TestEmptyRulesReadKeepsList(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		full := api.Rules()
		api.set(nil)
		api.emit(app.TopicRules)
		_, before := api.counts()
		for range 20 {
			tt.Frame()
		}
		if _, n := api.counts(); n != before+1 {
			t.Fatalf("read %d times in 20 frames, want 1", n-before)
		}
		if !hasHits(tt, "128") || !hasPart(tt, "google.com") {
			t.Fatalf("the last list is gone: %q", tt.Texts())
		}
		full[3].HitCount = 129
		api.set(full)
		tt.Advance(emptyRetry + 50*time.Millisecond)
		if !hasHits(tt, "129") {
			t.Fatalf("not read again: %q", tt.Texts())
		}
		if _, n := api.counts(); n != before+2 {
			t.Fatalf("read %d times, want 2", n-before)
		}
	})
}

// Nothing changes, and still 「刚刚」 grows old.
func TestHitTimesMoveOn(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		rules := api.Rules()
		rules[3].HitAt = time.Now().Add(-time.Minute + 2*time.Second)
		api.set(rules)
		api.emit(app.TopicRules)
		tt.Frame()
		if !hasHits(tt, "128", "刚刚") {
			t.Fatalf("hit just now: %q", tt.Texts())
		}
		time.Sleep(time.Until(rules[3].HitAt.Add(time.Minute + 10*time.Millisecond)))
		tt.Advance(time.Minute)
		if !hasHits(tt, "128", "1 分钟前") {
			t.Fatalf("a minute later: %q", tt.Texts())
		}
	})
}

func openResult(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester, m model.RuleMatch) {
	t.Helper()
	api.match = m
	p.testOpen, p.testHost = true, m.Host
	p.runTest()
	tt.Frame()
	tt.Advance(time.Second) // a phone's sheet is in place
	tt.Frame()
	if !tt.HasText(fmt.Sprintf("规则 #%d", m.RuleIndex+1)) {
		t.Fatalf("no result: %q", tt.Texts())
	}
}

// Two custom rules of the same content: the jump goes to the one that
// matched.
func TestJumpToSecondOfSameContent(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		p.filter, p.query = 2, "google"
		openResult(t, api, p, tt, model.RuleMatch{Host: "x.com", RuleIndex: 2, Rule: "Domain,x.com", Custom: true, CustomID: "b", Policy: "DIRECT"})
		if err := tt.Click("规则 #3"); err != nil {
			t.Fatal(err)
		}
		if p.testOpen || p.filter != 0 || p.query != "" || !p.isCustomHighlighted("b") || p.isCustomHighlighted("a") {
			t.Fatalf("open=%v filter=%d query=%q highlight=%q", p.testOpen, p.filter, p.query, p.highlightCustomID)
		}
		// Written by the user in capitals, reported in the core's spelling.
		openResult(t, api, p, tt, model.RuleMatch{Host: "openai.com", RuleIndex: 3, Rule: "DomainSuffix,openai.com", Custom: true, CustomID: "c", Policy: "节点选择"})
		if err := tt.Click("规则 #4"); err != nil {
			t.Fatal(err)
		}
		if p.testOpen || !p.isCustomHighlighted("c") {
			t.Fatalf("open=%v highlight=%q", p.testOpen, p.highlightCustomID)
		}
	})
}

// The custom rule's row scrolls into view.
func TestJumpScrollsCustomList(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		tt.SetSize(int(map[bool]int{false: 1000, true: 390}[p.e.Phone]), 700)
		api.custom, api.rules = nil, nil
		for i := range 30 {
			id := fmt.Sprintf("r%d", i)
			api.custom = append(api.custom, model.CustomRule{ID: id, Type: "DOMAIN", Payload: id + ".com", Target: "DIRECT"})
			api.rules = append(api.rules, model.Rule{Index: i, Type: "Domain", Payload: id + ".com", Proxy: "DIRECT", Size: -1, Custom: true, CustomID: id})
		}
		api.rules = append(api.rules, model.Rule{Index: 30, Type: "Match", Proxy: "DIRECT", Size: -1})
		api.emit(app.TopicRules)
		tt.Frame()
		inView := func() bool {
			r, ok := tt.Find("r25.com")
			box, _ := tt.Find("自定义规则")
			top, bottom := box.Y, float32(700)
			if !p.e.Phone { // the section takes at most 40 % of the page
				bottom = 420
			}
			return ok && r.Y > top && r.Y+r.H < bottom
		}
		if inView() {
			t.Fatal("the row is in view before the jump")
		}
		openResult(t, api, p, tt, model.RuleMatch{Host: "r25.com", RuleIndex: 25, Rule: "Domain,r25.com", Custom: true, CustomID: "r25", Policy: "DIRECT"})
		if err := tt.Click("规则 #26"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.e.Phone {
			if r, ok := tt.Find("r25.com"); !ok || r.Y < 0 || r.Y+r.H > 700 {
				t.Fatalf("not in view: %v %v", r, ok)
			}
			return
		}
		if !inView() {
			r, ok := tt.Find("r25.com")
			t.Fatalf("not in view: %v %v", r, ok)
		}
	})
}

const testAgain = "规则已变化，请重新测试。"

// A result is worth nothing once the rules are others: #N is another rule.
func TestResultDroppedWhenRulesChange(t *testing.T) {
	google := model.RuleMatch{Host: "google.com", RuleIndex: 4, Rule: "DomainSuffix,google.com", Policy: "节点选择"}
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		openResult(t, api, p, tt, google)
		// New hits and a rule disabled leave the rules as they are.
		rules := api.Rules()
		rules[4].HitCount++
		rules[0].Disabled = true
		api.set(rules)
		api.emit(app.TopicRules)
		tt.Frame()
		if !tt.HasText("规则 #5") || tt.HasText(testAgain) {
			t.Fatalf("result dropped without a change: %q", tt.Texts())
		}
		// Leaving the page and coming back does not change them either,
		// even when the first read fails.
		p.Hidden()
		rules = api.Rules()
		api.set(nil)
		tt.Frame()
		api.set(rules)
		tt.Advance(emptyRetry + 50*time.Millisecond)
		if !tt.HasText("规则 #5") {
			t.Fatalf("result dropped by leaving the page: %q", tt.Texts())
		}
		// A new rule moves the others down.
		rules = append([]model.Rule{{Type: "Domain", Payload: "new.com", Proxy: "DIRECT", Size: -1}}, api.Rules()...)
		for i := range rules {
			rules[i].Index = i
		}
		api.set(rules)
		api.emit(app.TopicRules)
		tt.Frame()
		if tt.HasText("规则 #5") || !tt.HasText(testAgain) {
			t.Fatalf("old result still there: %q", tt.Texts())
		}
		openResult(t, api, p, tt, model.RuleMatch{Host: "google.com", RuleIndex: 5, Rule: "DomainSuffix,google.com", Policy: "节点选择"})
		if tt.HasText(testAgain) {
			t.Fatal("the hint stays beside a new result")
		}
	})
	// The change is only seen as the result is clicked.
	t.Run("click", func(t *testing.T) {
		api := newCoreAPI()
		e, _ := testEnv(api.Fake)
		e.API = api
		p := New(e)
		tt := newTester(p, 1000, 800)
		openResult(t, api, p, tt, google)
		api.set(api.Rules()[1:])
		api.emit(app.TopicRules)
		if _, ok := p.jumpToRule(google); ok || !p.testOpen || p.testResult != nil || p.highlightRuleIndex >= 0 {
			t.Fatalf("jumped to #%d", p.highlightRuleIndex+1)
		}
	})
	// Even without a list to compare with, another rule is not jumped to.
	t.Run("another rule", func(t *testing.T) {
		api := newCoreAPI()
		p := &Page{highlightRuleIndex: -1, testOpen: true}
		for _, m := range []model.RuleMatch{
			{RuleIndex: 4, Rule: "DomainSuffix,github.com"},
			{RuleIndex: 2, Rule: "Domain,x.com"},                                      // a custom rule now
			{RuleIndex: 1, Rule: "Domain,x.com", Custom: true, CustomID: "gone"},      // deleted
			{RuleIndex: 3, Rule: "DomainSuffix,old.com", Custom: true, CustomID: "c"}, // edited
		} {
			if at, ok := p.jumpToRuleIn(api.rules, api.custom, m); ok || !p.testOpen || p.highlightRuleIndex >= 0 {
				t.Errorf("%+v: jumped to %d", m, at)
			}
		}
	})
}

// The global search and the statistics name a rule: filters left on must
// not hide it.
func TestSearchArgClearsFilters(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		for _, filter := range []int{1, 2} {
			p.filter, p.onlyHit, p.onlyDisabled = filter, true, true
			arg := env.QueryArg("openai")
			p.e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
			tt.Frame()
			if p.query != "openai" || p.filter != 0 || p.onlyHit || p.onlyDisabled || !hasPart(tt, "OpenAI.com") {
				t.Fatalf("query=%q filter=%d onlyHit=%v onlyDisabled=%v: %q", p.query, p.filter, p.onlyHit, p.onlyDisabled, tt.Texts())
			}
		}
	})
}

// The 命中 header says since when it counts, and while a rule is disabled the
// page says until when.
func TestHitsNote(t *testing.T) {
	defer i18n.SetLang(i18n.ZH)
	const since, until = "命中次数自上次加载配置起统计", "停用的规则在重新加载配置后恢复；要长期停用，请用自定义规则或覆写。"
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
			if !p.e.Phone {
				h, ok := tt.AccessByRole(ui.RoleColumnHeader, i18n.T("命中"))
				if !ok || h.Description != i18n.T(since) {
					t.Errorf("the header %q: %+v", i18n.T(since), h)
				}
			}
			if hasPart(tt, i18n.T(until)) {
				t.Errorf("the note shows while no rule is disabled: %q", tt.Texts())
			}
			rules := api.Rules()
			rules[4].Disabled = true
			api.set(rules)
			api.emit(app.TopicRules)
			tt.Frame()
			if !hasPart(tt, i18n.T(until)) {
				t.Errorf("no note: %q", tt.Texts())
			}
		})
	}
}

// The way to the rule a test hit is large enough for a finger, all of it,
// and leaves the result its space at the top, also where it wraps to a line
// of its own.
func TestJumpLinkTouchSize(t *testing.T) {
	first, wrapped := 0, 0
	for _, size := range []struct {
		form env.Form
		w, h int
	}{{env.FormPhone, 360, 800}, {env.FormPhone, 390, 844}, {env.FormTablet, 744, 1133}} {
		for _, host := range []string{"openai.com", "raw.githubusercontent.com", "a-very-long-name.of-a-host.in-some-region.example.com"} {
			t.Run(fmt.Sprintf("%d/%s", size.w, host), func(t *testing.T) {
				api := newCoreAPI()
				e, _ := testEnv(api.Fake)
				e.API, e.Phone, e.Mobile, e.Touch = api, size.form == env.FormPhone, true, true
				p := New(e)
				tt := ui.NewTester(envtest.Themed(size.form, p.View), size.w, size.h)
				hit := model.RuleMatch{Host: host, RuleIndex: 3, Rule: "DomainSuffix,openai.com", Custom: true, CustomID: "c", Policy: "节点选择"}
				for i, at := range [][2]float32{{0.5, 0.5}, {0.5, 0.04}, {0.5, 0.96}, {0.04, 0.5}, {0.96, 0.5}} {
					openResult(t, api, p, tt, hit)
					info, ok := tt.AccessByRole(ui.RoleButton, "规则 #4")
					b := info.Bounds
					if !ok || b.W < env.TouchSize || b.H < env.TouchSize {
						t.Fatalf("规则 #4 is %v × %v", b.W, b.H)
					}
					if i == 0 {
						name := resultHost(t, tt, host)
						if space := spaceAbove(tt, name); space < 11 { // 12, less a part of a pixel
							t.Errorf("%v above the host", space)
						}
						if b.Y+b.H/2 > name.Y+name.H {
							wrapped++
						} else {
							first++
						}
						// No more images: fewer pixels to fill, which is slow under
						// the race detector. The layout is in DIPs.
						tt.SetScale(0.1)
					}
					if tt.ClickAt(b.X+b.W*at[0], b.Y+b.H*at[1]); p.testOpen {
						t.Errorf("no jump from a touch at %v of %v", at, b)
					}
					tt.Advance(time.Second)
				}
			})
		}
	}
	if first == 0 || wrapped == 0 {
		t.Errorf("the link is on the first line %d times and wrapped %d times", first, wrapped)
	}
}

// resultHost is where the result of a test, not the field above it, names
// the host.
func resultHost(t *testing.T, tt *ui.Tester, host string) ui.Rect {
	t.Helper()
	var at ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Name == host && a.Bounds.Y > at.Y {
			at = a.Bounds
		}
	}
	if at.W == 0 {
		t.Fatalf("no %q in the result", host)
	}
	return at
}

// spaceAbove measures the plain background between r and what is above it.
func spaceAbove(tt *ui.Tester, r ui.Rect) float32 {
	img := tt.Image()
	x, y := int(r.X+r.W/2), int(r.Y)-1
	for bg := img.RGBAAt(int(r.X)-4, int(r.Y+r.H/2)); y >= 0 && img.RGBAAt(x, y) == bg; {
		y--
	}
	return r.Y - float32(y+1)
}

// A list of rules that cannot be read is said to be, not passed over: the
// user asked for something.
func TestUnreadRulesReported(t *testing.T) {
	eachLayout(t, func(t *testing.T, core *coreAPI, p *Page, tt *ui.Tester) {
		p.e.API = ruleSwitchAPI{core}
		var toasts []string
		p.e.Toast = func(m string, bad bool) { toasts = append(toasts, m) }
		p.e.Run = func(job func() error, _ string) {
			if err := job(); err != nil {
				p.e.Toast(err.Error(), true)
			}
		}
		rules := core.Rules()
		rules[0].Disabled = true
		core.set(nil)
		p.setDisabled(rules[4], true)
		p.restoreAllDisabled()
		if want := "没有读到规则，请重试。"; len(toasts) != 2 || toasts[0] != want || toasts[1] != want {
			t.Fatalf("toasts %q", toasts)
		}
		toasts = nil
		core.set(rules[:4])
		if p.setDisabled(rules[4], true); len(toasts) != 1 || toasts[0] != "规则已变化，请重试。" {
			t.Fatalf("toasts %q", toasts)
		}
	})
}

// A phone's row shows when the last hit was in full or not at all, and does
// where there is room.
func TestPhoneLineFits(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	shown, left := 0, 0
	for _, lang := range []string{i18n.ZH, i18n.EN} {
		i18n.SetLang(lang)
		for _, size := range []struct{ w, side int }{{360, 0}, {390, 0}, {430, 0}, {430, 30}} {
			api := newCoreAPI()
			for i := range api.rules {
				api.rules[i].HitAt = time.Now().Add(-27 * time.Minute)
			}
			api.rules[4].Proxy = "A policy with a very long name"
			e, _ := testEnv(api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = api, true, true, true
			p := New(e)
			lines := func(r model.Rule) (line, long string) {
				line = typeName(r.Type) + " · " + i18n.Tn(int(r.HitCount), "命中 %s", env.FmtInt(r.HitCount))
				return line, line + " · " + env.FmtAgo(r.HitAt)
			}
			width := map[string]float32{}
			tt := ui.NewTester(envtest.Themed(env.FormPhone, func(c *ui.Context) {
				size, weight := env.TextStyle(c, env.TextCaption)
				for _, r := range api.rules {
					line, long := lines(r)
					for _, s := range []string{line, long} {
						width[s], _ = c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight, Features: "tnum"})
					}
				}
				p.View(c)
			}), size.w, 1400)
			tt.SetInsets(0, float32(size.side), 0, float32(size.side))
			tt.Frame()
			for _, r := range api.rules {
				if r.HitCount == 0 {
					continue
				}
				line, long := lines(r)
				if width[line] == 0 {
					t.Fatalf("%q not measured", line)
				}
				if at, ok := tt.Find(long); ok {
					shown++
					if width[long] > at.W+0.5 {
						t.Errorf("%s %v: %q takes %v of %v", lang, size, long, width[long], at.W)
					}
				} else if at, ok := tt.Find(line); ok {
					left++
					// Beside the longest policy a narrow row cuts even the hits.
					if r.Index != 4 && width[line] > at.W+0.5 || width[long] < at.W-1 {
						t.Errorf("%s %v: %q alone in %v, with the time %v", lang, size, line, at.W, width[long])
					}
				} else {
					t.Errorf("%s %v: no %q: %q", lang, size, line, tt.Texts())
				}
			}
		}
	}
	if shown == 0 || left == 0 {
		t.Errorf("the time shows in %d rows and is left out in %d", shown, left)
	}
}
