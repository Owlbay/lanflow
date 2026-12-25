package view

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// TestPhoneRulesList: on a phone the 规则 page lists the rules in two
// lines, and 添加规则 opens a dialog that fits the screen.
func TestPhoneRulesList(t *testing.T) { mobileLooks(t, testPhoneRulesList) }

func testPhoneRulesList(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Rules, "")
	tt.Frame()
	for _, want := range []string{i18n.T("自定义规则"), i18n.T("订阅规则"), "openai.com", "google.com"} {
		if !tt.HasText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	add, ok := tt.Find(i18n.T("添加规则"))
	if !ok || add.H < env.TouchSize || add.X+add.W > 390 {
		t.Fatalf("添加规则: %v %v", add, ok)
	}
	click(t, tt, i18n.T("添加规则"))
	tt.Frame()
	save, ok := tt.Find(i18n.T("保存"))
	if !ok || save.X+save.W > 390 {
		t.Fatalf("the add dialog's 保存 is off the screen: %v %v", save, ok)
	}
}

// rulesAPI records the changes of the custom rules, each of which has the
// core load its config again.
type rulesAPI struct {
	*fake.Fake
	log []string
}

func (a *rulesAPI) DeleteCustomRule(id string) error {
	a.log = append(a.log, "delete "+id)
	return a.Fake.DeleteCustomRule(id)
}

func (a *rulesAPI) MoveCustomRule(id string, delta int) error {
	a.log = append(a.log, fmt.Sprintf("move %s %d", id, delta))
	return a.Fake.MoveCustomRule(id, delta)
}

func (a *rulesAPI) SetRuleDisabled(index int, disabled bool) error {
	a.log = append(a.log, fmt.Sprintf("disable %s %v", a.Rules()[index].Payload, disabled))
	return a.Fake.SetRuleDisabled(index, disabled)
}

// deleteRule deletes a custom rule from its row's ⋯.
func deleteRule(t *testing.T, tt *ui.Tester, payload string) {
	t.Helper()
	click(t, tt, i18n.Tf("更多 %s", payload))
	if err := tt.ChooseMenuItem(i18n.T("删除")); err != nil {
		t.Fatal(err)
	}
	settleToast(tt)
}

