package app

import (
	"errors"
	"strings"
	"testing"

	"lanflow/internal/i18n"
)

// What holds now is said in whole sentences: English and Korean put a space
// between two, Chinese and Japanese none.
func TestSentences(t *testing.T) {
	for _, c := range []struct {
		parts []string
		want  string
	}{
		{nil, ""},
		{[]string{"", ""}, ""},
		{[]string{"", "甲。"}, "甲。"},
		{[]string{"甲。", "", "乙。"}, "甲。乙。"},
		{[]string{"One.", "Two."}, "One. Two."},
	} {
		if got := sentences(c.parts...); got != c.want {
			t.Errorf("sentences(%q) = %q, want %q", c.parts, got, c.want)
		}
	}
}

// The core's log is on 日志; a notice keeps only why the core went away.
func TestWithoutCoreLog(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		for _, text := range []string{
			"exit status 2" + i18n.T(recentLogKeys[0]) + "level=fatal msg=x",
			i18n.Tf("系统 VPN 已断开，最近日志：\n%s", "level=fatal msg=x"),
			i18n.Tf("系统 VPN 已断开（%s），最近日志：\n%s", "signal 9", "level=fatal msg=x"),
		} {
			if got := withoutCoreLog(errors.New(text)); got == "" || strings.Contains(got, "\n") || strings.Contains(got, "level=") {
				t.Errorf("%s: %q of %q", lang, got, text)
			}
		}
		if got := withoutCoreLog(errors.New("exit status 2\nlevel=fatal msg=x")); got != "exit status 2" {
			t.Errorf("%s: %q", lang, got)
		}
	}
	if got := withoutCoreLog(nil); got != "" {
		t.Errorf("no error: %q", got)
	}
}
