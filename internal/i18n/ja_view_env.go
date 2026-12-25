package i18n

// Japanese of the shared formatting and page helpers (internal/view/env).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			// internal/view/env/env.go
			"规则|页":            "ルール",
			"正在下载 Mihomo %s…": "Mihomo %s をダウンロード中…",
			" %s / %s（%d%%）":  " %s / %s（%d%%）",
			"正在校验 Mihomo %s…": "Mihomo %s を検証中…",
			"正在安装 Mihomo %s…": "Mihomo %s をインストール中…",
			"正在启动新内核…":        "新しいコアを起動中…",
			"正在处理 Mihomo %s…": "Mihomo %s を処理中…",

			// internal/view/env/switch.go
			"正在连接": "接続中",
			"正在断开": "切断中",

			// internal/view/env/undo.go
			"撤销|删除": "元に戻す",

			// internal/view/env/dialog.go
			"放大窗口": "拡大",
			"还原大小": "元のサイズ",

			// internal/view/env/format.go
			"刚刚":     "たった今",
			"%d 分钟前": "%d 分前",
			"今天 %s":  "今日 %s",
			"昨天":     "昨日",
			"域名后缀":   "ドメイン末尾",
			"完整域名":   "ドメイン",
			"域名关键字":  "ドメイン語句",
			"进程名":    "プロセス名",
			"拒绝":     "拒否",

			// internal/view/env/tun.go
			"TUN 模式已关闭": "TUN モードはオフです",
			"TUN 模式已开启": "TUN モードはオンです",
			"安装权限组件":    "特権ヘルパーをインストール",
			"TUN 模式需要一个随系统运行的权限组件来创建虚拟网卡。安装时会请求管理员权限，只需一次。": "TUN モードには、仮想インターフェースを作成する特権ヘルパー（システムと一緒に動作）が必要です。インストール時に一度だけ管理者権限を求めます。",
			"安装并开启": "インストールしてオン",
			"权限组件已安装，但暂时无法连接。请稍后再试一次": "特権ヘルパーはインストールされましたが、現在接続できません。少し待ってから再度お試しください",
			"权限组件已安装，TUN 模式已开启":       "特権ヘルパーをインストールし、TUN モードをオンにしました",

			// internal/view/env/golink.go
			"设置 › 代理":  "設定 › プロキシ",
			"设置 › TUN": "設定 › TUN",
			"设置 › DNS": "設定 › DNS",
			"设置 › 嗅探":  "設定 › スニッフィング",
			"设置 › 高级":  "設定 › 詳細",
			"设置 › 同步":  "設定 › 同期",
			"前往%s":     "%sを開く",
		}
	})
}
