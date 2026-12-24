package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// phoneAggregateSnapshots are 聚合订阅's frames (phoneSnapshots).
var phoneAggregateSnapshots = []snapshot{
	{name: "aggregate", page: env.Aggregate},
	{name: "aggregate-list", page: env.Aggregate, prep: aggregateSaved},
	{name: "aggregate-new", page: env.Aggregate, arg: "new"},
	{name: "aggregate-edit", page: env.Aggregate, prep: aggregatePrep()},
	{name: "aggregate-edit-preview", page: env.Aggregate, prep: aggregatePrep("生成配置", "预览")},
	{name: "aggregate-edit-rules", page: env.Aggregate, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		aggregatePrep("模式", "高级模式")(t, api, s, tt)
		for _, title := range []string{"节点导入", "节点管理", "分流代理组", "自定义分流规则", "节点管理"} { // the last two are open
			click(t, tt, i18n.T(title))
			settleFrames(tt)
		}
		tt.Scroll(180, 400, 0, 330)
		settleFrames(tt)
	}},
}
