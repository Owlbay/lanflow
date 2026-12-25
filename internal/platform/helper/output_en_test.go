package helper

import (
	"testing"

	"lanflow/internal/i18n"
)

// TestHelperOutput: what an elevated helper command printed is translated,
// and the words osascript puts around it stay.
func TestHelperOutput(t *testing.T) {
	const out = "log line\n0:60: execution error: lanflow-helper: 安装权限组件需要管理员权限 (1)\n"
	const prefix = "0:60: execution error: lanflow-helper: "
	if got, want := helperOutput(out), prefix+"安装权限组件需要管理员权限 (1)"; got != want {
		t.Errorf("Chinese: %q, want %q", got, want)
	}
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for in, want := range map[string]string{
		out: prefix + "Installing the helper needs administrator rights (1)",
		"lanflow-helper: 写入配置失败: disk full": "lanflow-helper: Failed to write the config: disk full",
		"some other program failed\n":       "some other program failed",
		"":                                  "",
	} {
		if got := helperOutput(in); got != want {
			t.Errorf("helperOutput(%q) = %q, want %q", in, got, want)
		}
	}
}
