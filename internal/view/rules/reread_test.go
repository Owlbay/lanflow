package rules

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// readTimeout is how long a read of the window waits for a service that
// does not answer (split.ReadTimeout).
const readTimeout = 3 * time.Second

// slowAPI is a service in another process that may stop answering while the
// connection stays: each read then takes readTimeout, on the test's clock,
// and returns nothing.
type slowAPI struct {
	*coreAPI
	hung    bool
	onUI    bool          // the view is being built
	uiReads int           // Rules() on the UI thread
	blocked time.Duration // how long the UI thread waited since last asked
}

func (a *slowAPI) wait() (failed bool) {
	if a.hung && a.onUI {
		a.blocked += readTimeout
	}
	return a.hung
}

func (a *slowAPI) Rules() []model.Rule {
	if a.onUI {
		a.uiReads++
	}
	if a.wait() {
		return nil
	}
	return a.coreAPI.Rules()
}

func (a *slowAPI) CustomRules() []model.CustomRule {
	if a.wait() {
		return nil
	}
	return a.coreAPI.CustomRules()
}

func (a *slowAPI) RuleProviders() []model.RuleProvider {
	if a.wait() {
		return nil
	}
	return a.coreAPI.RuleProviders()
}

func (a *slowAPI) Subscriptions() []model.Subscription {
	if a.wait() {
		return nil
	}
	return a.coreAPI.Subscriptions()
}

func (a *slowAPI) RefreshRules() {
	if !a.wait() {
		a.coreAPI.RefreshRules()
	}
}

// slowWindow shows the page over a slowAPI. Jobs with a result for the page
// (Env.RunThen) read at once and deliver when the test, or the clock, says.
type slowWindow struct {
	api  *slowAPI
	p    *Page
	tt   *ui.Tester
	now  time.Duration
	jobs []slowJob
}

type slowJob struct {
	done func()
	at   time.Duration
}

func eachSlowWindow(t *testing.T, hung bool, fn func(t *testing.T, w *slowWindow)) {
	for _, phone := range []bool{false, true} {
		t.Run(fmt.Sprintf("phone=%v", phone), func(t *testing.T) {
			w := &slowWindow{api: &slowAPI{coreAPI: newCoreAPI(), hung: hung}}
			e, _ := testEnv(w.api.Fake)
			e.API, e.Phone, e.Mobile, e.Touch = w.api, phone, phone, phone
			off := func(job func() error) error {
				was := w.api.onUI
				w.api.onUI = false
				defer func() { w.api.onUI = was }()
				return job()
			}
			e.Run = func(job func() error, _ string) { _ = off(job) }
			e.RunThen = func(job func() error, done func(error)) {
				err := off(job)
				at := w.now
				if w.api.hung {
					at += readTimeout
				}
				w.jobs = append(w.jobs, slowJob{func() { done(err) }, at})
			}
			w.p = New(e)
			width, height := 1000, 800
			if phone {
				width, height = 390, 1400
			}
			w.tt = ui.NewTester(func(c *ui.Context) {
				w.api.onUI = true
				w.p.View(c)
				w.api.onUI = false
			}, width, height)
			fn(t, w)
		})
	}
}

// deliver hands the finished jobs' results to the page.
func (w *slowWindow) deliver() {
	jobs := w.jobs
	w.jobs = nil
	for _, j := range jobs {
		if j.at <= w.now {
			j.done()
		} else {
			w.jobs = append(w.jobs, j)
		}
	}
	w.tt.Frame()
}

// pass lets d go by; time the UI thread was blocked passes as well.
func (w *slowWindow) pass(d time.Duration) (blocked time.Duration) {
	for end := w.now + d; w.now < end; {
		step := max(100*time.Millisecond, w.api.blocked)
		blocked += w.api.blocked
		w.api.blocked = 0
		w.now += step
		w.tt.Advance(step)
		w.deliver()
	}
	return blocked
}

// The page is opened while the service does not answer: it waits for the
// first read only, however long this lasts, and shows the rules once the
// service is back.
func TestHungServiceDoesNotHoldWindow(t *testing.T) {
	eachSlowWindow(t, true, func(t *testing.T, w *slowWindow) {
		w.pass(15 * time.Second) // the first reads
		first := w.api.uiReads
		if first != 1 {
			t.Fatalf("Rules() read %d times on the UI thread, want 1", first)
		}
		if blocked := w.pass(2 * time.Minute); w.api.uiReads != first || blocked != 0 {
			t.Fatalf("%d more reads on the UI thread in 2 minutes, which waited %v", w.api.uiReads-first, blocked)
		}
		w.api.hung = false
		w.pass(readTimeout + emptyRetry + time.Second)
		for _, want := range []string{"google.com", "OpenAI.com", "128", "我的机场"} {
			if !hasPart(w.tt, want) {
				t.Errorf("no %q after the service came back: %q", want, w.tt.Texts())
			}
		}
		if w.api.uiReads != first {
			t.Errorf("%d more reads on the UI thread after the service came back", w.api.uiReads-first)
		}
	})
}

