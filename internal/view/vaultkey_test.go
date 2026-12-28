package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// saysPart reports whether a text in the window has part.
func saysPart(tt *ui.Tester, part string) bool {
	return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, part) })
}

// TestLockedNodeMarkedEverywhere: a manual node whose password cannot be read
// says so on every form, as a card, in the list and with the core stopped. The
// button beside it opens the keychain, or once the key is lost the node; the
// mark goes with either.
func TestLockedNodeMarkedEverywhere(t *testing.T) {
	forms := []struct {
		name string
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", newSketch},
		{"tablet", func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 744, 1133) }},
		{"phone", func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) {
			api, s, tt := newPhoneSketch(t)
			tt.SetSize(360, 780)
			return api, s, tt
		}},
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for _, form := range forms {
		for _, how := range []string{"网格", "列表", "stopped"} {
			for _, reason := range []string{model.UnreadableWaiting, model.UnreadableMissing} {
				t.Run(form.name+"/"+how+"/"+reason, func(t *testing.T) {
					api, s, tt := form.open(t)
					n, err := api.SaveManualNode(model.ManualNode{Name: "东京 03", Type: model.ProxyTypeSS, Server: "203.0.113.7", Port: 8388, Cipher: "aes-128-gcm", Password: "p"})
					if err != nil {
						t.Fatal(err)
					}
					if reason == model.UnreadableWaiting {
						api.SetPermission(perm.Keychain, perm.NotAsked, false) // as at the start
					}
					if how == "stopped" {
						stopCore(t, api, s, tt)
					}
					s.navigate(env.Proxies, "")
					settleToast(tt)
					if how != "stopped" {
						clickSegment(how)(t, api, s, tt)
					}
					if tt.HasText("密码读不到") {
						t.Fatal("it can be read")
					}
					api.SetUnreadable(model.Unreadable{Reason: reason, Nodes: []model.UnreadableItem{{ID: n.ID, Name: n.Name}}}, 0)
					settleToast(tt)
					if !tt.HasText("密码读不到") {
						t.Fatalf("not said: %q", tt.Texts())
					}
					if reason == model.UnreadableWaiting {
						click(t, tt, "继续")
						waitText(t, tt, keychainQuestion)
						questionYes(t, tt)
					} else {
						click(t, tt, "重新填写")
						waitText(t, tt, "编辑节点")
						n.Password = "again"
						if _, err := api.SaveManualNode(n); err != nil {
							t.Fatal(err)
						}
					}
					waitUntil(t, func() bool { tt.Frame(); return !tt.HasText("密码读不到") })
				})
			}
		}
	}
}

// lockedLink has the link of 我的机场 wait for a keychain that is shut.
func lockedLink(t *testing.T, st perm.State) (*fake.Fake, *bool, *Shell, *ui.Tester) {
	t.Helper()
	f, shut := fake.NewInstant(), true
	f.SetPermission(perm.Keychain, st, st != perm.NotAsked) // which is how it stands at the start
	f.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 0)
	s := New(shutKeychain{tunNeedsKeychain{f}, &shut}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Subs, "")
	settleToast(tt)
	return f, &shut, s, tt
}

// TestUpdateAsksForKeychain: 全部更新 asks about the keychain. A no is said in
// the banner, not as a failure, and its button updates.
func TestUpdateAsksForKeychain(t *testing.T) {
	f, shut, s, tt := lockedLink(t, perm.NotAsked)
	if !tt.HasText("Lanflow 更新后要重新授权钥匙串。订阅暂停更新，代理照常运行。") || !tt.HasText("链接暂时读不到") || !tt.HasText("继续") || tt.HasText("重试") {
		t.Fatalf("not said: %q", tt.Texts())
	}
	was := f.Subscriptions()[0].UpdatedAt
	click(t, tt, "全部更新")
	waitText(t, tt, keychainQuestion)
	f.SetPermission(perm.Keychain, perm.Denied, true)
	questionYes(t, tt)
	waitText(t, tt, "钥匙串没有授权，订阅暂停更新。")
	settleToast(tt)
	if len(popped(s)) != 0 || !f.Subscriptions()[0].UpdatedAt.Equal(was) {
		t.Fatalf("told %q, updated %v", popped(s), f.Subscriptions()[0].UpdatedAt)
	}
	*shut = false
	click(t, tt, "重试")
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return !f.Subscriptions()[0].UpdatedAt.Equal(was) })
	settleToast(tt)
	if saysPart(tt, "订阅暂停更新") || tt.HasText("链接暂时读不到") {
		t.Errorf("still said: %q", tt.Texts())
	}
}

