package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// lockAll has the links, a node of the current group and one of its own, the
// authentication and an aggregate subscription unreadable for reason, with
// three old backups.
func lockAll(t *testing.T, api *fake.Fake, reason string) (nodes []model.UnreadableItem) {
	t.Helper()
	for _, name := range []string{"东京 03", "办公室"} {
		n, err := api.SaveManualNode(model.ManualNode{Name: name, Type: model.ProxyTypeSS, Server: "203.0.113.7", Port: 8388, Cipher: "aes-128-gcm", Password: "p"})
		if err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, model.UnreadableItem{ID: n.ID, Name: name})
	}
	spec := profile.DefaultAggregateSpec()
	spec.Sources = []model.AggregateSource{{Kind: model.AggSourceLinks, Links: "- {name: 我的节点, type: ss, server: 1.2.3.4, port: 8388, cipher: aes-128-gcm, password: p}"}}
	agg, err := api.SaveAggregate(model.Subscription{Name: "自己的"}, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	if reason == model.UnreadableWaiting {
		api.SetPermission(perm.Keychain, perm.NotAsked, false) // as at the start
	}
	api.SetUnreadable(model.Unreadable{Reason: reason, Auth: true, Nodes: nodes,
		Links:      []model.UnreadableItem{{ID: "s1", Name: "我的机场"}, {ID: "s2", Name: "备用机场"}},
		Aggregates: []model.UnreadableItem{{ID: agg.ID, Name: agg.Name}},
		Passwords:  []string{model.UnreadableFeedback, model.UnreadableTailscale, model.UnreadableWebDAV}}, 3)
	return nodes
}

// unencrypted has what was entered again in the clear, for old backups that only
// the lost key opens.
func unencrypted(api *fake.Fake) { api.SetUnreadable(model.Unreadable{Backups: 3}, 3) }

func locked(reason string, then ...string) func(*testing.T, *fake.Fake, *Shell, *ui.Tester) {
	return func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		lockAll(t, api, reason)
		tt.Frame()
		for _, label := range then {
			settleToast(tt)
			click(t, tt, i18n.T(label))
			tt.Frame()
		}
	}
}

// keySnapshots are of what cannot be read, on every form.
var keySnapshots = []snapshot{
	{name: "key-waiting", page: env.Subs, prep: locked(model.UnreadableWaiting)},
	{name: "key-refused", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		lockAll(t, api, model.UnreadableWaiting)
		api.SetPermission(perm.Keychain, perm.Denied, true)
		tt.Frame()
	}},
	{name: "key-missing", page: env.Subs, prep: locked(model.UnreadableMissing)},
	{name: "key-unencrypted", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		unencrypted(api)
		tt.Frame()
	}},
	{name: "key-unencrypted-empty", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		unencrypted(api)
		api.ClearSubscriptions()
		tt.Frame()
	}},
	{name: "key-permission-waiting", page: env.Settings, arg: "permissions", prep: locked(model.UnreadableWaiting)},
	{name: "dialog-key-list", page: env.Subs, prep: locked(model.UnreadableDamaged, "重新填写…")},
	{name: "dialog-key-new", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		api.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 3)
		sub := api.Subscriptions()[0]
		sub.URL = "https://sub.example.com/again"
		s.env.WithKey(env.KeyWork{Do: func() error { return api.EditSubscription(sub) }})
		waitText(t, tt, i18n.T("新建加密密钥？"))
	}},
	{name: "key-nodes-waiting", page: env.Proxies, prep: locked(model.UnreadableWaiting)},
	{name: "key-nodes-missing", page: env.Proxies, prep: locked(model.UnreadableMissing)},
	{name: "key-nodes-list", page: env.Proxies, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		lockAll(t, api, model.UnreadableMissing)
		clickSegment("列表")(t, api, s, tt)
	}},
	{name: "key-nodes-stopped", page: env.Proxies, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		lockAll(t, api, model.UnreadableMissing)
		stopCore(t, api, s, tt)
	}},
	{name: "key-auth-waiting", page: env.Settings, arg: "advanced", prep: locked(model.UnreadableWaiting)},
	{name: "key-auth-missing", page: env.Settings, arg: "advanced", prep: locked(model.UnreadableMissing)},
	{name: "key-lan-missing", page: env.Settings, arg: "proxy", prep: func(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
		s := api.Settings()
		s.AllowLAN = true
		if err := api.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		lockAll(t, api, model.UnreadableMissing)
		tt.Frame()
	}},
}
