# T27 公共控件和外壳补漏
指派：opus　　依赖：T07、T11、T13、T18、T20

背景：前面各卡发现、但不在它们范围里的公共控件和外壳小问题，集中在这里改。各页自己的小问题在 T28，测试用时在 T29。

要做到：
- `env.Btn` 支持带菜单（点一下开、再点或 Esc 关，读屏角色是菜单按钮）和悬停提示（可带快捷键）。订阅页的 `importAnchor`、代理页的 `addMenuAnchor` 和 500 毫秒的时间判断删掉，改用它；补回订阅页「全部更新」和代理页「全部测速」的 ⌘R / Ctrl+R 提示。手机页头的 `PhonePrimary` 同样适用。
- 对话框滚动区（`env/dialog.go`、`env/sheet.go` 的 `ui.Scroll`）会把贴右边的控件的焦点环裁掉一截：滚动区左右各留约 4 的内边距，再用等量负外边距抵消，补一个测试。
- 安卓手机横屏且左右有安全区时，底栏底色没有铺满整屏：`shell_phone.go` 的 `phoneBottomBar` 用安全区左右值加负外边距和等量内边距，标签位置不变。
- 平板侧栏的两处小问题：英文选中「连接」且有四位数连接时名称被省略；中文放大 2 倍时数量把两个字的名称挤成竖排。改 `shell_sidebar.go`，并让 `TestShellNamesWhole` 查选中项。
- 手机文字放大 2 倍时，页头分段控件的英文在单词中间断行（「Overvi / ew」）：`env.Segment` 放不下时可以横向滚动或换行到单词边界，不断词。
- 手机上刚删除规则就打开「测试规则」，撤销提示会盖住对话框的「测试」按钮：手机对话框打开时提示条要让开底部按钮（`shell_toast.go`），其他带底部按钮的对话框同样。
- 当前出口不在统计数据里时，两个节点可能同色：`env/routecolor.go` 的颜色用完一轮再从头取时，先取图里没出现过的（补测试）。
- 可横滑的分段条 `env.SegmentStrip`（手机统计页的「设备 / 域名 / …」等）还是旧样式，深色下选中项比底色更深，和 `env.Segment` 相反：底色、选中滑块、圆角、高度和字号都改成和 `env.Segment` 一致，所有用到它的页一起核对截图。`env.Segmented` 同样处理，没人用就删。
- `subs/phone.go` 的 `phoneAggregates` 非空分支没人调用了，删掉；`env/phone.go` 的 `PhoneCard` 没人用，也删掉。
- 手机英文放大 2 倍时，页面大标题在单词中间断开（“Overv / iew”）：`shell_phone.go` 里先缩小字号到放得下，仍放不下就单行省略。

范围：
- 改：`internal/view/env/controls*.go`、`dialog.go`、`sheet.go`、`menu.go`、`phone.go`、`routecolor.go`；`internal/view/subs/page.go`、`phone.go`；`internal/view/proxies/page.go`、`phone.go`；`internal/view/shell_sidebar.go`、`shell_phone.go`、`shell_toast.go`；以上对应的测试（`internal/view` 下的新测试尽量放新文件，T28 同时在改这个目录）；用到的 `internal/i18n` 词条
- 不许碰：`internal/app`；T28 的文件；`internal/view/tray_panel*.go`、`shell_update_dialog.go`、`agents.go`、`feedback.go`、`background.go`（T24 正在改）

完成标准（另见 [spec.md](../spec.md) §12）：
- [ ] 新测试 `TestButtonMenu`：点开、再点关、Esc 关后立刻回车能再打开；读屏角色和提示正确
- [ ] 新测试：滚动区里贴右边的开关，焦点环完整
- [ ] 新测试：手机 360 宽、英文、文字 2 倍，页头分段和大标题都不在单词中间断开
- [ ] 新测试：手机上有撤销提示时打开带底部按钮的对话框，按钮点得到
- [ ] `grep -rnE 'importAnchor|addMenuAnchor|PhoneCard' internal/view` 没有结果