// TestRefillListScrolls: a list longer than the window stays in it, and its last
// row can be got to.
func TestRefillListScrolls(t *testing.T) {
	for name, sketch := range map[string]func(*testing.T) (*fake.Fake, *Shell, *ui.Tester){"desktop": newSketch, "phone": newPhoneSketch} {
		t.Run(name, func(t *testing.T) {
			api, s, tt := sketch(t)
			nodes := make([]model.UnreadableItem, 60)
			for i := range nodes {
				nodes[i] = model.UnreadableItem{ID: fmt.Sprint("n", i), Name: fmt.Sprint("node ", i)}
			}
			api.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Nodes: nodes}, 0)
			s.navigate(env.Subs, "")
			settleToast(tt)
			click(t, tt, "重新填写…")
			settleToast(tt)
			list, ok := tt.AccessByRole(ui.RoleDialog, "重新填写")
			if !ok {
				t.Fatalf("no list: %q", tt.Texts())
			}
			at := list.Bounds
			tt.Scroll(at.X+at.W/2, at.Y+at.H/2, 0, 1e5)
			settleToast(tt)
			last, ok := tt.AccessByRole(ui.RoleButton, "node 59")
			if !ok || at.Y < 0 || at.Y+at.H > 844 || last.Bounds.Y < at.Y || last.Bounds.Y+last.Bounds.H > at.Y+at.H {
				t.Errorf("the list %+v, its last row %+v (%v)", at, last.Bounds, ok)
			}
		})
	}
}

