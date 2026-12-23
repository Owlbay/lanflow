package view

import (
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestPhoneNet: 网络 on a phone shows the VPN in place of the system proxy
// and TUN.
func TestPhoneNet(t *testing.T) {
	_, s, tt := newPhoneTest(t)
	s.navigate(env.Net, "")
	tt.Frame()
	if !tt.HasText("VPN") || tt.HasText(i18n.T("系统代理")) || tt.HasText(i18n.T("TUN 模式")) {
		t.Errorf("网络 on a phone: want the VPN line and no system proxy or TUN; texts %q", tt.Texts())
	}
}
