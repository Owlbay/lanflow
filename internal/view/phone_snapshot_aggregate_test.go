package view

import (
	"lanflow/internal/view/env"
)

// phoneAggregateSnapshots are 聚合订阅's frames (phoneSnapshots).
var phoneAggregateSnapshots = []snapshot{
	{name: "aggregate", page: env.Aggregate},
	{name: "aggregate-list", page: env.Aggregate, prep: aggregateSaved},
	{name: "aggregate-new", page: env.Aggregate, arg: "new"},
	{name: "aggregate-edit", page: env.Aggregate, prep: aggregatePrep()},
	{name: "aggregate-edit-preview", page: env.Aggregate, prep: aggregatePrep("生成配置", "预览")},
}
