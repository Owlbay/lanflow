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
			fn(t, api, p, ui.NewTester(p.View, w, h))
		})
	}
}

// hasPart reports whether a text on the page contains s.
func hasPart(tt *ui.Tester, s string) bool {
	return strings.Contains(strings.Join(tt.Texts(), "\n"), s)
}

func TestCustomHitsByID(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		for _, want := range []string{"命中 91", "命中 42", "命中 128", "命中 0"} {
			if !hasPart(tt, want) {
				t.Errorf("no %q: %q", want, tt.Texts())
			}
		}
		// The rule the app put first is shown with the subscription's.
		if pos, total := p.subRows(p.rules); total != 3 || p.rules[pos[0]].Index != 0 || !hasPart(tt, "100.64.0.0/10") {
			t.Errorf("subscription rules: %v of %d", pos, total)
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
				if hits != "" && !hasPart(tt, "命中 "+hits) {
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
	tt := ui.NewTester(p.View, 1000, 800)
	tt.Advance(35 * time.Second)
	if !hasPart(tt, "命中 128") || started != 1 {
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
		if !hasPart(tt, "命中 128") || !hasPart(tt, "google.com") {
			t.Fatalf("the last list is gone: %q", tt.Texts())
		}
		full[3].HitCount = 129
		api.set(full)
		tt.Advance(emptyRetry + 50*time.Millisecond)
		if !hasPart(tt, "命中 129") {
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
		if !hasPart(tt, "命中 128 · 刚刚") {
			t.Fatalf("hit just now: %q", tt.Texts())
		}
		time.Sleep(time.Until(rules[3].HitAt.Add(time.Minute + 10*time.Millisecond)))
		tt.Advance(time.Minute)
		if !hasPart(tt, "命中 128 · 1 分钟前") {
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

// The rows of a list too short to be virtual scroll into view as well.
func TestJumpScrollsShortCustomList(t *testing.T) {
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
			if !p.e.Phone { // the section takes at most 30 % of the page
				bottom = 350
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
		tt := ui.NewTester(p.View, 1000, 800)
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

func TestHitsNote(t *testing.T) {
	defer i18n.SetLang(i18n.ZH)
	for lang, want := range map[string]string{i18n.ZH: "命中次数自上次加载配置起统计。", i18n.EN: "Hit counts start over each time the config is loaded."} {
		i18n.SetLang(lang)
		eachLayout(t, func(t *testing.T, _ *coreAPI, _ *Page, tt *ui.Tester) {
			if !hasPart(tt, want) {
				t.Errorf("no %q: %q", want, tt.Texts())
			}
		})
	}
}