// TestRefillList: the banner of a lost key says what is to be entered again, its
// list leads there, and what was entered is off both.
func TestRefillList(t *testing.T) {
	api, s, tt := newSketch(t)
	nodes := lockAll(t, api, model.UnreadableMissing)
	s.navigate(env.Subs, "")
	settleToast(tt)
	open := func(row string) {
		t.Helper()
		s.navigate(env.Subs, "")
		settleToast(tt)
		click(t, tt, "重新填写…")
		settleToast(tt)
		var at ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == row {
				at = a.Bounds // the dialog's is over the page's
			}
		}
		tt.ClickAt(at.X+at.W/2, at.Y+at.H/2)
		settleToast(tt)
	}
	if !tt.HasText("本机的加密密钥不见了。") || !tt.HasText("代理认证、2 个订阅链接、2 个节点密码和 3 个其他密码要重新填写。\n1 个聚合订阅要重新创建。") {
		t.Fatalf("banner: %q", tt.Texts())
	}
	open("备用机场")
	if !tt.HasText("编辑订阅") {
		t.Errorf("a link: on %s, %q", s.Page(), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settleToast(tt)
	open("办公室")
	if s.Page() != env.Proxies || !tt.HasText("编辑节点") {
		t.Errorf("a node: on %s, %q", s.Page(), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settleToast(tt)
	open("代理认证")
	if s.Page() != env.Settings || !saysPart(tt, "请重新填写代理认证") {
		t.Errorf("the authentication: on %s, %q", s.Page(), tt.Texts())
	}
	for row, there := range map[string]string{"WebDAV 密码": "WebDAV 网盘", "Tailscale Auth key": "内置 Tailscale", "反馈上报的访问令牌": "反馈上报"} {
		open(row)
		if s.Page() != env.Settings || !tt.HasText(there) {
			t.Errorf("%s: on %s, %q", row, s.Page(), tt.Texts())
		}
	}
	for _, store := range []error{api.SetWebDAVPassword("again"), api.SetTailscaleAuthKey("tskey-again"), api.SetFeedbackToken("again")} {
		if store != nil {
			t.Fatal(store)
		}
	}
	n := model.ManualNode{ID: nodes[1].ID, Name: nodes[1].Name, Type: model.ProxyTypeSS, Server: "203.0.113.7", Port: 8388, Cipher: "aes-128-gcm", Password: "again"}
	if _, err := api.SaveManualNode(n); err != nil {
		t.Fatal(err)
	}
	s.navigate(env.Subs, "")
	settleToast(tt)
	if !saysPart(tt, "2 个订阅链接和 1 个节点密码") {
		t.Errorf("after one was entered: %q", tt.Texts())
	}
}

// TestRefillPasswords: passwords that are all there is to enter are named.
func TestRefillPasswords(t *testing.T) {
	api, s, tt := newSketch(t)
	api.SetUnreadable(model.Unreadable{Reason: model.UnreadableChanged, Passwords: []string{model.UnreadableFeedback, model.UnreadableTailscale, model.UnreadableWebDAV}}, 0)
	s.navigate(env.Subs, "")
	settleToast(tt)
	if !tt.HasText("反馈上报的访问令牌、Tailscale Auth key、WebDAV 密码要重新填写。") {
		t.Fatalf("banner: %q", tt.Texts())
	}
	if err := api.SetTailscaleAuthKey("tskey-again"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetFeedbackToken("again"); err != nil {
		t.Fatal(err)
	}
	settleToast(tt)
	if !tt.HasText("WebDAV 密码要重新填写。") {
		t.Errorf("one left: %q", tt.Texts())
	}
}

// TestNewKeyAsked: with old backups that only the lost key opens, storing the
// last value asks for a new key first. A no stores nothing and loses nothing.
func TestNewKeyAsked(t *testing.T) {
	api, s, tt := newSketch(t)
	api.SetUnreadable(model.Unreadable{Reason: model.UnreadableDamaged, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 3)
	sub := api.Subscriptions()[0]
	sub.URL = "https://sub.example.com/again"
	var done []error
	busy := false
	work := env.KeyWork{Do: func() error { return api.EditSubscription(sub) }, Busy: func(on bool) { busy = on }, Done: func(err error) { done = append(done, err) }}
	const question = "新建加密密钥？"
	s.env.WithKey(work)
	waitText(t, tt, question)
	if !saysPart(tt, "3 份旧备份") {
		t.Errorf("%q", tt.Texts())
	}
	answer(t, tt, "取消")
	settleToast(tt)
	if api.Unreadable().Count() != 1 || len(done) != 0 || busy || tt.HasText(question) {
		t.Fatalf("after a no: %+v, done %v, busy %v", api.Unreadable(), done, busy)
	}
	s.env.WithKey(work)
	waitText(t, tt, question)
	answer(t, tt, "新建")
	waitUntil(t, func() bool { tt.Frame(); return len(done) > 0 })
	if done[0] != nil || api.Unreadable().Count() != 0 || api.Subscriptions()[0].URL != sub.URL || busy {
		t.Errorf("after a yes: %v, %+v", done, api.Unreadable())
	}
}

// TestRunAsksForNewKey: also what goes through Env.Run asks, and is done after.
func TestRunAsksForNewKey(t *testing.T) {
	api, s, tt := newSketch(t)
	toFront(s, tt, true)
	api.SetUnreadable(model.Unreadable{Reason: model.UnreadableDamaged, Links: []model.UnreadableItem{{ID: "s1", Name: "我的机场"}}}, 1)
	sub := api.Subscriptions()[0]
	sub.URL = "https://sub.example.com/again"
	s.env.Run(func() error { return api.EditSubscription(sub) }, "")
	waitText(t, tt, "新建加密密钥？")
	answer(t, tt, "新建")
	waitUntil(t, func() bool { tt.Frame(); return api.Unreadable().Count() == 0 })
}

// TestCalledOffStartLeavesTheRest: the user who calls off the start that waited
// for the keychain has not called off an update that waited too.
func TestCalledOffStartLeavesTheRest(t *testing.T) {
	f := fake.NewInstant()
	f.NeedKeychain(app.PermissionStatus{State: perm.Denied})
	s := New(calledOff{tunNeedsKeychain{f}, make(chan bool, 9)}, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.Open(OpenConnect)
	waitText(t, tt, keychainQuestion)
	done, given := false, func() bool {
		return slices.ContainsFunc(f.Permissions(), func(p app.PermissionStatus) bool { return p.ID == perm.Keychain && p.State.Given() })
	}
	s.env.WithKey(env.KeyWork{Do: func() error {
		if !given() {
			return &app.AuthError{Permission: perm.Keychain, State: perm.Denied}
		}
		return nil
	}, Done: func(err error) { done = err == nil }})
	tt.Frame()
	tt.Frame()
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return done })
}

// TestWithKeyLeavesOthers: only the keychain is asked about; another permission
// that is missing is an error as any.
func TestWithKeyLeavesOthers(t *testing.T) {
	_, s, tt := newSketch(t)
	var got error
	s.env.WithKey(env.KeyWork{Do: func() error { return &app.AuthError{Permission: perm.Helper, State: perm.NotAsked} }, Done: func(err error) { got = err }})
	waitUntil(t, func() bool { tt.Frame(); return got != nil })
	if !errors.Is(got, app.ErrAuthNeeded) || len(s.confirms) != 0 {
		t.Errorf("%v, %d questions", got, len(s.confirms))
	}
}

// TestCopyLockedLink: 复制链接 asks first, and copies the link then.
func TestCopyLockedLink(t *testing.T) {
	f, shut, s, tt := lockedLink(t, perm.Denied)
	*shut = false
	copied := ""
	s.getPage(env.Subs).(interface{ SetCopy(func(string)) }).SetCopy(func(s string) { copied = s })
	click(t, tt, "更多 我的机场")
	settleToast(tt)
	click(t, tt, "复制链接")
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return copied != "" })
	if copied != f.Subscriptions()[0].URL {
		t.Errorf("copied %q", copied)
	}
	pass(tt, time.Second)
}

// newLocked is 订阅 of a service that was started with u unreadable.
func newLocked(t *testing.T, u model.Unreadable) (*envtest.Locked, *Shell, *ui.Tester) {
	t.Helper()
	a := envtest.NewLocked()
	u.Reason = model.UnreadableWaiting
	a.SetUnreadable(u, 0)
	s := New(a, Options{Mac: true, Sync: true})
	t.Cleanup(s.Close)
	tt := newSketchTester(t, s.View, DefaultWidth, DefaultHeight)
	s.navigate(env.Subs, "")
	settleToast(tt)
	return a, s, tt
}

// ofMenu clicks item in the menu of the subscription sub, and the yes of our
// question.
func ofMenu(t *testing.T, tt *ui.Tester, sub, item string) {
	t.Helper()
	click(t, tt, "更多 "+sub)
	settleToast(tt)
	click(t, tt, item)
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	settleToast(tt)
	settleToast(tt)
}

var links = []model.UnreadableItem{{ID: "s1", Name: "我的机场"}, {ID: "s2", Name: "备用机场"}}

// TestCopyStillLocked: a link that cannot be read after the question either is
// not copied, and the clipboard is left alone; why is said. One that can be
// read is copied, whatever else went wrong.
func TestCopyStillLocked(t *testing.T) {
	const wrong = "OSStatus -25291"
	for name, x := range map[string]struct {
		ask  func(a *envtest.Locked) error
		told string // "" for the link being copied, or that it could not be read
	}{
		"error": {func(*envtest.Locked) error { return errors.New(wrong) }, "没能读取钥匙串"},
		"lost": {func(a *envtest.Locked) error {
			a.SetPermission(perm.Keychain, perm.NotNeeded, false)
			a.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Links: links[:1]}, 0)
			return nil
		}, "本机的加密密钥不见了。"},
		"opened, with an error": {func(a *envtest.Locked) error {
			return errors.Join(a.Fake.RequestPermissions([]app.Permission{perm.Keychain}), errors.New(wrong))
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			a, s, tt := newLocked(t, model.Unreadable{Links: links[:1]})
			a.Ask = func() error { return x.ask(a) }
			copied := []string{}
			s.getPage(env.Subs).(interface{ SetCopy(func(string)) }).SetCopy(func(s string) { copied = append(copied, s) })
			ofMenu(t, tt, "我的机场", "复制链接")
			if x.told == "" {
				if !slices.Equal(copied, []string{a.Subscriptions()[0].URL}) || copied[0] == "" {
					t.Errorf("copied %q, told %q", copied, popped(s))
				}
				return
			}
			if len(copied) != 0 || !slices.Equal(popped(s), []string{x.told}) {
				t.Errorf("copied %q, told %q", copied, popped(s))
			}
			if name == "lost" {
				s.navigate(env.Overview, "")
				settleToast(tt)
				click(t, tt, "重新填写…")
				settleToast(tt)
				if s.Page() != env.Subs || !tt.HasText("订阅链接") {
					t.Errorf("leads to %s: %q", s.Page(), tt.Texts())
				}
			}
		})
	}
}

