package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The VPN went down and the core is stopped, so that the overview has no reason
// to give: a card does there, too, with 重新连接. It does not say again what the
// overview gives as the reason of an error.
func TestVPNEndShows(t *testing.T) { mobileLooks(t, testVPNEndShows) }

func testVPNEndShows(t *testing.T) {
	shows := func(t *testing.T, tt *ui.Tester, want bool) {
		t.Helper()
		settleToast(tt)
		_, again := tt.AccessByRole(ui.RoleButton, "重新连接")
		if says := tt.HasText("怎么断的"); says != want || again != want {
			t.Errorf("says why: %v, 重新连接: %v, want %v: %q", says, again, want, tt.Texts())
		}
	}
	for _, ev := range []app.EventID{app.EvVPNDown, app.EvVPNTaken} {
		n := app.NewNotice(ev, "VPN 已断开", "怎么断的")
		for _, p := range []env.Page{env.Overview, env.Proxies} {
			t.Run(string(ev)+", in front of "+string(p), func(t *testing.T) {
				_, s, tt := newPhoneTest(t)
				setCore(s, model.CoreStopped, "")
				s.navigate(p, "")
				settlePhone(tt)
				queueNotice(s, n)
				shows(t, tt, true)
				s.navigate(env.Overview, "") // it stands there as well
				shows(t, tt, true)
			})
		}
		t.Run(string(ev)+", back in front", func(t *testing.T) {
			api, s, tt := newPhoneTest(t)
			setCore(s, model.CoreStopped, "")
			settlePhone(tt)
			s.SetBackground(true)
			api.PushNotice(n)
			s.SetBackground(false)
			shows(t, tt, true)
		})
		t.Run(string(ev)+", as the app opens", func(t *testing.T) {
			api, s, tt := newPhoneTest(t)
			setCore(s, model.CoreStopped, "")
			api.PushNotice(n)
			told(s)
			s.began, s.wasFront = false, false // before the first frame
			shows(t, tt, true)
		})
	}
	t.Run("the overview has the reason", func(t *testing.T) {
		_, s, tt := newPhoneTest(t)
		setCore(s, model.CoreError, "启动不了")
		n := app.NewNotice(app.EvVPNDown, "VPN 已断开", "怎么断的")
		queueNotice(s, n)
		shows(t, tt, false)
		if !tt.HasText("启动不了") {
			t.Fatalf("and gives none: %q", tt.Texts())
		}
		s.navigate(env.Proxies, "")
		queueNotice(s, n)
		shows(t, tt, true)
		s.navigate(env.Overview, "")
		shows(t, tt, false)
	})
}
