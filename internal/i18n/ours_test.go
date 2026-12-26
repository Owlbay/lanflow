package i18n

import (
	"fmt"
	"testing"
)

// TestOurs: a message of the app is told from what the system or the core
// says, in every language.
func TestOurs(t *testing.T) {
	was := Lang()
	defer SetLang(was)
	for _, lang := range Languages {
		SetLang(lang)
		for _, text := range []string{
			T("规则已变化，请重试。"),
			Tf("端口 %d 无法使用：%v。已保留原端口 %d。", 7890, "bind: address already in use", 7891),
			fmt.Errorf(T("保存覆写失败：%v"), "open /x: permission denied").Error(),
		} {
			if Ours(text) != text {
				t.Errorf("%s: %q is not told as the app's", lang, text)
			}
		}
		// What a command printed on more lines leaves the words after it.
		for _, format := range []string{"关闭系统代理失败：%v。请在系统设置中手动关闭代理。", "保存覆写失败：%v"} {
			if got, want := Ours(Tf(format, "no such service.\n** Error: 4")), Tf(format, "no such service."); got != want {
				t.Errorf("%s: %q, want %q", lang, got, want)
			}
		}
		for _, text := range []string{
			"",
			"x",
			"disk full",
			"exit status 1",
			"open /x/config.yaml: permission denied",
			"write tcp 127.0.0.1:9090: broken pipe",
			"listen tcp 127.0.0.1:7890: bind: address already in use",
			"yaml: line 12: mapping values are not allowed in this context",
			`level=fatal msg="Parse config error: proxy 3: missing type"`,
			"rules[4] [DOMAIN-SUFFIX,example.com,Proxy] error: proxy [Proxy] not found",
			"The operation couldn’t be completed. (OSStatus error -25293.)",
		} {
			if Ours(text) != "" {
				t.Errorf("%s: %q is taken for the app's", lang, text)
			}
		}
	}
}
