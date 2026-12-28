package i18n

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// shownAs gives the label a Chinese text means when it quotes a shorter
// name than the control shows.
var shownAs = map[string]string{
	"允许局域网": "允许局域网连接",
	"跳过":    "自定义跳过", // capture_check.go: the filter's field
	"位置":    "定位",    // what Windows calls the permission
}

var (
	quotedName = regexp.MustCompile(`[「“]([^「」“”%]+)[」”]`)
	// A path written without quotes: 请在 设置 › 关于 中填写.
	barePath = regexp.MustCompile(`(?:^|[^统])(设置(?: [›→] [^\s，。；、）」]+)+)`)
	pathSep  = regexp.MustCompile(` [›→] `)
)

// TestQuotedNames: a text that names a page, button or setting names it as
// the interface does. A key quotes the Chinese label, so its translation
// must quote that label's translation, letter for letter.
func TestQuotedNames(t *testing.T) {
	quotes := map[string][2]string{JA: {"「", "」"}, KO: {"“", "”"}}
	for _, lang := range []string{JA, KO} {
		table, wire := catalogOf(lang).table(), wireKeys(lang)
		// What a Chinese label may be called: a label that means different
		// things in different places has an entry per context.
		names := map[string][]string{}
		for k, v := range table {
			if wire[k] {
				continue
			}
			label, _, _ := strings.Cut(k, "|")
			names[strings.TrimSuffix(label, "…")] = append(names[strings.TrimSuffix(label, "…")], strings.TrimSuffix(v, "…"))
		}
		translations := func(label string) []string {
			if long := shownAs[label]; long != "" {
				label = long
			}
			return names[strings.TrimSuffix(label, "…")]
		}
		checked := 0
		for k, v := range table {
			var said []string // the parts of every quoted name
			for rest := v; ; {
				_, after, ok := strings.Cut(rest, quotes[lang][0])
				if !ok {
					break
				}
				name, tail, _ := strings.Cut(after, quotes[lang][1])
				for _, part := range pathSep.Split(name, -1) {
					said = append(said, strings.TrimSuffix(part, "…"))
				}
				rest = tail
			}
			for _, m := range quotedName.FindAllStringSubmatch(k, -1) {
				for _, part := range pathSep.Split(m[1], -1) {
					want := translations(part)
					if want == nil {
						continue // a value or another program's name
					}
					checked++
					if !slices.ContainsFunc(want, func(w string) bool { return slices.Contains(said, w) }) {
						t.Errorf("%s of %q must name 「%s」 as the interface does, %q: %q", lang, k, part, want, v)
					}
				}
			}
			for _, m := range barePath.FindAllStringSubmatch(k, -1) {
				parts := pathSep.Split(m[1], -1)
				if translations(parts[1]) == nil {
					continue // into the operating system's settings
				}
				for _, part := range parts {
					want := translations(part)
					checked++
					if !slices.ContainsFunc(want, func(w string) bool { return strings.Contains(v, w) }) {
						t.Errorf("%s of %q must name %s as the interface does, %q: %q", lang, k, part, want, v)
					}
				}
			}
		}
		if checked < 150 {
			t.Errorf("%s: only %d names checked; does the scan still see them?", lang, checked)
		}
	}
}

