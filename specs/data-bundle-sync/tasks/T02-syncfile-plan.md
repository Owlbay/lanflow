# T02 三方比较：PlanData
指派：opus　　依赖：T01（使用 DataKind）
背景：冲突检查的核心状态机，决定每项的 `DataState`、默认选择和允许的选择（spec §设计 2 dataplan，决策 7、8）。
范围：
- 新建 `internal/syncfile/dataplan.go`、`dataplan_test.go`
- 不许碰：T01 的文件（只引用其中的类型）
- 状态表写成表驱动测试；墓碑过期（30 天）的判定也放在这里（`PruneTombstones(m, now)`）
完成标准：
- [ ] `go test ./internal/syncfile -run PlanData` 通过，覆盖全部 DataState，含 base 缺失（导入场景下两方比较）、墓碑、kindMismatch、tooLarge
- [ ] `go vet ./internal/syncfile` 无输出
