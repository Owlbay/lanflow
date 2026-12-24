# A08 安卓小组件和通知图标
指派：opus　　依赖：A06

背景：原在 A06 里，派工前核对发现通知图标要自己发通知，单独成卡。

要做到：
- 安卓 10、11 的小组件：系统换深浅后，现在文字留旧色、底色换新色，看不清。跟随系统时，按更新那一刻的外观把底、胶囊、模式底、按钮、状态圆点全部定成同一套，等下次更新再一起换。不改布局。
- 小组件的颜色对应到令牌：运行按钮底 `OkText` 浅色值，启动按钮底 `Accent`，出错按钮底 `BadFill`，三个都用纯色；模式文字和图标、下载用 `AccentText`；运行状态 `OkText`，出错 `BadText`，次要文字 `Muted`，上传 `Up`。底色和边框不变。
- 事件通知用波浪线小图标，不是实心方块。框架没有这个选项，在 `android.go` 的接口上加一个发通知的方法，用 `mygo native check` 重新生成绑定。没有通知权限时照现在的方式申请；点通知能打开应用，内核崩溃的通知打开日志页。

范围：
- 改：`internal/platform/tunnel/android/`、`main_phone.go`、`internal/view/shell.go` 的 `systemNotify`（只加一行调用）、对应测试
- 不许碰：隧道和 VPN 的逻辑、小组件的布局；不升级依赖，不下载

完成标准：
- [ ] Go 测试核对上面列出的名字：`colors.xml` 的浅深两套与 `tokens.go` 相同，图形里写死的值与 `colors.xml` 相同
- [ ] 有 Java 环境就编译 Kotlin；没有就写明没验证，并用现有测试方式检查源码
- [ ] `go vet ./...`、`go test . ./internal/platform/... ./internal/view` 通过
