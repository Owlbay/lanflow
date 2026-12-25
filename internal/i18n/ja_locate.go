package i18n

// Japanese of the exit path notes (internal/locate).
func init() {
	register(JA, func() map[string]string {
		return map[string]string{
			// internal/locate/analyze.go
			"%d 跳链式代理":                      "%d ホップのプロキシチェーン",
			"IP 归属%s，实际经%s机房":               "IP の登録地は%sですが、実際には%sのデータセンターを経由しています",
			"名称为%s，实测出口在%s":                 "名称は%sですが、実測した出口は%sです",
			"延迟 %d ms 低于 %s→%s 的物理下限 %d ms": "遅延 %d ms は %s→%s の物理的な下限 %d ms を下回っています",
			// internal/locate/direct.go
			"找不到物理网卡，无法实测本机出口：%v":    "物理ネットワークインターフェースが見つからず、この端末の出口を実測できません：%v",
			"无法绑定物理网卡 %s，未实测本机出口：%v": "物理ネットワークインターフェース %s をバインドできず、この端末の出口を実測しませんでした：%v",
			"经物理网卡 %s 获取本机出口信息失败：%v": "物理ネットワークインターフェース %s 経由でこの端末の出口情報を取得できませんでした：%v",
		}
	})
}
