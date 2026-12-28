package i18n

// Korean of en_helper.go.
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"需要重新安装权限组件": "권한 도우미 재설치 필요",
			"已安装的权限组件（%s）与 Lanflow 自带的版本（%s）不一致，TUN 模式暂不可用。": "설치된 권한 도우미(%s)가 Lanflow에 포함된 버전(%s)과 달라 TUN 모드를 사용할 수 없습니다.",
			"已安装的权限组件与这个版本的 Lanflow 不兼容，TUN 模式暂不可用。":         "설치된 권한 도우미가 이 버전의 Lanflow와 호환되지 않아 TUN 모드를 사용할 수 없습니다.",
			"Mihomo 内核已更新，权限组件登记的还是旧内核，TUN 模式暂不可用。":          "Mihomo 코어가 업데이트되었지만 권한 도우미에는 이전 코어가 등록되어 있어 TUN 모드를 사용할 수 없습니다.",
			"重新安装权限组件": "권한 도우미 다시 설치",
			"重新安装":     "다시 설치",
			"关闭 TUN":   "TUN 끄기",
			"重新安装…":    "다시 설치…",
		}
	})
}
