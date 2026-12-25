package helper

import (
	"strings"
	"testing"

	"lanflow/internal/i18n"
)

// TestHelperOutput: of what an elevated helper command printed the user gets why
// it failed, translated, and neither its log nor the words of osascript. That
// ends the lines with \r, and puts the exit status after the last.
func TestHelperOutput(t *testing.T) {
	const (
		log   = "2026/12/26 04:00:00 install 0.1.14\r2026/12/26 04:00:40 install failed: 安装权限组件需要管理员权限\r"
		out   = "0:60: execution error: " + log + "lanflow-helper: 安装权限组件需要管理员权限 (1)\n"
		quote = "安装权限组件需要管理员权限（helper.log: lanflow-helper 0.2.0 starting | lanflow-helper: 监听失败）"
	)
	for in, want := range map[string]string{
		out: "安装权限组件需要管理员权限",
		"0:60: execution error: lanflow-helper: 安装权限组件需要管理员权限 (1)":                                             "安装权限组件需要管理员权限",
		strings.ReplaceAll(out, "\r", "\r\n"):                                                                  "安装权限组件需要管理员权限",
		"0:60: execution error: lanflow-helper: log dir: x\rlanflow-helper: 写入配置失败 (1)":                        "写入配置失败",
		"0:60: execution error: " + log + "lanflow-helper: " + quote + " (1)":                                  quote,
		"0:60: execution error: lanflow-helper: " + quote + " (1)":                                             quote,
		"0:60: execution error: sh: /private/var/tmp/lanflow-helper.x/lanflow-helper: Permission denied (126)": "0:60: execution error: sh: /private/var/tmp/lanflow-helper.x/lanflow-helper: Permission denied (126)",
	} {
		if got := helperOutput(in); got != want {
			t.Errorf("Chinese: helperOutput(%q) = %q, want %q", in, got, want)
		}
	}
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for in, want := range map[string]string{
		out: "Installing the helper needs administrator rights",
		"2026/12/26 04:00:40 install failed: x\nlanflow-helper: 写入配置失败: disk full\n": "Failed to write the config: disk full", // pkexec
		"some other program\rfailed\n": "failed",
		"":                             "",
	} {
		if got := helperOutput(in); got != want {
			t.Errorf("helperOutput(%q) = %q, want %q", in, got, want)
		}
	}
}
