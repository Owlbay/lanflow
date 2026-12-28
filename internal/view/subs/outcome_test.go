package subs

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// notUsed cannot use a subscription; with first it is the one in use all the
// same, as the first one is, whose core did not start.
type notUsed struct {
	*fake.Fake
	first bool
	used  string
}

func (a *notUsed) UseSubscription(id string) error {
	if a.first {
		a.used = id
	}
	return errors.New("exit status 1")
}

func (a *notUsed) Status() model.Status {
	st := a.Fake.Status()
	st.CurrentSubscription = a.used
	return st
}

// A subscription that is in use, but the core not started with, is not said to
// have been left as it was.
func TestUseFailedTitles(t *testing.T) {
	for title, api := range map[string]*notUsed{
		"订阅没有切换": {Fake: fake.NewInstant(), used: "s1"},
		"内核没有启动": {Fake: fake.NewInstant(), first: true},
	} {
		e, _ := testEnv(api)
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		New(e).switchTo("s2", nil)
		if len(said) != 1 || said[0].Title != title || said[0].Raw != "exit status 1" {
			t.Errorf("%s: %+v", title, said)
		}
	}
}

// noSpec has aggregate subscriptions that cannot be read.
type noSpec struct{ app.API }

func (noSpec) AggregateSpec(string) (model.AggregateSpec, error) {
	return model.AggregateSpec{}, errors.New("exit status 1")
}

// saveFails is failingAPI for one that is stored already.
type saveFails struct{ *fake.Fake }

func (saveFails) SaveAggregate(s model.Subscription, _ model.AggregateSpec, _ bool) (model.Subscription, error) {
	return s, errors.New("exit status 1")
}

// An aggregate subscription that cannot be opened is named; the change of one
// may be stored though the core refused it, so it is not said not to be.
func TestAggregateFailureTitles(t *testing.T) {
	f := fake.NewInstant()
	agg, err := f.SaveAggregate(model.Subscription{Name: "聚合"}, model.AggregateSpec{Version: model.AggregateSpecVersion, Sources: []model.AggregateSource{{ID: "x", Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for title, x := range map[string]struct {
		api app.API
		do  func(p *Page)
	}{
		"没能打开「" + agg.Name + "」": {noSpec{f}, func(p *Page) { p.openAggregate(&agg) }},
		"「" + agg.Name + "」的修改没有生效": {saveFails{f}, func(p *Page) {
			p.openAggregate(&agg)
			p.shown = false // the user has left
			p.saveAggregate()
		}},
	} {
		e, _ := testEnv(x.api)
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		x.do(NewAggregates(e))
		if len(said) != 1 || said[0].Title != title || said[0].Raw != "exit status 1" {
			t.Errorf("%s: %+v", title, said)
		}
	}
}

// What is wrong with a rule that is to be added is said under its field, not in
// a notification, until it is changed.
func TestRuleWrongUnderItsField(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		e, toasts := testEnv(fake.NewInstant())
		e.SetForm(form)
		p := NewAggregates(e)
		p.openAggregate(nil)
		d := &p.agg
		view := p.aggCustomRules
		if form == env.FormPhone {
			view = p.phoneRules
		}
		tt := ui.NewTester(envtest.Themed(form, view), 600, 1600)
		tt.Frame()
		labels, ids := d.targetChoices()
		if d.ruleTarget == "" {
			d.ruleTarget = labels[0]
		}
		says := func(why string) bool {
			tt.Frame()
			return strings.Contains(strings.Join(tt.Texts(), "\n"), why)
		}
		const none, twice = "没有填写规则值", "这条规则已经添加过了"
		p.addManualRule(labels, ids)
		if !says(none) || len(*toasts) != 0 {
			t.Errorf("form %d, none: %q, toasts %q", form, tt.Texts(), *toasts)
		}
		d.ruleValue = "example.com"
		if says(none) {
			t.Errorf("form %d: still says so once it is there", form)
		}
		p.addManualRule(labels, ids)
		if len(d.spec.Rules) != 1 || d.ruleValue != "" || says(none) {
			t.Fatalf("form %d: %+v, %q", form, d.spec.Rules, tt.Texts())
		}
		d.ruleValue = "example.com"
		p.addManualRule(labels, ids)
		if !says(twice) || len(d.spec.Rules) != 1 || len(*toasts) != 0 {
			t.Errorf("form %d, twice: %q, toasts %q", form, tt.Texts(), *toasts)
		}
	}
}