// TestBannerRetriesOnce: the banner does the refused click again, but not for
// ever: with the subscription it was for gone, the next click asks.
func TestBannerRetriesOnce(t *testing.T) {
	a, s, tt := newLocked(t, model.Unreadable{Links: links})
	a.Ask = a.Refuse
	ofMenu(t, tt, "备用机场", "更新")
	if len(popped(s)) != 0 || !tt.HasText("钥匙串没有授权，订阅暂停更新。") {
		t.Fatalf("a no: told %q, %q", popped(s), tt.Texts())
	}
	if err := a.Fake.DeleteSubscription("s2"); err != nil {
		t.Fatal(err)
	}
	a.Held, a.Ask = false, nil
	settleToast(tt)
	click(t, tt, "重试")
	settleToast(tt)
	click(t, tt, "重试")
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return a.Unreadable().Count() == 0 })
}

// TestRefusedOutOfSight: a refusal that no banner says is notified, with a button
// that does the same again: while only a node waits, and from another page.
func TestRefusedOutOfSight(t *testing.T) {
	for name, u := range map[string]model.Unreadable{"no banner": {Auth: true}, "another page": {Links: links[:1]}} {
		t.Run(name, func(t *testing.T) {
			a, s, tt := newLocked(t, u)
			a.Ask = func() error {
				if name == "another page" {
					s.navigate(env.Overview, "")
					tt.Frame()
				}
				return a.Refuse()
			}
			was := a.Subscriptions()[2].UpdatedAt
			ofMenu(t, tt, "本地测试", "更新")
			if !slices.Equal(popped(s), []string{"钥匙串没有授权"}) {
				t.Fatalf("told %q: %q", popped(s), tt.Texts())
			}
			a.Ask = nil
			click(t, tt, "重试")
			waitText(t, tt, keychainQuestion)
			questionYes(t, tt)
			waitUntil(t, func() bool { tt.Frame(); return !a.Subscriptions()[2].UpdatedAt.Equal(was) })
		})
	}
}

