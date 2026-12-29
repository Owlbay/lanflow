package env_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// rowWords are the texts of rowSheet in one language, some of the longest.
type rowWords struct {
	title, ok, cancel                              string
	proto, name, server, port, paste, bad, limit   string
	udp, udpNote, every, everyValue, node, choose  string
	noNode, test, add, remove, group, note, remark string
}

var rowLangs = map[string]rowWords{
	"zh": {"编辑节点", "保存", "取消", "协议", "节点名称", "服务器", "端口", "粘贴", "链接要以 http:// 或 https:// 开头", "下载超时（秒）",
		"启用 UDP", "节点地址、密码、链接和公网 IP 会去掉", "自动更新", "每 24 小时", "落地", "选择节点", "第 2 跳还没有选择", "测试连接", "新建链路", "删除",
		"更新", "优先于订阅规则", "发生了什么"},
	"en": {"Edit Node", "Save", "Cancel", "Protocol", "Node name", "Server", "Port", "Paste", "The link has to start with http:// or https://", "Download timeout (seconds)",
		"Enable UDP", "Node addresses, passwords, links and your public IP are left out", "Update automatically in the background", "Every 24 hours", "Exit", "Choose a node", "The second hop has not been chosen yet", "Test connection", "New chain", "Delete",
		"Updates", "Goes before the subscription's rules", "What happened"},
	"ja": {"ノードを編集", "保存", "キャンセル", "プロトコル", "ノード名", "サーバー", "ポート", "ペースト", "リンクは http:// または https:// で始まる必要があります", "ダウンロードの制限時間（秒）",
		"UDP を有効にする", "ノードのアドレス、パスワード、リンク、パブリック IP は取り除かれます", "サブスクリプションの自動更新", "24 時間ごと", "出口", "ノードを選択", "2 番目のホップがまだ選択されていません", "接続をテスト", "チェーンを新規作成", "削除",
		"更新", "サブスクリプションのルールより優先されます", "何が起きましたか"},
	"ko": {"노드 편집", "저장", "취소", "프로토콜", "노드 이름", "서버", "포트", "붙여넣기", "링크는 http:// 또는 https://로 시작해야 합니다", "다운로드 제한 시간(초)",
		"UDP 사용", "노드 주소, 비밀번호, 링크, 공인 IP는 제거됩니다", "백그라운드에서 자동 업데이트", "24시간마다", "출구", "노드 선택", "두 번째 홉을 아직 선택하지 않았습니다", "연결 테스트", "새 체인 만들기", "삭제",
		"업데이트", "구독 규칙보다 우선합니다", "무슨 일이 있었나요"},
}

