# T01 授权协调与错误类型
指派：opus　　依赖：notifications/T02
背景：后面每一项都靠它区分「用户点的」和「后台要的」。只搭能力，不改任何现有功能的时机。
范围：
- 要改：新建 `internal/platform/perm/`（查询、申请、打开系统设置的接口、结果类型和假实现）
- 要改：`internal/app/` 新增协调部分，并在 `api.go`、`deps.go`、`errors.go` 接入
- 要改：`internal/rpc/errkinds.go` 及需要的转发
- 要改：spec §1.2、§1.4、§5.1 前四行
- 要改：`internal/platform/helper/` 三个平台的取消改为导出的错误 `ErrCanceled`；`internal/app/switches.go` 的 InstallTUNHelper 原样返回并登记到 `errkinds.go`
- 要改：后台来源被挡下时发 `auth` 事件，授权完成后作废（notifications §2.3），不发系统通知
- 不许碰：`internal/view/`；各功能现有的授权调用（权限组件的取消除外）
- 参照：`internal/rpc/errkinds.go` 现有错误类型的传递方式
完成标准：
- [ ] `TestBackgroundNeverPrompts`、`TestResumeAfterGrant`、`TestOnePromptAtATime` 通过
- [ ] 来源是必填参数，漏写编译不过
- [ ] `go test ./internal/app ./internal/rpc ./internal/platform/perm` 通过，加 `-race` 也通过
- [ ] 取消安装权限组件后，窗口端 `errors.Is` 能认出取消，有测试
- [ ] 同一授权项只记一条待处理，授权后移走，有测试
- [ ] 建好 `TestCancelChangesNothing`：按授权项逐行的表，没接入的标为待接入
