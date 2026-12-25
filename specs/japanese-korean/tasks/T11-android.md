# T11 安卓小组件和通知的日语、韩语
指派：sonnet　　依赖：无
背景：小组件和快捷开关的文字在安卓资源和 Kotlin 里，不经过 `internal/i18n`。
范围：`internal/platform/tunnel/android/kotlin/src/main/` 下新建 `res/values-ja/strings.xml`、`res/values-ko/strings.xml`；`LanflowControls.kt` 里 `if (isZh)` 的文字移到资源里。不改中英文字。
完成标准：
- [ ] 四份 `strings.xml` 的 name 一致（加一个 Go 测试比对）
- [ ] CI 的安卓构建通过；本机没有环境时在报告里写明未验证