// rowSheet is a dialog with every kind of row, in every state.
func rowSheet(c *ui.Context, open *bool, w rowWords, v *rowValues, wrong bool) {
	bad, noNode := "", ""
	if wrong {
		bad, noNode = w.bad, w.noNode
	}
	env.Dialog(c, open, env.DialogOptions{Title: w.title, Cancel: w.cancel, OK: &env.Btn{Label: w.ok}}, func() {
		env.RowGroup(c, func() {
			env.RowChoice(c, env.RowChoiceOptions{Label: w.proto, Value: "VMess", Options: []string{"VMess", "Trojan"}})
			env.RowInput(c, &v.name, env.RowInputOptions{Label: w.name})
			env.RowInput(c, &v.server, env.RowInputOptions{Label: w.server, Placeholder: "example.com", Err: bad, Button: &env.Btn{Label: w.paste}})
			env.RowInput(c, &v.empty, env.RowInputOptions{Label: w.port, Placeholder: "443", Err: bad})
			env.RowInput(c, &v.limit, env.RowInputOptions{Label: w.limit, Placeholder: "30", Disabled: true})
			env.RowInput(c, &v.text, env.RowInputOptions{Label: w.remark, Lines: 3})
		})
		env.RowGroup(c, func() {
			env.RowSwitch(c, w.udp, "", &v.on)
			env.RowSwitch(c, w.udp+" 2", w.udpNote, &v.off)
			env.RowChoice(c, env.RowChoiceOptions{Label: w.every, Value: w.everyValue, Options: []string{w.everyValue}})
			env.RowChoice(c, env.RowChoiceOptions{Label: w.node, Empty: w.choose, Err: noNode, Pick: &env.PickOptions{Title: w.choose, Value: &v.node}})
			env.RowChoice(c, env.RowChoiceOptions{Label: w.node + " 2", Value: "🇯🇵 日本 东京 IEPL 专线 03 | 三网优化 | x1.5 倍率 07", Pick: &env.PickOptions{Title: w.choose, Value: &v.node}, Disabled: true})
		}, env.RowGroupOptions{Title: w.group, Note: w.note})
		env.RowGroup(c, func() {
			env.RowAction(c, env.Btn{Label: w.add, Icon: "plus"})
			env.RowAction(c, env.Btn{Label: w.test, Busy: true})
			env.RowAction(c, env.Btn{Label: w.test + " 2"}, env.RowResult{Text: "86 ms"})
			env.RowAction(c, env.Btn{Label: w.test + " 3", Disabled: true}, env.RowResult{Text: w.bad, Failed: true})
		})
		env.RowGroup(c, func() { env.RowAction(c, env.Btn{Label: w.remove, Kind: env.Danger}) })
	}, nil)
}

type rowValues struct {
	name, server, empty, limit, text, node string
	on, off                                bool
}

func newRowValues() *rowValues {
	return &rowValues{name: "东京 03", server: "sub.example.com/api/v1/client/subscribe?token=0123456789abcdef0123456789abcdef", text: "第一行\n第二行", on: true}
}

// TestRowsSnapshot draws the rows on every form, in both appearances, in every
// language, small and large: nothing goes past the panel's sides, or over what
// is beside it. With LANFLOW_SNAP_DIR set it writes them there as
// dialog-rows-*.png.
func TestRowsSnapshot(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	for _, tc := range []struct {
		name  string
		form  env.Form
		w, h  int
		dark  bool
		lang  string
		scale float32
		wrong bool
		high  bool
	}{
		{"desktop-light", env.FormDesktop, 700, 1200, false, "zh", 1, false, false},
		{"desktop-dark-wrong", env.FormDesktop, 700, 1300, true, "zh", 1, true, false},
		{"desktop-ja-wrong", env.FormDesktop, 700, 1300, false, "ja", 1, true, false},
		{"desktop-en-large", env.FormDesktop, 700, 2600, false, "en", 2, true, false},
		{"desktop-contrast", env.FormDesktop, 700, 1300, false, "ko", 1, true, true},
		{"tablet-light", env.FormTablet, 800, 1500, false, "ko", 1, false, false},
		{"tablet-dark-wrong", env.FormTablet, 800, 1500, true, "en", 1, true, false},
		{"phone-light", env.FormPhone, 390, 1500, false, "zh", 1, false, false},
		{"phone-dark-wrong", env.FormPhone, 390, 1500, true, "zh", 1, true, false},
		{"phone-360-en-wrong", env.FormPhone, 360, 1600, false, "en", 1, true, false},
		{"phone-360-ja-wrong", env.FormPhone, 360, 1700, true, "ja", 1, true, false},
		{"phone-360-ko-large", env.FormPhone, 360, 2400, false, "ko", 1.6, true, false},
		{"phone-360-ja-largest", env.FormPhone, 360, 3400, false, "ja", 2, true, false},
		{"phone-contrast", env.FormPhone, 390, 1500, true, "zh", 1, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newRowValues()
			d := newDialogTest(tc.form, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark, Preferences: ui.Preferences{TextScale: tc.scale, HighContrast: tc.high}},
				func(c *ui.Context, open *bool) { rowSheet(c, open, rowLangs[tc.lang], v, tc.wrong) })
			if dir == "" {
				return
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "dialog-rows-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, d.fullImage()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