// TestReloadsAsk: what reloads the core asks about the keychain, and is done
// then: using another subscription, and a file dropped on the window. A no is
// not told as a failure.
func TestReloadsAsk(t *testing.T) {
	for name, x := range map[string]struct {
		do   func(t *testing.T, s *Shell, tt *ui.Tester)
		done func(a *envtest.Locked) bool
	}{
		"use": {func(t *testing.T, s *Shell, tt *ui.Tester) {
			click(t, tt, "更多 本地测试")
			settleToast(tt)
			click(t, tt, "使用此订阅")
		}, func(a *envtest.Locked) bool { return a.Status().CurrentSubscription == "s3" }},
		"drop": {func(t *testing.T, s *Shell, tt *ui.Tester) { s.importFiles([]string{"/x/a.yaml"}) },
			func(a *envtest.Locked) bool { return len(a.Subscriptions()) == 4 }},
	} {
		t.Run(name, func(t *testing.T) {
			a, s, tt := newLocked(t, model.Unreadable{Auth: true})
			a.Ask = a.Refuse
			x.do(t, s, tt)
			waitText(t, tt, keychainQuestion)
			if x.done(a) {
				t.Fatal("done before the answer")
			}
			questionYes(t, tt)
			settleToast(tt)
			settleToast(tt)
			if x.done(a) || !slices.Equal(popped(s), []string{"钥匙串没有授权"}) {
				t.Fatalf("a no: done %v, told %q", x.done(a), popped(s))
			}
			a.Ask = nil
			click(t, tt, "重试")
			waitText(t, tt, keychainQuestion)
			questionYes(t, tt)
			waitUntil(t, func() bool { tt.Frame(); return x.done(a) })
		})
	}
}

// TestDeletionWaitsForKeychain: a deletion the keychain holds back once its 撤销
// is over opens no question by itself; its notification asks and deletes.
func TestDeletionWaitsForKeychain(t *testing.T) {
	a, s, tt := newLocked(t, model.Unreadable{Auth: true})
	s.env.Undoable(env.Undo{Key: "sub:s2", Title: "已删除「备用机场」", Commit: func() error { return a.DeleteSubscription("s2") }})
	s.env.FlushUndo()
	settleToast(tt)
	settleToast(tt)
	if tt.HasText(keychainQuestion) || !slices.Contains(popped(s), "钥匙串没有授权") {
		t.Fatalf("told %q: %q", popped(s), tt.Texts())
	}
	click(t, tt, "重试")
	waitText(t, tt, keychainQuestion)
	questionYes(t, tt)
	waitUntil(t, func() bool { tt.Frame(); return len(a.Subscriptions()) == 2 })
}

