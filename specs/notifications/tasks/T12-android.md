# T12 安卓通知渠道与断开通知
指派：opus　　依赖：T04、permission-on-use/T05
背景：渠道名是「mygo」，被别的 VPN 顶掉没有提示，锁屏完全公开。
范围：
- 要改：`internal/platform/tunnel/android/kotlin/src/main/kotlin/lanflow/internal/platform/tunnel/android/` 的 `LanflowVpnService.kt`、`LanflowNotices.kt`，`internal/platform/tunnel/android/` 的 Go 侧（重新生成绑定）、`internal/view/notify_android.go`
- 要改：三个本地化渠道、旧渠道清理、锁屏公开版、应用被杀后点击直达；查询每个渠道是否在系统里被关掉
- 要改：spec §7 安卓部分
- 要改：`Notify` 增加键参数，新增按键撤回；删掉 `LanflowNotices` 里的权限申请，没授权直接返回
- 不许碰：`LanflowTileService.kt`、小组件
完成标准：
- [ ] 渠道和按钮四种语言都有，没有英文兜底
- [ ] 划掉常驻通知不影响 VPN
- [ ] 安卓编译通过；真机验证项写进报告
- [ ] 同一个键第二次发送是替换，按键撤回后通知消失
