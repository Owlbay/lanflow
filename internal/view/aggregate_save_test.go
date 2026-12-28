package view

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// savingAPI ends the saving of an aggregate subscription with err, if any.
type savingAPI struct {
	app.API
	err error
}

func (a *savingAPI) SaveAggregate(in model.Subscription, spec model.AggregateSpec, use bool) (model.Subscription, error) {
	if a.err != nil {
		return model.Subscription{}, a.err
	}
	return a.API.SaveAggregate(in, spec, use)
}

// TestAggregateSaveOutcome: what became of a save shows on the page while the
// user is there, and in a notification when they are not.
func TestAggregateSaveOutcome(t *testing.T) {
	const saved, failed = "已保存「全部节点」", "「全部节点」的修改没有生效"
	away := func(_ *testing.T, s *Shell, _ *ui.Tester) { s.navigate(env.Overview, "") }
	hub := func(_ *testing.T, s *Shell, _ *ui.Tester) { s.phoneShowHub() }
	// On the page still, a menu over the editor, whose reason shows beside it.
	menu := func(t *testing.T, _ *Shell, tt *ui.Tester) { click(t, tt, i18n.T("模式")) }
	// Or a sheet, which covers that.
	sheet := func(t *testing.T, _ *Shell, tt *ui.Tester) {
		click(t, tt, i18n.T("更多"))
		tt.Frame()
		if err := tt.ChooseMenuItem(i18n.T("保存为模板")); err != nil {
			t.Fatal(err)
		}
	}
	// The list of a row is one too.
	list := func(t *testing.T, _ *Shell, tt *ui.Tester) {
		tt.SetSize(390, 1600) // for its row to show
		settlePhone(tt)
		row, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T("订阅"))
		if !ok {
			t.Fatalf("no 订阅: %q", tt.Texts())
		}
		tt.ClickAt(row.Bounds.X+30, row.Bounds.Y+row.Bounds.H/2)
		settlePhone(tt)
		if _, ok := tt.AccessByRole(ui.RoleRadio, "我的机场"); !ok {
			t.Fatalf("no list: %q", tt.Texts())
		}
	}
	for _, tc := range []struct {
		name  string
		phone bool
		do    func(t *testing.T, s *Shell, tt *ui.Tester)
		err   error
		want  string // the notification
		back  string // the button from over the editor back to it
	}{
		{name: "saved, on the page", do: func(*testing.T, *Shell, *ui.Tester) {}},
		{name: "saved, elsewhere", do: away, want: saved},
		{name: "failed, on the page", do: func(*testing.T, *Shell, *ui.Tester) {}, err: errors.New("写入配置失败")},
		{name: "failed, elsewhere", do: away, err: errors.New("写入配置失败"), want: failed},
		// Back again to edit another one, which is no place for the reason.
		{name: "failed, another open", do: func(t *testing.T, s *Shell, tt *ui.Tester) { away(t, s, tt); s.navigate(env.Aggregate, "new") }, err: errors.New("写入配置失败"), want: failed},
		{name: "phone, saved, on the page", phone: true, do: func(*testing.T, *Shell, *ui.Tester) {}},
		{name: "phone, saved, elsewhere", phone: true, do: away, want: saved},
		{name: "phone, saved, on 更多", phone: true, do: hub, want: saved},
		{name: "phone, failed, on 更多", phone: true, do: hub, err: errors.New("写入配置失败"), want: failed},
		{name: "phone, failed, under a menu", phone: true, do: menu, err: errors.New("写入配置失败")},
		{name: "phone, failed, on a sheet", phone: true, do: sheet, err: errors.New("写入配置失败"), want: failed, back: "取消"},
		{name: "phone, failed, on a list", phone: true, do: list, err: errors.New("写入配置失败"), want: failed, back: "备用机场"}, // the one chosen: another changes the form
		{name: "phone, saved, on a list", phone: true, do: list},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := newSketch
			if tc.phone {
				open = newPhoneSketch
			}
			api, s, tt := open(t)
			aggregatePrep()(t, api, s, tt)
			s.env.API = &savingAPI{API: s.env.API, err: tc.err}
			// The saving goes on until the user is where do takes them.
			run, finish := s.env.RunThen, func() { t.Fatal("nothing is being saved") }
			s.env.RunThen = func(job func() error, done func(error)) { finish = func() { run(job, done) } }
			save := i18n.T("保存到 Lanflow")
			click(t, tt, save)
			s.env.RunThen = run
			tt.Frame()
			tc.do(t, s, tt)
			tt.Frame()
			finish()
			for range 3 {
				pass(tt, 400*time.Millisecond)
				tt.Frame()
			}
			for _, note := range []string{saved, failed} {
				if tt.HasText(note) != (note == tc.want) {
					t.Errorf("%q shows: %v, want %q: %q", note, tt.HasText(note), tc.want, tt.Texts())
				}
			}
			if tc.want == failed {
				if !tt.HasText(i18n.T("查看详情")) {
					t.Errorf("no way to the whole reason: %q", tt.Texts())
				}
				if tc.back != "" {
					click(t, tt, i18n.T(tc.back))
				}
				s.navigate(env.Aggregate, "")
				tt.Frame()
			}
			// On the page, the editor went with a success and says why it is
			// still there after a failure.
			if s.Page() != env.Aggregate {
				return
			}
			_, editing := tt.AccessByRole(ui.RoleButton, save)
			reason := slices.Contains(tt.Texts(), "写入配置失败") // by itself, as the editor has it
			want := tc.err != nil && tc.name != "failed, another open"
			if editing != want || reason != want {
				t.Errorf("the editor open: %v, with the reason: %v, want both %v: %q", editing, reason, want, tt.Texts())
			}
		})
	}
}

// TestAggregateCardsAlike: a phone's card of an aggregate subscription says
// what a computer's does, and not how many sources and which template. The
// traffic has a line of its own there, not to break between its two numbers.
func TestAggregateCardsAlike(t *testing.T) {
	const facts, used = "6 个节点 · 14 个代理组", "已用 12.0 / 100.0 GB"
	for _, tc := range []struct {
		name string
		open func(*testing.T) (*fake.Fake, *Shell, *ui.Tester)
		want []string
	}{
		{"desktop", newSketch, []string{facts + " · " + used}},
		{"phone", newPhoneSketch, []string{facts, used}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, s, tt := tc.open(t)
			s.navigate(env.Aggregate, "")
			aggregateSaved(t, api, s, tt)
			for _, want := range append(tc.want, "air.example.com、节点链接", "刚刚") {
				if !slices.Contains(tt.Texts(), want) {
					t.Errorf("no %q: %q", want, tt.Texts())
				}
			}
			for _, gone := range []string{"个来源", "精简版", "标准版", "高级配置"} {
				if tt.HasText(gone) {
					t.Errorf("%q still shows: %q", gone, tt.Texts())
				}
			}
			one, _ := tt.Find("刚刚") // the same size of text, too short to wrap
			for _, line := range tc.want {
				if r, ok := tt.Find(line); !ok || r.H > one.H*1.5 {
					t.Errorf("%q is %v high, one line is %v", line, r.H, one.H)
				}
			}
		})
	}
}