// terms are the words specs/japanese-korean/spec.md settles, and those the
// tables settled since: where the Chinese says key (and not except), the
// translation must not say wrong, the other words the same thing was once
// called. One thing with two names reads as two things.
var terms = []struct{ lang, key, except, wrong, right string }{
	{JA, `全局`, ``, `全体`, "グローバル"},
	{JA, `配置`, `设置|未配置|已配置`, `設定`, "構成"},
	{JA, `配置同步|配置文件|运行时配置|当前配置`, ``, `設定の同期|設定ファイル|実行時の設定|現在の設定`, "構成"},
	{JA, `导入`, ``, `インポート|取り込`, "読み込み"},
	{JA, `下载`, `取得|拿新节点`, `取得`, "ダウンロード"},
	{JA, `检测`, `检测到|检测不到|未检测到|检测的结果|检测程序`, `確認|検査`, "チェック"},
	{JA, `实测`, ``, `測定`, "実測"},
	{JA, `安装权限组件|权限组件已安装`, ``, `導入`, "インストール"},
	{JA, `设备`, `设备管理|设备名`, `デバイス`, "端末"},
	{JA, `默认`, `默认路由`, `デフォルト`, "既定"},
	{JA, `泄漏`, `阻止 WebRTC`, `漏洩|リーク`, "漏れ"}, // uBlock Origin's own option
	{JA, `机房`, ``, `ホスティング`, "データセンター"},
	{JA, `地理数据`, ``, `地理データ|位置データ`, "Geo データ"},
	{JA, ``, ``, `インターフェイス|サーバ(?:[^ー]|$)|ブラウザ(?:[^ー]|$)|ユーザ(?:[^ー]|$)`, "インターフェース、サーバー、ブラウザー、ユーザー"},
	{JA, `网卡`, ``, `アダプター|ネットワークカード`, "インターフェース"},
	{JA, ``, ``, `[ぁ-んァ-ヶ一-龠々](?:IP|DNS|DB|ASN|TUN|UDP)|(?:IP|DNS|ASN|TUN|UDP)[ぁ-んァ-ヶ一-龠々]`, "a space between Japanese and Latin letters"},
	{JA, ``, ``, `[“”]`, "「」"},
	{KO, `全局`, `全局搜索`, `글로벌|전체`, "전역"},
	{KO, `配置`, `设置|未配置|设定|改用自动配置`, `설정`, "구성"},
	{KO, `机房`, ``, `데이터센터|호스팅`, "데이터 센터"},
	{KO, `地理数据|地理库`, ``, `지리`, "지오"},
	{KO, `测速|测试.*延迟`, ``, `측정|지연 테스트`, "지연 시간 테스트"},
	{KO, `实测`, ``, `측정`, "실측"},
	{KO, `检测`, `检测到|检测不到|检测的结果|联网`, `점검|확인 간격`, "검사"},
	{KO, `清空|清除`, ``, `비우|비웠`, "지우"},
	{KO, `代理集合`, ``, `제공자`, "프록시 프로바이더"},
	{KO, `落地`, ``, `착지|랜딩`, "출구"},
	{KO, `国内`, ``, `국내`, "중국"}, // 국내 is Korea to a Korean reader
	{KO, `重启|重新启动`, ``, `재시작|재부팅`, "다시 시작"},
	{KO, `暂停`, ``, `일시정지|일시중지`, "일시 중지"},
	{KO, `密码`, `口令|登录密码`, `암호(?:[^화]|$)`, "비밀번호"}, // 암호 is the 口令, and what macOS calls its own
	{KO, `泄漏`, `阻止 WebRTC`, `유출|누수`, "누출"},
	{KO, `更多`, ``, `더 보기`, "더보기"},
	{KO, ``, ``, `[「」『』]`, "“”"},
}

// TestOneWordPerTerm keeps the tables to the settled words.
func TestOneWordPerTerm(t *testing.T) {
	for _, term := range terms {
		key, except, wrong := regexp.MustCompile(term.key), regexp.MustCompile(term.except), regexp.MustCompile(term.wrong)
		met := false
		for k, v := range catalogOf(term.lang).table() {
			if !key.MatchString(k) || term.except != "" && except.MatchString(k) {
				continue
			}
			met = true
			if bad := wrong.FindString(v); bad != "" {
				t.Errorf("%s of %q says %q for %q, not %q: %q", term.lang, k, bad, term.key, term.right, v)
			}
		}
		if !met {
			t.Errorf("%s: no key has %q any more", term.lang, term.key)
		}
	}
}