// It stops answering while the list shows: the list stays.
func TestServiceHangsWhileShown(t *testing.T) {
	eachSlowWindow(t, false, func(t *testing.T, w *slowWindow) {
		w.pass(time.Second)
		reads := w.api.uiReads
		w.api.hung = true
		w.api.emit(app.TopicRuleHits)
		if blocked := w.pass(time.Minute); w.api.uiReads != reads || blocked != 0 {
			t.Fatalf("%d reads on the UI thread, which waited %v", w.api.uiReads-reads, blocked)
		}
		if !hasHits(w.tt, "128") || !hasPart(w.tt, "google.com") {
			t.Fatalf("the last list is gone: %q", w.tt.Texts())
		}
		rules := w.api.coreAPI.Rules()
		rules[3].HitCount = 129
		w.api.set(rules)
		w.api.hung = false
		w.pass(readTimeout + emptyRetry + time.Second)
		if !hasHits(w.tt, "129") {
			t.Fatalf("not read again: %q", w.tt.Texts())
		}
	})
}

// New hit counts are read in the background, the old ones show meanwhile.
func TestHitsReadOffUIThread(t *testing.T) {
	eachSlowWindow(t, false, func(t *testing.T, w *slowWindow) {
		hits := func(n int64) {
			rules := w.api.coreAPI.Rules()
			rules[3].HitCount = n
			w.api.set(rules)
			w.api.emit(app.TopicRuleHits)
			w.tt.Frame()
		}
		reads := w.api.uiReads
		hits(200)
		if w.api.uiReads != reads || len(w.jobs) != 1 || !hasHits(w.tt, "128") {
			t.Fatalf("%d reads on the UI thread, %d in the background: %q", w.api.uiReads-reads, len(w.jobs), w.tt.Texts())
		}
		// More of them while that read is on its way: one read follows it.
		hits(300)
		hits(400)
		if len(w.jobs) != 1 {
			t.Fatalf("%d reads at once", len(w.jobs))
		}
		w.deliver()
		if !hasHits(w.tt, "200") || len(w.jobs) != 1 {
			t.Fatalf("%d reads follow: %q", len(w.jobs), w.tt.Texts())
		}
		w.deliver()
		if !hasHits(w.tt, "400") || len(w.jobs) != 0 || w.api.uiReads != reads {
			t.Fatalf("%d reads follow, %d on the UI thread: %q", len(w.jobs), w.api.uiReads-reads, w.tt.Texts())
		}
	})
}

// A background read that ends after a newer one must not bring its older
// list back.
func TestLateRulesReadDropped(t *testing.T) {
	newer := func(w *slowWindow) []model.Rule {
		rules := w.api.coreAPI.Rules()
		rules[4].Payload, rules[3].HitCount = "new.example", 500
		return rules
	}
	check := func(t *testing.T, w *slowWindow) {
		t.Helper()
		if hasPart(w.tt, "google.com") || !hasPart(w.tt, "new.example") || !hasHits(w.tt, "500") {
			t.Fatalf("not the newer list: %q", w.tt.Texts())
		}
	}
	t.Run("rules changed", func(t *testing.T) {
		eachSlowWindow(t, false, func(t *testing.T, w *slowWindow) {
			w.api.emit(app.TopicRuleHits)
			w.tt.Frame()
			w.api.set(newer(w))
			w.api.emit(app.TopicRules)
			w.tt.Frame()
			check(t, w)
			if len(w.jobs) != 1 {
				t.Fatalf("%d reads on their way, want the old one", len(w.jobs))
			}
			w.deliver()
			check(t, w)
			// The next hit counts are read again.
			w.api.emit(app.TopicRuleHits)
			w.tt.Frame()
			if len(w.jobs) != 1 {
				t.Fatal("no read after the dropped one")
			}
		})
	})
	t.Run("page left", func(t *testing.T) {
		eachSlowWindow(t, false, func(t *testing.T, w *slowWindow) {
			w.api.emit(app.TopicRuleHits)
			w.tt.Frame()
			w.p.Hidden()
			if len(w.jobs) != 1 {
				t.Fatalf("%d reads on their way, want 1", len(w.jobs))
			}
			late := w.jobs[0]
			w.jobs = nil
			late.done()
			if w.p.rules != nil {
				t.Fatal("a hidden page took the list")
			}
			w.api.set(newer(w))
			w.tt.Frame()
			check(t, w)
		})
	})
}

