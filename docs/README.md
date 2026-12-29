# 文档索引

新增文档时在这里加一行。视觉规范在根目录的 [DESIGN.md](../DESIGN.md)，各功能的设计记录在 [specs/](../specs/)。

## 使用

- [功能一览](features.md)：各页面和功能分别能做什么
- [已知限制](limitations.md)：没做好的、没在真机上验证过的
- [校验安装包](verify-download.md)：核对下载文件的哈希和构建来源
- [Linux 版](linux.md)：安装包、已支持和未支持的功能
- [日志与诊断](logs.md)：日志在哪、记了什么，怎么导出诊断信息
- [与其他代理软件共存](coexist.md)：端口占用、系统代理恢复、aTrust 兼容
- [Tailscale](tailscale.md)：兼容 Tailscale App，或用内置节点加入 tailnet
- [用 agent 管理 Lanflow](agent.md)：`lanflow mcp`、`lanflow ctl` 和权限分级

## 功能设计

- [界面与交互](design.md)：每个页面的结构、状态、流程和文案
- [手机与平板界面](phone-ui.md)：iOS 和安卓上的导航与布局
- [通知与提示](notifications.md)：什么时候提示、用哪种形式
- [出口识别与地图](exit-map.md)：怎么判断节点出口的位置，地图怎么画
- [规则、覆写、DNS、嗅探与网络信息](advanced.md)：配置怎么合成
- [聚合订阅](aggregate.md)：多个来源合成一个订阅
- [链式代理](chain-proxy.md)：几个节点串成一条链路
- [HTTPS 抓包](capture.md)：选择性解密的方案和实现状态

## 接口与数据格式

- [配置同步](config-sync.md)：`lanflow.yaml` 的格式、加密和冲突处理
- [数据包同步](data-bundle.md)：同步文件夹的 `data/` 目录和 `.lanflow` 导出文件
- [反馈上报接口](feedback-api.md)：自建反馈服务要实现的接口
- [`lanflow.yaml` 的 JSON Schema](schema/lanflow.schema.json)：由 `internal/syncfile` 生成，不手改

## 开发

- [开发、CI 与发布](development.md)：本地运行、测试、目录职责、发版步骤
- [架构](architecture.md)：分层、内核接入、资源占用
- [后台服务与本机接口](service-split.md)：服务与窗口两个进程的分工、权限分级
- [安卓版](phone-android.md)：系统 VPN、内核、构建与签名
- [iOS 版](phone-ios.md)：包隧道扩展、构建与签名

## 已失效

- [早期原型](history/prototype/index.html)：可交互网页，与现在的界面不同，只作参考