// TestUndoDeleteRule: ⋯ → 删除 takes a custom rule away at once; 撤销 brings
// it back where it was, and the core has loaded nothing. Another rule moved
// meanwhile, or disabled, has the deletion go first, as has a test.
func TestUndoDeleteRule(t *testing.T) {
	for _, phone := range []bool{false, true} {
		open := func(t *testing.T) (*rulesAPI, *Shell, *ui.Tester, []model.CustomRule) {
			api := &rulesAPI{Fake: fake.NewInstant()}
			for _, r := range []string{"c.com", "b.com", "a.com"} { // a new rule goes first
				if _, err := api.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: r, Target: "DIRECT"}); err != nil {
					t.Fatal(err)
				}
			}
			s := New(api, Options{Sync: true, Mobile: phone})
			t.Cleanup(s.Close)
			w, h := 1000, 900
			if phone {
				w, h = 390, 844
			}
			tt := newSketchTester(t, s.View, w, h)
			s.navigate(env.Rules, "")
			tt.Frame()
			custom := api.CustomRules()
			if custom[0].Payload != "a.com" || custom[1].Payload != "b.com" || custom[2].Payload != "c.com" {
				t.Fatalf("the rules start as %+v", custom)
			}
			return api, s, tt, custom
		}
		gone := func(t *testing.T, api *rulesAPI, tt *ui.Tester) {
			t.Helper()
			if tt.HasText(i18n.Tf("更多 %s", "b.com")) || !tt.HasText(i18n.Tf("已删除「%s」", "b.com")) || len(api.log) != 0 {
				t.Fatalf("deleted: %q on the page, %q in the service", tt.Texts(), api.log)
			}
		}
		t.Run(fmt.Sprintf("taken back, phone %v", phone), func(t *testing.T) {
			api, _, tt, custom := open(t)
			deleteRule(t, tt, "b.com")
			gone(t, api, tt)
			click(t, tt, i18n.T("撤销|删除"))
			pass(tt, 10*time.Second)
			tt.Frame()
			if len(api.log) != 0 || !slices.Equal(api.CustomRules(), custom) {
				t.Fatalf("%q, rules %+v", api.log, api.CustomRules())
			}
			a, _ := tt.Find("a.com")
			b, ok := tt.Find("b.com")
			c, _ := tt.Find("c.com")
			if !ok || a.Y >= b.Y || b.Y >= c.Y {
				t.Fatalf("a.com at %v, b.com at %v, c.com at %v", a.Y, b.Y, c.Y)
			}
		})
		t.Run(fmt.Sprintf("its time over, phone %v", phone), func(t *testing.T) {
			api, _, tt, custom := open(t)
			deleteRule(t, tt, "b.com")
			pass(tt, 8*time.Second)
			tt.Frame()
			if !slices.Equal(api.log, []string{"delete " + custom[1].ID}) || tt.HasText("b.com") {
				t.Fatalf("%q: %q", api.log, tt.Texts())
			}
		})
		t.Run(fmt.Sprintf("another moved, phone %v", phone), func(t *testing.T) {
			api, _, tt, custom := open(t)
			deleteRule(t, tt, "b.com")
			click(t, tt, i18n.Tf("更多 %s", "c.com"))
			if err := tt.ChooseMenuItem(i18n.T("上移")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			want := slices.Concat([]model.CustomRule{custom[2], custom[0]}, custom[3:])
			if !slices.Equal(api.log, []string{"delete " + custom[1].ID, "move " + custom[2].ID + " -1"}) || !slices.Equal(api.CustomRules(), want) {
				t.Fatalf("%q, rules %+v", api.log, api.CustomRules())
			}
		})
		// The core knows a rule by its place, which the deletion changes.
		t.Run(fmt.Sprintf("another disabled, phone %v", phone), func(t *testing.T) {
			api, _, tt, custom := open(t)
			deleteRule(t, tt, "b.com")
			clickSegment("订阅")(t, nil, nil, tt)
			tt.Frame()
			click(t, tt, i18n.Tf("更多 %s", "192.168.0.0/16"))
			if err := tt.ChooseMenuItem(i18n.T("停用")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !slices.Equal(api.log, []string{"delete " + custom[1].ID, "disable 192.168.0.0/16 true"}) {
				t.Fatalf("%q", api.log)
			}
		})
		// The core has the rule until then: it would be the one hit, with no
		// row to jump to.
		t.Run(fmt.Sprintf("its address tested, phone %v", phone), func(t *testing.T) {
			api, _, tt, custom := open(t)
			at := slices.IndexFunc(custom, func(r model.CustomRule) bool { return r.Payload == "openai.com" })
			deleteRule(t, tt, "openai.com")
			click(t, tt, i18n.T("测试地址"))
			pass(tt, time.Second)
			tt.Type("openai.com")
			tt.Key(0, ui.KeyEnter) // on a phone the note of the deletion is over 测试
			pass(tt, time.Second)
			if !slices.Equal(api.log, []string{"delete " + custom[at].ID}) || tt.HasText(i18n.T("规则已变化，请重新测试。")) {
				t.Fatalf("%q: %q", api.log, tt.Texts())
			}
			res, _ := api.TestRule("openai.com")
			if res.Custom {
				t.Fatalf("still hit: %+v", res)
			}
			if !tt.HasText(i18n.Tf("规则 #%d", res.RuleIndex+1)) {
				t.Fatalf("not the rule hit: %q", tt.Texts())
			}
			click(t, tt, i18n.T("定位到该规则"))
			pass(tt, time.Second)
			if tt.HasText(i18n.T("测试会实际访问一次该地址。")) {
				t.Fatalf("no jump: %q", tt.Texts())
			}
		})
	}
}
