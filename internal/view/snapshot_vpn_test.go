package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// vpnSnapshots are a phone's and a tablet's 概览 while the VPN has yet to be
// allowed (specs/permission-on-use/refs, 11 to 14, 20 and 24).
var vpnSnapshots = []snapshot{
	{name: "vpn-first", page: env.Overview, prep: vpnAt(perm.NotAsked, false)},
	{name: "vpn-waiting", page: env.Overview, prep: vpnAt(perm.NotAsked, true)},
	{name: "vpn-refused", page: env.Overview, prep: vpnAt(perm.Denied, false)},
	{name: "vpn-managed", page: env.Overview, prep: vpnAt(perm.Restricted, false)},
	{name: "vpn-guide-first", page: env.Overview, prep: vpnGuide(perm.NotAsked, false)},
	{name: "vpn-guide-waiting", page: env.Overview, prep: vpnGuide(perm.NotAsked, true)},
	{name: "vpn-guide-refused", page: env.Overview, prep: vpnGuide(perm.Denied, false)},
}

func vpnAt(st perm.State, waiting bool) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, _ *ui.Tester) {
		if err := api.StopCore(); err != nil {
			t.Fatal(err)
		}
		api.SetPermission(perm.VPN, st, false)
		system := envtest.PermsOver(api)
		system.SetWaiting(perm.VPN, waiting)
		s.env.API = system
	}
}

func vpnGuide(st perm.State, waiting bool) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		snapGuide(1)(t, api, s, tt)
		vpnAt(st, waiting)(t, api, s, tt)
	}
}