func TestTopics(t *testing.T) {
	topics := (&Page{}).Topics()
	for _, want := range []app.Topic{app.TopicStatus, app.TopicRules, app.TopicRuleHits, app.TopicProxies, app.TopicExits, app.TopicSubs} {
		if !slices.Contains(topics, want) {
			t.Errorf("%q missing: the shell does not rebuild the page for it", want)
		}
	}
}

// ruleSwitchAPI disables and restores the rules of a coreAPI.
type ruleSwitchAPI struct{ *coreAPI }

func (a ruleSwitchAPI) SetRuleDisabled(index int, disabled bool) error {
	a.mu.Lock()
	a.rules[index].Disabled = disabled
	a.mu.Unlock()
	a.emit(app.TopicRules)
	return nil
}

func (a ruleSwitchAPI) disabled() (at []int) {
	for _, r := range a.Rules() {
		if r.Disabled {
			at = append(at, r.Index)
		}
	}
	return at
}

// contrast is the largest difference in brightness between two pixels of the
// text s, in a window of the width.
func contrast(t *testing.T, tt *ui.Tester, width int, s string) int {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q: %q", s, tt.Texts())
	}
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / float32(width)
	lo, hi := 255, 0
	for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
		for x := int(r.X * scale); x < int((r.X+min(r.W, 60))*scale); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			l := int(cr>>8+cg>>8+cb>>8) / 3
			lo, hi = min(lo, l), max(hi, l)
		}
	}
	return hi - lo
}

// The AI assistant and the command line can disable a custom rule: its row
// says so, and the page can restore it.
func TestDisabledCustomRule(t *testing.T) {
	const note, all = "已临时停用", "恢复全部已停用"
	eachLayout(t, func(t *testing.T, core *coreAPI, p *Page, tt *ui.Tester) {
		api := ruleSwitchAPI{core}
		p.e.API = api
		width := 1000
		if p.e.Phone {
			width = 390
		}
		const more = "更多 OpenAI.com"
		if err := tt.Click(more); err != nil {
			t.Fatal(err)
		}
		if _, ok := tt.AccessByRole(ui.RoleMenuItem, "恢复"); ok || hasPart(tt, note) || tt.HasText(all) {
			t.Fatalf("something to restore while no rule is disabled: %q", tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		plain := contrast(t, tt, width, "OpenAI.com")

		_ = api.SetRuleDisabled(3, true)
		tt.Frame()
		if n := strings.Count(strings.Join(tt.Texts(), "\n"), note); n != 1 || !tt.HasText(all) || !hasHits(tt, "128") {
			t.Fatalf("%d rows marked: %q", n, tt.Texts())
		}
		if faded := contrast(t, tt, width, "OpenAI.com"); faded > plain*3/4 {
			t.Errorf("the row is not faded: contrast %d, %d before", faded, plain)
		}
		p.query = "openai"
		tt.Frame()
		if err := tt.Click(more); err != nil {
			t.Fatal(err)
		}
		clickRole(t, tt, ui.RoleMenuItem, "恢复")
		if at := api.disabled(); len(at) != 0 {
			t.Fatalf("still disabled: %v", at)
		}
		if hasPart(tt, note) || tt.HasText(all) {
			t.Fatalf("still marked: %q", tt.Texts())
		}

		// All at once, with one of the subscription's.
		p.query = ""
		_ = api.SetRuleDisabled(1, true)
		_ = api.SetRuleDisabled(4, true)
		tt.Frame()
		if err := tt.Click(all); err != nil {
			t.Fatal(err)
		}
		if at := api.disabled(); len(at) != 0 {
			t.Fatalf("still disabled after %s: %v", all, at)
		}
	})
}

// The statistics name a rule in the core's spelling, which an old custom
// rule may not have.
func TestSearchCoreSpelling(t *testing.T) {
	eachLayout(t, func(t *testing.T, api *coreAPI, p *Page, tt *ui.Tester) {
		api.custom = append(api.custom, model.CustomRule{ID: "v6", Type: "IP-CIDR", Payload: "2001:0DB8::/32", Target: "DIRECT"})
		rules := api.Rules()
		rules[5].Index = 6
		rules = slices.Insert(rules, 5, model.Rule{Index: 5, Type: "IPCIDR", Payload: "2001:db8::/32", Proxy: "DIRECT", Size: -1, Custom: true, CustomID: "v6", HitCount: 77})
		api.set(rules)
		api.emit(app.TopicRules)
		for _, q := range []string{"2001:db8::/32", "2001:0db8"} { // as the core has it, as it was typed
			arg := env.QueryArg(q)
			p.e.Arg = func(env.Page) string { a := arg; arg = ""; return a }
			tt.Frame()
			if !hasPart(tt, "2001:0DB8::/32") || !hasHits(tt, "77") || hasPart(tt, "OpenAI.com") {
				t.Fatalf("search %q: %q", q, tt.Texts())
			}
		}
	})
}
