package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lanflow/internal/i18n"
)

// TestCrashDetailSpacing: what is said about the system proxy is a sentence
// of its own in the middle of the notice. English and Korean put a space on
// both sides of it, Chinese and Japanese none before it; without it there is
// one space, not two.
func TestCrashDetailSpacing(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	failed := coreGone{proxyErr: errors.New("boom")}
	for _, c := range []struct{ lang, off, retry, paused string }{
		{i18n.ZH, "", "X。将在 2s 后自动重试启动（第 2/5 次）。",
			"X。短时间内连续崩溃次数过多，已暂停自动重启，请在「日志」中查看原因后手动启动。"},
		{i18n.ZH, "off", "X。{off}将在 2s 后自动重试启动（第 2/5 次）。",
			"X。{off}短时间内连续崩溃次数过多，已暂停自动重启，请在「日志」中查看原因后手动启动。"},
		{i18n.EN, "", "X. Will retry starting automatically in 2s (attempt 2/5).",
			"X. Too many crashes in a short time; automatic restart paused. Check Logs and start manually."},
		{i18n.EN, "off", "X. {off} Will retry starting automatically in 2s (attempt 2/5).",
			"X. {off} Too many crashes in a short time; automatic restart paused. Check Logs and start manually."},
		{i18n.JA, "", "X。2s 後に自動で再起動を試みます（2/5 回目）。",
			"X。短時間に何度も異常終了したため、自動再起動を停止しました。「ログ」で原因を確認して手動で起動してください。"},
		{i18n.JA, "off", "X。{off}2s 後に自動で再起動を試みます（2/5 回目）。",
			"X。{off}短時間に何度も異常終了したため、自動再起動を停止しました。「ログ」で原因を確認して手動で起動してください。"},
		{i18n.KO, "", "X. 2s 후 자동으로 다시 시작합니다(2/5번째).",
			"X. 짧은 시간에 여러 번 비정상 종료되어 더 이상 자동으로 다시 시작하지 않습니다. “로그”에서 원인을 확인한 뒤 직접 시작하세요."},
		{i18n.KO, "off", "X. {off} 2s 후 자동으로 다시 시작합니다(2/5번째).",
			"X. {off} 짧은 시간에 여러 번 비정상 종료되어 더 이상 자동으로 다시 시작하지 않습니다. “로그”에서 원인을 확인한 뒤 직접 시작하세요."},
	} {
		i18n.SetLang(c.lang)
		// Both things there are to say about the proxy.
		offs := []string{""}
		if c.off != "" {
			offs = []string{proxyOffText(coreGone{}), proxyOffText(failed)}
		}
		for _, off := range offs {
			retry, paused := strings.Replace(c.retry, "{off}", off, 1), strings.Replace(c.paused, "{off}", off, 1)
			if got := retryDetail("X", off, 2*time.Second, 1, 5); got != retry {
				t.Errorf("%s retry:\n got %q\nwant %q", c.lang, got, retry)
			}
			if got := pausedDetail("X", off); got != paused {
				t.Errorf("%s paused:\n got %q\nwant %q", c.lang, got, paused)
			}
		}
	}
}
