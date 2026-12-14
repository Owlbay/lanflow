# T09 Android：SAF 文件夹与 .lanflow 导出导入
指派：opus　　依赖：T04
背景：Android 没有 iCloud，只能通过 SAF 文件夹或 `.lanflow` 文件互通（决策 14，开放问题 1）。
范围：
- 先调研 mygo（`.mygo/android/.../HostImpl.kt`）中 `OPEN_DOCUMENT_TREE` 和 `CREATE_DOCUMENT` 返回的是路径还是 URI，并把结论写进本卡
- 如果返回的是 URI：在 mygo 插件层（`PluginRegistry` / `Plugins.kt` 的方式）提供 SAF 读写、列目录、rename 的桥接，Go 侧放在 `internal/app/datafs_android.go`
- 先保证 `.lanflow` 导出导入可用，再做文件夹持续同步
- 不许碰：mygo vendored 的上游文件，除非这是唯一的路径，并且要在卡中说明
完成标准：
- [ ] `scripts/build-core-android.sh`（JDK 17）编译通过
- [ ] `go test ./internal/app -run DataBundle` 通过
- [ ] 经用户同意后在模拟器中验证：导出的 `.lanflow` 能在 macOS VM 中导入

## 调研结论（T09，2026-12-14，读 `.mygo/android/mygo/src/main/java/dev/mygo/HostImpl.kt` 与 mygo v0.11.1 `internal/mobile`，未在模拟器上运行验证）

- `OPEN_DOCUMENT`（`mygo.Dialog.Open`，选文件）：`activityResult` 把选中的 `content://` 文档逐个复制到 `cacheDir/picked/<纳秒>/<显示名>`，交给 Go 的是**可读的本地路径**（副本）。`.lanflow` 导入可以直接用。
- `CREATE_DOCUMENT`：手机上的 `mygo.Dialog.Save` 不弹系统对话框，只返回 `TempDir/save*/<名称>` 这个临时路径（`internal/mobile/services.go`）；真正弹 `ACTION_CREATE_DOCUMENT` 的是 `mygo.Dialog.SaveCopy(path, name)`：Kotlin 的 `saveFile` 把 Go 已写好的 `path` 复制进用户选的 URI，返回的是 **`content://` URI 字符串**，不是路径。所以 `.lanflow` 导出在手机上的做法是：`Dialog.Save` 取临时路径 → `ExportLanflowPack(临时路径, …)` → `Dialog.SaveCopy(临时路径, 文件名)`。服务层是路径接口，不用改。
- `OPEN_DOCUMENT_TREE`（`Dialog.Open` 且 `Directory: true`）：拿到的是树 URI（`content://…/tree/…`），但 `activityResult` 同样调用 `copyToFile(树 URI)`，对树 URI 做 `query`/`openInputStream`；DocumentsProvider 不接受裸树 URI（没有 `/document/` 段），按代码会抛异常，Go 端只收到错误（未实机验证）。既不返回路径，也不返回 URI，也没有 `takePersistableUriPermission`。**结论：Android 上目前选不了文件夹**（现有 `lanflow.yaml` 文件夹同步的「选择文件夹」在 Android 上同样不可用）。要做文件夹同步，必须自建选择器（`ACTION_OPEN_DOCUMENT_TREE` + 持久授权）和 SAF 读写桥接。
- 只有改 vendored 的 `HostImpl.kt` 才能修好 mygo 自带的目录选择，这不是唯一的路径（`PluginHost.startForResult` 或项目现有的原生模块都能自建选择器），所以没有改上游文件。
- 文件夹持续同步这一部分没有实现，原因是需要先做几项 spec 没写的设计决定，见 `reports/T09.md`。