// counted has a's system give answer, and counts how often it is asked.
func counted(a *envtest.Locked, answer func() error) *int {
	n := new(int)
	a.Ask = func() error {
		*n++
		if answer != nil {
			return answer()
		}
		a.Held = false
		return a.Fake.RequestPermissions([]app.Permission{perm.Keychain})
	}
	return n
}

// TestRefusedTogether: 重试 of the notification does all that one no kept from
// being done, and asks once.
func TestRefusedTogether(t *testing.T) {
	const refused = "钥匙串没有授权"
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	rules := func(a *envtest.Locked) []string {
		var ids []string
		for _, r := range a.CustomRules() {
			ids = append(ids, r.ID)
		}
		return ids
	}
	aggregates := func(page func(t *testing.T, s *Shell, tt *ui.Tester)) func(t *testing.T, a *envtest.Locked, s *Shell, tt *ui.Tester) func() bool {
		return func(t *testing.T, a *envtest.Locked, s *Shell, tt *ui.Tester) func() bool {
			for _, name := range []string{"甲", "乙", "丙"} {
				if _, err := a.SaveAggregate(model.Subscription{Name: name}, model.AggregateSpec{Sources: []model.AggregateSource{{Kind: model.AggSourceURL, URL: "https://a.example.com/sub"}}}, false); err != nil {
					t.Fatal(err)
				}
			}
			was := time.Now()
			page(t, s, tt)
			return func() bool {
				for _, sub := range a.Subscriptions() {
					if sub.Source == model.SourceAggregate && !sub.UpdatedAt.After(was) {
						return false
					}
				}
				return true
			}
		}
	}
	all := func(t *testing.T, s *Shell, tt *ui.Tester) {
		s.navigate(env.Aggregate, "")
		settleToast(tt)
		clickNamed(t, tt, "全部更新")
	}
	for name, x := range map[string]struct {
		phone  bool
		silent bool // the first no asks nothing: the click is long over
		do     func(t *testing.T, a *envtest.Locked, s *Shell, tt *ui.Tester) (done func() bool)
	}{
		"rules deleted": {silent: true, do: func(t *testing.T, a *envtest.Locked, s *Shell, tt *ui.Tester) func() bool {
			was := rules(a)
			for _, id := range was[:2] {
				s.env.Undoable(env.Undo{Key: "rule:" + id, Title: "已删除", Commit: func() error { return a.DeleteCustomRule(id) }})
			}
			s.env.FlushUndo()
			return func() bool { return slices.Equal(rules(a), was[2:]) }
		}},
		"files dropped": {do: func(t *testing.T, a *envtest.Locked, s *Shell, tt *ui.Tester) func() bool {
			n := len(a.Subscriptions())
			s.importFiles([]string{"/x/a.yaml", "/x/b.yaml"})
			return func() bool { return len(a.Subscriptions()) == n+2 }
		}},
		"aggregates":        {do: aggregates(all)},
		"aggregates, phone": {phone: true, do: aggregates(all)},
	} {
		t.Run(name, func(t *testing.T) {
			a := envtest.NewLocked()
			a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Auth: true}, 0)
			o, w, h := Options{Mac: true, Sync: true}, DefaultWidth, DefaultHeight
			if x.phone {
				o, w, h = Options{Mobile: true, Sync: true}, 390, 844
			}
			s := New(a, o)
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, w, h)
			settleToast(tt)
			asked := counted(a, a.Refuse)
			done := x.do(t, a, s, tt)
			if !x.silent {
				waitText(t, tt, keychainQuestion)
				questionYes(t, tt)
			}
			settleToast(tt)
			settleToast(tt)
			if done() || !slices.Equal(popped(s), []string{refused}) || (*asked == 0) != x.silent || *asked > 1 {
				t.Fatalf("a no: done %v, told %q, asked %d times", done(), popped(s), *asked)
			}
			for _, yes := range []bool{false, true} { // the next no is about all of them, too
				answer := a.Refuse
				if yes {
					answer = nil
				}
				asked = counted(a, answer)
				click(t, tt, "重试")
				waitText(t, tt, keychainQuestion)
				questionYes(t, tt)
				settleToast(tt)
				settleToast(tt)
				if done() != yes || *asked != 1 || tt.HasText(keychainQuestion) || slices.Contains(popped(s), refused) == yes {
					t.Fatalf("again, %v: done %v, asked %d times, told %q", yes, done(), *asked, popped(s))
				}
			}
		})
	}
}

