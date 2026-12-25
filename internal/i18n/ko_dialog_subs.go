package i18n

// Korean of the dialogs of subscriptions (internal/view/subs).
func init() {
	register(KO, func() map[string]string {
		return map[string]string{
			"粘贴":         "붙여넣기",
			"原始内容，未应用覆写": "오버라이드를 적용하지 않은 원본",
			"留空保留全部":     "비우면 모두 유지",
			"按顺序用正则替换节点名称，可用 $1 引用分组。": "정규식으로 노드 이름을 순서대로 바꾸며 $1로 그룹을 참조합니다.",
			"请填写要查找的内容。":               "찾을 내용을 입력하세요.",
			"移除 %s":                    "%s 제거",
		}
	})
}
