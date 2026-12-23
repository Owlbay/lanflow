package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// aggregateSnapshots are those of 聚合订阅 and its editor (docs/aggregate.md).
var aggregateSnapshots = []snapshot{
	// The aggregate subscription editor (docs/aggregate.md), on each tab.
	{name: "aggregate-empty", page: env.Aggregate},
	{name: "aggregate-list", page: env.Aggregate, prep: aggregateSaved},
	{name: "subs-aggregate", page: env.Subs, prep: aggregatePrep()},
	{name: "subs-aggregate-preview", page: env.Subs, prep: aggregatePrep("生成配置")},
	{name: "subs-aggregate-advanced", page: env.Subs, prep: aggregatePrep("高级模式", "生成配置")},
	{name: "subs-aggregate-yaml", page: env.Subs, prep: aggregatePrep("生成配置", "YAML")},
	{name: "subs-aggregate-groups", page: env.Subs, prep: aggregateScrolled("节点导入", "节点管理", "常用服务", "规则管理")},
}

// aggregateScrolled opens the editor's advanced mode with a preview and
// clicks the given section titles, scrolling each into view.
func aggregateScrolled(titles ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregatePrep("高级模式")(t, api, s, tt)
		for _, title := range titles {
			text := i18n.T(title)
			// The panel's footer covers its bottom: scroll further than
			// the window's edge.
			for range 12 {
				r, ok := tt.Find(text)
				if !ok {
					t.Fatalf("find %q", text)
				}
				if r.Y >= 120 && r.Y+r.H <= float32(tt.Image().Bounds().Dy())-120 {
					break
				}
				dy := float32(200)
				if r.Y < 120 {
					dy = -200
				}
				tt.Scroll(r.X, 300, 0, dy)
				tt.Frame()
			}
			click(t, tt, text)
			for range 20 {
				tt.Frame()
			}
		}
		if !tt.HasText(i18n.T("配置")) { // two columns: the preview shows beside
			click(t, tt, i18n.T("生成配置"))
			tt.Frame()
		}
	}
}

// aggregateSaved saves two aggregate subscriptions in the fake, the
// second one in use, for the 聚合订阅 list.
func aggregateSaved(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	spec := profile.DefaultAggregateSpec()
	spec.Sources = []model.AggregateSource{
		{Kind: model.AggSourceURL, URL: "https://air.example.com/sub"},
		{Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443#台湾 09"},
	}
	if _, err := api.SaveAggregate(model.Subscription{Name: "全部节点", AutoUpdateHours: 12}, spec, false); err != nil {
		t.Fatal(err)
	}
	spec.Template = "lite"
	if _, err := api.SaveAggregate(model.Subscription{Name: "家里用", AutoUpdateHours: 24}, spec, true); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		tt.Frame()
	}
}

// aggregatePrep saves an aggregate subscription in the fake, opens it in
// the editor and clicks the given texts (生成配置 builds the preview).
func aggregatePrep(clicks ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		spec := profile.DefaultAggregateSpec()
		spec.Sources = []model.AggregateSource{
			{Kind: model.AggSourceURL, URL: "https://air.example.com/api/v1/client/subscribe?token=x", Prefix: "A · "},
			{Kind: model.AggSourceLinks, Links: "trojan://pw@tw.example.com:443?sni=tw.example.com#台湾 09\nhysteria2://auth@hy.example.com:443#自建 HY2"},
			{Kind: model.AggSourceSub, SubID: "s2", Prefix: "B · "},
		}
		spec.Renames = []model.RenameRule{{Pattern: `\s+0(\d)$`, Replace: " $1"}}
		sub, err := api.SaveAggregate(model.Subscription{Name: "全部节点", AutoUpdateHours: 12}, spec, false)
		if err != nil {
			t.Fatal(err)
		}
		s.navigate(env.Aggregate, sub.ID)
		tt.Frame()
		for _, k := range clicks {
			click(t, tt, i18n.T(k))
			tt.Frame()
		}
	}
}