// clickNamed clicks the button that assistive technology knows by name.
func clickNamed(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q: %q", name, tt.Texts())
	}
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
}

// TestClosedRefusalIsOver: what was refused is not done with what is refused after
// its notification was closed, and one that comes again takes its own place.
func TestClosedRefusalIsOver(t *testing.T) {
	a, s, tt := newLocked(t, model.Unreadable{Auth: true})
	did := map[string]int{}
	refuse := func(name string) {
		err := a.Refuse()
		s.env.NoteRefused(name, err, func() { did[name]++ })
		settleToast(tt)
	}
	refuse("a")
	click(t, tt, "关闭")
	settleToast(tt)
	if len(popped(s)) != 0 {
		t.Fatalf("still told %q", popped(s))
	}
	for _, name := range []string{"b", "c"} { // the user has clicked something else since
		refuse(name)
	}
	click(t, tt, "重试")
	settleToast(tt)
	if did["a"] != 0 || did["b"] != 0 || did["c"] != 1 {
		t.Errorf("did %v", did)
	}
	refuse("d")
	click(t, tt, "重试")
	if did["c"] != 1 || did["d"] != 1 {
		t.Errorf("and then %v", did)
	}
}

// syncHeld syncs with a folder, which needs the keychain.
type syncHeld struct {
	*envtest.Locked
	did []string
}

func (a *syncHeld) ConfigSyncStatus() model.ConfigSyncStatus {
	return model.ConfigSyncStatus{Mode: model.SyncFolder, Path: "/x/lanflow.yaml", Dir: "/x", State: model.SyncStateOK}
}

func (a *syncHeld) SyncConfigNow(direction string) (model.ConfigSyncResult, error) {
	if a.Held {
		return model.ConfigSyncResult{}, &app.AuthError{Permission: perm.Keychain, State: perm.NotAsked}
	}
	a.did = append(a.did, direction)
	return model.ConfigSyncResult{}, nil
}

// TestRetryDoesTheLastClick: of an upload that was refused and then a download,
// or of a file dropped twice, 重试 does the last alone: the first would overwrite
// what the second is to fetch, or import the file again.
func TestRetryDoesTheLastClick(t *testing.T) {
	yes := func(t *testing.T, tt *ui.Tester) {
		t.Helper()
		waitText(t, tt, keychainQuestion)
		questionYes(t, tt)
		settleToast(tt)
		settleToast(tt)
	}
	for name, answer := range map[string]perm.State{"refused": perm.Denied, "not asked by the system": perm.Blocked} {
		t.Run(name, func(t *testing.T) {
			no := func(a *envtest.Locked) func() error {
				return func() error {
					a.SetPermission(perm.Keychain, answer, answer == perm.Denied)
					return &app.AuthError{Permission: perm.Keychain, State: answer}
				}
			}
			a := &syncHeld{Locked: envtest.NewLocked()}
			a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Auth: true}, 0)
			s := New(a, Options{Mac: true, Sync: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, DefaultWidth, 1400)
			s.navigate(env.Settings, "sync")
			settleToast(tt)
			settleToast(tt)
			a.Ask = no(a.Locked)
			for _, b := range []string{"立即上传", "立即拉取"} {
				click(t, tt, b)
				yes(t, tt)
			}
			a.Ask = nil
			a.SetPermission(perm.Keychain, perm.NotAsked, false)
			click(t, tt, "重试")
			yes(t, tt)
			if !slices.Equal(a.did, []string{model.SyncDirPull}) {
				t.Errorf("did %v", a.did)
			}

			l, s, tt := newLocked(t, model.Unreadable{Auth: true})
			n := len(l.Subscriptions())
			l.Ask = no(l)
			for range 2 {
				s.importFiles([]string{"/x/a.yaml"})
				yes(t, tt)
			}
			l.Ask = nil
			l.SetPermission(perm.Keychain, perm.NotAsked, false)
			click(t, tt, "重试")
			yes(t, tt)
			if got := len(l.Subscriptions()) - n; got != 1 {
				t.Errorf("%d imported of one file", got)
			}
		})
	}
}

