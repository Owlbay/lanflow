# T57 Linux 和 Windows 字体下的共用控件和外壳
指派：opus　　依赖：T54
背景：同 T56，这张卡管共用控件、外壳和代理页。
范围：`internal/view/env`、外壳和侧栏、`internal/view/proxies`，以及 `internal/view` 根目录里 T56 没列的测试。
- `env`：`TestSegmentInRow`、`TestSegmentShowsTexts`、`TestInputErrorShows`、`TestNodeName`、`TestLargeText`
- 外壳：`TestShellSidebarFits`、`TestShellNamesWhole`、`TestPhonePageTops`、`TestWidePageTops`、`TestPhoneJumpTitle`、`TestPhoneSegmentStripFades`、`TestPhoneWordsWhole`
- 代理：`TestChainWholeOnPhone`、`TestLongNodeNames`、`TestPhoneCardFits`、`TestPhoneCardKeepsHeight`
完成标准：同 T56。
