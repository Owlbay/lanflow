package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
)

// TestRuntimeSource: the layer names of the runtime config are translated,
// an override's own name is not, even one with a "|" in it.
func TestRuntimeSource(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, tc := range []struct{ src, zh, en string }{
		{"订阅", "订阅", "Subscription"},
		{"订阅覆写", "订阅覆写", "Subscription Override"},
		{"澜流设置", "澜流设置", "Lanflow Settings"},
		{"aTrust 兼容", "aTrust 兼容", "aTrust Compatibility"},
		{"我的|覆写", "我的|覆写", "我的|覆写"},
		{"", "", ""},
	} {
		i18n.SetLang(i18n.ZH)
		if got := runtimeSource(tc.src); got != tc.zh {
			t.Errorf("%q in Chinese: %q, want %q", tc.src, got, tc.zh)
		}
		i18n.SetLang(i18n.EN)
		if got := runtimeSource(tc.src); got != tc.en {
			t.Errorf("%q in English: %q, want %q", tc.src, got, tc.en)
		}
	}
}

// TestSyncOffInEnglish: the sync location's value is the state Off, not
// the action Close.
func TestSyncOffInEnglish(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	p.tab = tabSync
	tt := ui.NewTester(p.View, 1000, 1300)
	if !tt.HasText("Off") || tt.HasText("Close") {
		t.Fatalf("sync location: %q", tt.Texts())
	}
}

// TestSecretStoreWording: Windows keeps secrets in the credential manager,
// which the feedback token's and the auth key's notes name.
func TestSecretStoreWording(t *testing.T) {
	for _, mac := range []bool{true, false} {
		e, _ := testEnv(fake.NewInstant())
		e.Mac, e.Windows = mac, !mac
		p := New(e)
		p.fbk.open, p.tsBuiltin.open = true, true
		tt := ui.NewTester(func(c *ui.Context) {
			s := e.API.Settings()
			p.feedbackConfigDialog(c, c.Theme(), s, e.API.FeedbackInfo())
			p.tailscaleBuiltinDialog(c, c.Theme(), s, e.API.Status())
		}, 1180, 780)
		want, not := "保存在系统钥匙串中", "保存在系统凭据管理器中"
		if !mac {
			want, not = not, want
		}
		if n := strings.Count(strings.Join(tt.Texts(), "\n"), want); n != 2 || tt.HasText(not) {
			t.Errorf("mac %v: %q %d times in %q", mac, want, n, tt.Texts())
		}
	}
}