// TestPickedOnTheUIThread: what is picked in a system dialog, which has a
// goroutine of its own, goes on with the UI thread's state (WithKey) there only.
// The race detector sees it otherwise.
func TestPickedOnTheUIThread(t *testing.T) {
	for button, x := range map[string]struct {
		st   model.ConfigSyncStatus
		path string
	}{
		"从同步文件导入…": {model.ConfigSyncStatus{Mode: model.SyncOff}, "/x/lanflow.yaml"},
		"更改…":      {model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/x", Path: "/x/lanflow.yaml"}, "/y"},
	} {
		t.Run(button, func(t *testing.T) {
			a := envtest.NewLocked()
			a.SetUnreadable(model.Unreadable{Reason: model.UnreadableWaiting, Auth: true}, 0)
			a.Sync().Status = &x.st
			s := New(a, Options{Mac: true})
			t.Cleanup(s.Close)
			tt := newSketchTester(t, s.View, DefaultWidth, 1400)
			s.navigate(env.Settings, "sync")
			waitText(t, tt, button)
			shown, pick := make(chan struct{}), make(chan struct{})
			s.env.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) {
				close(shown)
				<-pick
				return []string{x.path}, nil
			}
			click(t, tt, button)
			<-shown
			close(pick) // the UI thread is busy with another as it goes on
			for range 100 {
				s.env.WithKey(env.KeyWork{Name: "other", Do: func() error { return nil }})
				tt.Frame()
				time.Sleep(time.Millisecond)
			}
		})
	}
}

// TestUnencryptedBanner: once the last value that could not be read is deleted,
// what was entered before is in the clear while old backups need the lost key.
// The banner says so, on every form and without a subscription, asks for the
// new key, and stays after a no.
func TestUnencryptedBanner(t *testing.T) {
	const text, question = "本机的链接和密码没有加密。", "新建加密密钥？"
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	for name, open := range map[string]func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester){"desktop": newSketch, "phone": newPhoneSketch} {
		for _, empty := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", empty"}[empty], func(t *testing.T) {
				api, s, tt := open(t)
				api.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Links: links[1:]}, 3)
				s.navigate(env.Subs, "")
				settleToast(tt)
				if tt.HasText(text) {
					t.Fatal("said while there is something to enter")
				}
				if err := api.DeleteSubscription("s2"); err != nil {
					t.Fatal(err)
				}
				if empty {
					api.ClearSubscriptions()
				}
				waitText(t, tt, text)
				for _, ok := range []string{"取消", "新建"} {
					click(t, tt, "加密…")
					waitText(t, tt, question)
					if !saysPart(tt, "3 份旧备份") {
						t.Errorf("%q", tt.Texts())
					}
					answer(t, tt, ok)
					settleToast(tt)
					settleToast(tt)
					if tt.HasText(text) != (ok == "取消") || len(popped(s)) != 0 {
						t.Fatalf("after %s: told %q, %q", ok, popped(s), tt.Texts())
					}
				}
			})
		}
	}
}

// TestAndroidRefillAuth: the authentication that is to be entered again has its
// field on Android too, which otherwise has none.
func TestAndroidRefillAuth(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
	api, s, tt := newPhoneSketch(t)
	mobile.SetLook(mobile.Material)
	field := func() bool { return tt.HasText("每行一个 用户名:密码") }
	s.navigate(env.Settings, "advanced")
	settleToast(tt)
	if field() {
		t.Fatal("there without need")
	}
	api.SetUnreadable(model.Unreadable{Reason: model.UnreadableMissing, Auth: true}, 0)
	s.navigate(env.Subs, "")
	settleToast(tt)
	click(t, tt, "重新填写…")
	settleToast(tt)
	click(t, tt, "代理认证")
	settleToast(tt)
	settleToast(tt)
	if !field() || !saysPart(tt, "请重新填写代理认证") {
		t.Errorf("on %s: %q", s.Page(), tt.Texts())
	}
}
