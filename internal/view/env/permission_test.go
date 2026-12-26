package env_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// permWindow is a window over api, whose confirmations wait in asked.
type permWindow struct {
	*env.Env
	api           *envtest.Perms
	asked         []string // title | body | button, of each
	agree         func()   // presses the button of the last
	turnDown      func()   // closes it
	toasts        []string
	front, danger bool
}

func newPermWindow() *permWindow {
	w := &permWindow{api: envtest.NewPerms(), front: true}
	w.Env = &env.Env{API: w.api, Kit: env.Basic(), Mac: true, InFront: func() bool { return w.front },
		Toast: func(msg string, _ bool) { w.toasts = append(w.toasts, msg) },
		Run: func(job func() error, _ string) {
			if err := job(); err != nil {
				w.toasts = append(w.toasts, err.Error())
			}
		},
		Confirm: func(title, body, ok string, danger bool, onOK func()) {
			w.asked, w.agree, w.danger = append(w.asked, title+" | "+body+" | "+ok), onOK, danger
		}}
	up := map[string]bool{} // as the shell has them (askReq)
	w.ConfirmOnce = func(key, title, body, ok string, onOK func()) {
		if up[key] {
			return
		}
		up[key] = true
		w.Confirm(title, body, ok, false, func() { delete(up, key); onOK() })
		w.turnDown = func() { delete(up, key) }
	}
	return w
}

// click is a feature that needs id: it returns how often its work began, and
// what it was told.
type click struct {
	env.PermissionWork
	ran, busy int
	told      []error
}

func (w *permWindow) click(name string, id app.Permission) *click {
	k := &click{}
	k.PermissionWork = env.PermissionWork{Name: name, Do: func() error {
		k.ran++
		for _, st := range w.api.Permissions() {
			if st.ID == id && !st.State.Given() {
				return &app.AuthError{Permission: id, State: st.State}
			}
		}
		return nil
	}, Done: func(err error) { k.told = append(k.told, err) },
		Busy: func(on bool) {
			if on {
				k.busy++
			} else {
				k.busy--
			}
		}}
	return k
}

func wantCalls(t *testing.T, w *permWindow, when string, want ...string) {
	t.Helper()
	if got := w.api.Calls(); !slices.Equal(got, want) {
		t.Errorf("%s: asked the service for %q, want %q", when, got, want)
	}
}

// A click whose permission the system prompts for by itself gets the prompt at
// once, and is done after the answer.
func TestWithPermissionPrompts(t *testing.T) {
	w := newPermWindow()
	w.api.SetPermission(perm.VPN, perm.NotAsked, false)
	k := w.click("connect", perm.VPN)
	w.WithPermission(k.PermissionWork)
	wantCalls(t, w, "a click", "request vpn")
	if k.ran != 2 || len(k.told) != 1 || k.told[0] != nil || k.busy != 0 || len(w.asked) > 0 {
		t.Errorf("ran %d times, told %v, busy %d, confirmations %q", k.ran, k.told, k.busy, w.asked)
	}
}

// inSteps has the jobs of w, and what follows them, run one by one, as step is
// called, where they would at once; all runs them till none is left.
func inSteps(w *permWindow) (step, all func()) {
	var q []func()
	w.RunThen = func(job func() error, done func(error)) {
		q = append(q, func() {
			var err error
			if job != nil {
				err = job()
			}
			if done != nil {
				q = append(q, func() { done(err) })
			}
		})
	}
	step = func() {
		if len(q) > 0 {
			fn := q[0]
			q = q[1:]
			fn()
		}
	}
	return step, func() {
		for len(q) > 0 {
			step()
		}
	}
}

// Of one name one is under way at a time, however often it is clicked and
// whatever it is at: there is one question, one prompt and one outcome.
func TestWithPermissionOnce(t *testing.T) {
	type window struct {
		*permWindow
		step, all     func()
		first, second *click
	}
	setup := func(id app.Permission) *window {
		w := &window{permWindow: newPermWindow()}
		w.step, w.all = inSteps(w.permWindow)
		w.api.SetPermission(id, perm.NotAsked, false)
		w.first, w.second = w.click("x", id), w.click("x", id)
		w.WithPermission(w.first.PermissionWork)
		return w
	}
	// check is for once all is over: only one of the clicks came to something.
	check := func(when string, w *window, asked, ran int, of *click, calls ...string) {
		t.Helper()
		other := w.first
		if of == w.first {
			other = w.second
		}
		if len(w.asked) != asked || w.first.ran+w.second.ran != ran || w.first.busy != 0 || w.second.busy != 0 {
			t.Errorf("%s: asked %q, ran %d and %d times, busy %d and %d", when, w.asked, w.first.ran, w.second.ran, w.first.busy, w.second.busy)
		}
		if len(of.told) != 1 || of.told[0] != nil || len(other.told) > 0 {
			t.Errorf("%s: told %v, and the other click %v", when, of.told, other.told)
		}
		wantCalls(t, w.permWindow, when, calls...)
	}
	for _, id := range []app.Permission{perm.VPN, perm.Helper} {
		questions, call := 0, "request "+string(id)
		if id == perm.Helper {
			questions = 1
		}
		yes := func(w *window) {
			if questions > 0 {
				w.agree()
			}
			w.all()
		}

		w := setup(id)
		w.WithPermission(w.second.PermissionWork) // at once
		if w.second.busy != 0 {
			t.Errorf("%s: a click for nothing is busy", id)
		}
		w.all()
		yes(w)
		check(string(id)+" twice at once", w, questions, 2, w.first, call)

		w = setup(id)
		w.step() // it has run, and nobody knows yet
		w.WithPermission(w.second.PermissionWork)
		w.all()
		yes(w)
		check(string(id)+" again while it runs", w, questions, 2, w.first, call)

		w = setup(id)
		w.step()
		w.step() // what it lacks is known
		if questions > 0 {
			w.agree()
		}
		if w.first.busy != 1 {
			t.Fatalf("%s: busy %d as the system prompts", id, w.first.busy)
		}
		w.WithPermission(w.second.PermissionWork)
		if w.first.busy != 0 || w.second.busy != 1 {
			t.Errorf("%s: busy %d and %d after another click", id, w.first.busy, w.second.busy)
		}
		w.all()
		check(string(id)+" again while the system prompts", w, questions, 2, w.second, call)
	}

	// Our question is up: it is one, for the later click.
	w := setup(perm.Helper)
	w.all()
	w.WithPermission(w.second.PermissionWork)
	w.all()
	w.agree()
	w.all()
	check("again while our question is up", w, 1, 3, w.second, "request helper")

	// The yes comes while the later click finds out what it lacks.
	w = setup(perm.Helper)
	w.all()
	w.WithPermission(w.second.PermissionWork)
	w.agree()
	w.all()
	check("a yes for the later click", w, 1, 3, w.second, "request helper")

	// Turned down, the question comes anew, and only its own yes counts.
	w = setup(perm.Helper)
	w.all()
	w.turnDown()
	w.WithPermission(w.second.PermissionWork)
	w.all()
	w.agree()
	w.all()
	check("again after a no", w, 2, 3, w.second, "request helper")

	// It goes on after the system settings, and is clicked meanwhile.
	for steps := range 5 {
		w := setup(perm.Location)
		w.api.SetPermission(perm.Location, perm.Blocked, false)
		w.all()
		w.api.SetPermission(perm.Location, perm.Allowed, false)
		w.first.ran, w.first.told = 0, nil
		w.api.Calls()
		w.ResumePermitted()
		for range steps {
			w.step()
		}
		w.WithPermission(w.second.PermissionWork)
		w.all()
		if ran, told := w.first.ran+w.second.ran, append(w.first.told, w.second.told...); steps < 4 && (ran != 1 || len(told) != 1 || told[0] != nil) {
			t.Errorf("clicked %d steps into going on: ran %d times, told %v", steps, ran, told)
		} else if steps == 4 && ran != 2 { // it was over
			t.Errorf("clicked after it: ran %d times", ran)
		}
		if w.first.busy != 0 || w.second.busy != 0 {
			t.Errorf("clicked %d steps into going on: busy %d and %d", steps, w.first.busy, w.second.busy)
		}
	}

	// A refusal is told to the later click, and it is the one that waits.
	w = setup(perm.VPN)
	w.api.Answer = func(app.Permission, app.PermissionOp) error {
		return &app.AuthError{Permission: perm.VPN, State: perm.Denied}
	}
	w.step()
	w.step()
	w.WithPermission(w.second.PermissionWork)
	w.all()
	if len(w.first.told) > 0 || len(w.second.told) != 1 || !errors.Is(w.second.told[0], app.ErrAuthNeeded) {
		t.Errorf("refused: told %v and %v", w.first.told, w.second.told)
	}
	w.api.Answer = nil
	w.api.SetPermission(perm.VPN, perm.Allowed, false)
	w.ResumePermitted()
	w.all()
	if w.first.ran != 1 || w.second.ran != 1 || w.second.told[1] != nil {
		t.Errorf("given after all: ran %d and %d times, told %v", w.first.ran, w.second.ran, w.second.told)
	}

	// Another name is another thing.
	w = setup(perm.VPN)
	w.second.Name = "y"
	w.WithPermission(w.second.PermissionWork)
	w.all()
	if len(w.first.told) != 1 || len(w.second.told) != 1 {
		t.Errorf("two features: told %v and %v", w.first.told, w.second.told)
	}
}

// What is installed, or takes a password, is said first; without a yes nothing
// happens.
func TestWithPermissionConfirms(t *testing.T) {
	w := newPermWindow()
	w.api.SetPermission(perm.Helper, perm.NotAsked, false)
	k := w.click("tun", perm.Helper)
	k.Action = "安装并开启"
	w.WithPermission(k.PermissionWork)
	want := "安装权限组件 | 它随系统运行，为 TUN 模式创建虚拟网卡。需要管理员密码，Lanflow 更新后可能要再输一次。 | 安装并开启"
	if len(w.asked) != 1 || w.asked[0] != want {
		t.Fatalf("asked %q, want %q", w.asked, want)
	}
	wantCalls(t, w, "before the yes")
	if len(k.told) > 0 || k.busy != 0 {
		t.Errorf("before the yes: told %v, busy %d", k.told, k.busy)
	}
	w.agree()
	wantCalls(t, w, "after the yes", "request helper")
	if len(k.told) != 1 || k.told[0] != nil {
		t.Errorf("after the yes: told %v", k.told)
	}
}

// A prompt that is closed is no failure: nobody is told, and nothing is done
// later either.
func TestWithPermissionCanceled(t *testing.T) {
	w := newPermWindow()
	w.api.SetPermission(perm.VPN, perm.NotAsked, false)
	w.api.Answer = func(app.Permission, app.PermissionOp) error { return app.ErrAuthCanceled }
	k := w.click("connect", perm.VPN)
	w.WithPermission(k.PermissionWork)
	w.api.SetPermission(perm.VPN, perm.Allowed, false)
	w.ResumePermitted()
	if k.ran != 1 || len(k.told) > 0 || k.busy != 0 || len(w.toasts) > 0 {
		t.Errorf("ran %d times, told %v, busy %d, toasts %q", k.ran, k.told, k.busy, w.toasts)
	}
}

// Refused, the work waits for the user to come back from the system settings,
// and only while the window is in front.
func TestWithPermissionResumes(t *testing.T) {
	refused := &app.AuthError{Permission: perm.Notifications, State: perm.Blocked}
	setup := func() (*permWindow, *click) {
		w := newPermWindow()
		w.api.SetPermission(perm.Notifications, perm.NotAsked, false)
		w.api.Answer = func(app.Permission, app.PermissionOp) error { return refused }
		k := w.click("alerts", perm.Notifications)
		return w, k
	}
	given := func(w *permWindow) {
		w.api.Answer = nil
		w.api.SetPermission(perm.Notifications, perm.Allowed, false)
		w.api.Calls()
	}

	w, k := setup()
	w.WithPermission(k.PermissionWork)
	if len(k.told) != 1 || !errors.Is(k.told[0], app.ErrAuthNeeded) {
		t.Fatalf("a refusal told %v", k.told)
	}
	w.ResumePermitted()
	if k.ran != 1 {
		t.Error("the work ran without the permission")
	}
	given(w)
	w.front = false
	w.ResumePermitted()
	if k.ran != 1 {
		t.Error("the work ran behind the user's back")
	}
	w.front = true
	w.ResumePermitted()
	if k.ran != 2 || len(k.told) != 2 || k.told[1] != nil {
		t.Errorf("back in front: ran %d times, told %v", k.ran, k.told)
	}
	// What the service does upon the permission comes first.
	wantCalls(t, w, "back in front", "request notifications")
	w.ResumePermitted()
	if k.ran != 2 {
		t.Error("the work ran twice")
	}

	w, k = setup()
	open := true
	k.PageOpen = func() bool { return open }
	w.WithPermission(k.PermissionWork)
	open = false
	given(w)
	w.ResumePermitted()
	if k.ran != 1 {
		t.Error("the work ran after its page was gone")
	}
	wantCalls(t, w, "its page gone")

	w, k = setup()
	w.WithPermission(k.PermissionWork)
	given(w)
	w.WithPermission(k.PermissionWork) // clicked again meanwhile
	w.ResumePermitted()
	if k.ran != 2 {
		t.Errorf("clicked twice, it ran %d times", k.ran)
	}
}

// Without a prompt of the system, the question leads to its settings, and the
// work goes on from there.
func TestWithPermissionLeaves(t *testing.T) {
	w := newPermWindow()
	w.Mac, w.Mobile = false, true
	w.api.SetPermission(perm.InstallApps, perm.Blocked, false)
	k := w.click("update", perm.InstallApps)
	w.WithPermission(k.PermissionWork)
	want := "允许安装应用 | Android 要你先允许 Lanflow 安装应用。打开后返回这里，会继续安装。 | 打开系统设置"
	if len(w.asked) != 1 || w.asked[0] != want {
		t.Fatalf("asked %q, want %q", w.asked, want)
	}
	wantCalls(t, w, "before the yes")
	w.agree()
	wantCalls(t, w, "after the yes", "settings install-apps")
	w.api.SetPermission(perm.InstallApps, perm.Allowed, false)
	w.ResumePermitted()
	if k.ran != 2 || len(k.told) != 1 || k.told[0] != nil {
		t.Errorf("back: ran %d times, told %v", k.ran, k.told)
	}
}

// A permission that is given and lacks all the same does not prompt for ever.
func TestWithPermissionEnds(t *testing.T) {
	w := newPermWindow()
	lacks := &app.AuthError{Permission: perm.VPN, State: perm.NotAsked}
	ran, told := 0, []error{}
	w.WithPermission(env.PermissionWork{Name: "connect", Do: func() error { ran++; return lacks }, Done: func(err error) { told = append(told, err) }})
	wantCalls(t, w, "a click", "request vpn")
	if ran != 2 || len(told) != 1 || told[0] != error(lacks) {
		t.Errorf("ran %d times, told %v", ran, told)
	}
}

// How each state is said, and what its button does (§1.3).
func TestPermissionNote(t *testing.T) {
	for _, tc := range []struct {
		name          string
		id            app.Permission
		state         perm.State
		pending, wait bool
		problem       string
		mobile        bool
		text, button  string
		tone          env.PermissionTone
		tap           string
	}{
		{name: "never asked", id: perm.VPN, state: perm.NotAsked, text: "用途"},
		{name: "allowed", id: perm.VPN, state: perm.Allowed, text: "用途"},
		{name: "left out", id: perm.Notifications, state: perm.NotAsked, pending: true, text: "断线和更新失败只在应用内显示", button: "继续", tone: env.PermissionWarn, tap: "request notifications"},
		{name: "refused", id: perm.VPN, state: perm.Denied, text: "无法连接", button: "重试", tone: env.PermissionWarn, tap: "request vpn"},
		{name: "refused for good", id: perm.Notifications, state: perm.Blocked, text: "断线和更新失败只在应用内显示", button: "打开系统设置", tone: env.PermissionWarn, tap: "settings notifications"},
		{name: "the keychain asks no more", id: perm.Keychain, state: perm.Blocked, text: "macOS 暂时不再询问。请注销这台 Mac 再登录，然后重试。", button: "重试", tone: env.PermissionWarn, tap: "recheck"},
		{name: "a shortcut left out", id: perm.Shortcuts, state: perm.NotAsked, pending: true, text: "桌面会让你确认这个快捷键", button: "继续", tone: env.PermissionWarn, tap: "request shortcuts"},
		{name: "a shortcut refused", id: perm.Shortcuts, state: perm.Denied, text: "没有启用", button: "重试", tone: env.PermissionWarn, tap: "request shortcuts"},
		{name: "a shortcut refused for good", id: perm.Shortcuts, state: perm.Blocked, text: "没有启用", button: "打开系统设置", tone: env.PermissionWarn, tap: "settings shortcuts"},
		{name: "waiting", id: perm.Notifications, state: perm.NotAsked, wait: true, text: "等待系统授权…", button: "继续", tap: "cancel notifications"},
		{name: "waiting for the VPN", id: perm.VPN, state: perm.Denied, wait: true, text: "等待你允许 VPN", button: "重试", tap: "cancel vpn"},
		{name: "waiting to be removed", id: perm.Helper, state: perm.Allowed, wait: true, text: "等待系统授权…", button: "取消", tap: "cancel helper"},
		{name: "a computer's administrator", id: perm.Helper, state: perm.Restricted, text: "此电脑的管理员不允许"},
		{name: "a phone's administrator", id: perm.VPN, state: perm.Restricted, mobile: true, text: "此设备的管理员不允许"},
		{name: "failed afterwards", id: perm.Keychain, state: perm.Allowed, problem: "解锁失败", text: "解锁失败", tone: env.PermissionBad},
		{name: "failed to install", id: perm.VPN, state: perm.Denied, problem: "安装没有完成", text: "安装没有完成", button: "重试", tone: env.PermissionBad, tap: "request vpn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newPermWindow()
			w.Mac, w.Mobile = !tc.mobile, tc.mobile
			w.api.SetPermission(tc.id, tc.state, tc.pending)
			if tc.problem != "" {
				w.api.SetPermissionProblem(tc.id, tc.problem)
			}
			w.api.SetWaiting(tc.id, tc.wait)
			n := w.PermissionNote(env.PermissionUse{ID: tc.id, Purpose: "用途"})
			if n.Text != tc.text || n.Button != tc.button || n.Tone != tc.tone || n.Waiting != tc.wait || n.Restricted != (tc.state == perm.Restricted) {
				t.Errorf("%+v", n)
			}
			if n.Button == "" {
				return
			}
			n.OnTap()
			wantCalls(t, w, "a tap", tc.tap)
			if len(w.asked) > 0 {
				t.Errorf("a tap asked %q", w.asked)
			}
		})
	}

	w := newPermWindow()
	w.api.SetPermission(perm.Location, perm.Denied, false)
	again := 0
	n := w.PermissionNote(env.PermissionUse{ID: perm.Location, Impact: "读不到 Wi-Fi 名称。规则可以保存，但不会生效。", Ask: func() { again++ }})
	if n.OnTap(); n.Text != "读不到 Wi-Fi 名称。规则可以保存，但不会生效。" || again != 1 {
		t.Errorf("a feature's own words are %q, its click ran %d times", n.Text, again)
	}
}

// What is left to be done and prompts each time asks first, one at a time.
func TestPermissionOps(t *testing.T) {
	for op, want := range map[app.PermissionOp][3]string{
		perm.RemoveHelper:      {"卸载…", "卸载权限组件 | TUN 模式将关闭，下次开启时要重新安装。 | 卸载", "danger"},
		perm.RegisterCore:      {"切换…", "切换内核？ | 切换需要管理员密码。 | 切换", ""},
		perm.RemoveCertificate: {"移除…", "移除抓包根证书 | 从系统信任中移除这张根证书。系统会要求确认。 | 移除", "danger"},
		perm.MergeKeychain:     {"继续", "合并已保存的密码 | 把已保存的密码合并到一处，macOS 可能连续询问几次。 | 继续", ""},
	} {
		w := newPermWindow()
		w.api.SetPermission(op.Permission(), perm.Allowed, false, op)
		n := w.PermissionOpNote(op)
		if n.Button != want[0] || !n.Missing {
			t.Errorf("%s: %+v", op, n)
		}
		n.OnTap()
		if len(w.asked) != 1 || w.asked[0] != want[1] || w.danger != (want[2] != "") {
			t.Fatalf("%s: asked %q (danger %v), want %q", op, w.asked, w.danger, want[1])
		}
		wantCalls(t, w, "before the yes")
		w.agree()
		wantCalls(t, w, "after the yes", "op "+string(op))
	}
}

// A click that needs a password of an earlier version asks about the key, says
// then that the passwords are merged, and goes on.
func TestKeyThenMerge(t *testing.T) {
	w := newPermWindow()
	w.api.SetPermission(perm.Keychain, perm.NotAsked, false, perm.MergeKeychain)
	needs := []error{
		&app.AuthError{Permission: perm.Keychain, State: perm.NotAsked},
		&app.AuthError{Permission: perm.Keychain, State: perm.Allowed, Op: perm.MergeKeychain},
		nil,
	}
	n, done := 0, 0
	w.WithKey(env.KeyWork{Name: "test-webdav", Do: func() error { n++; return needs[n-1] }, Done: func(err error) {
		if err != nil {
			t.Error(err)
		}
		done++
	}})
	for i, want := range []string{"需要访问钥匙串", "把已保存的密码合并到一处，macOS 可能连续询问几次。"} {
		if len(w.asked) != i+1 || !strings.Contains(w.asked[i], want) {
			t.Fatalf("asked %q, want %q", w.asked, want)
		}
		w.agree()
	}
	if n != 3 || done != 1 {
		t.Errorf("done %d times, told %d times", n, done)
	}
}

// It is macOS that asks on a Mac alone.
func TestWhoAsksToMerge(t *testing.T) {
	for mac, who := range map[bool]string{true: "macOS 可能连续询问几次。", false: "系统可能连续询问几次。"} {
		w := newPermWindow()
		w.Mac = mac
		w.api.SetPermission(perm.Keychain, perm.Allowed, false, perm.MergeKeychain)
		w.PermissionOpNote(perm.MergeKeychain).OnTap()
		if len(w.asked) != 1 || !strings.Contains(w.asked[0], who) {
			t.Errorf("mac %v: %q, want %q", mac, w.asked, who)
		}
	}
}

// The switch to another core says that TUN runs only when it does, in the
// question and in the line alike.
func TestCoreQuestionWithTUN(t *testing.T) {
	for stopped, want := range map[bool]string{false: "TUN 正在运行，切换需要管理员密码", true: "切换需要管理员密码"} {
		w := newPermWindow()
		if err := w.api.InstallTUNHelper(); err != nil {
			t.Fatal(err)
		}
		if err := w.api.SetTUN(true); err != nil {
			t.Fatal(err)
		}
		if stopped {
			if err := w.api.StopCore(); err != nil {
				t.Fatal(err)
			}
		}
		w.api.SetPermission(perm.Helper, perm.Allowed, false, perm.RegisterCore)
		n := w.PermissionOpNote(perm.RegisterCore)
		if n.OnTap(); n.Text != want || !slices.Equal(w.asked, []string{"切换内核？ | " + want + "。 | 切换"}) {
			t.Errorf("stopped %v: line %q, asked %q, want %q", stopped, n.Text, w.asked, want)
		}
	}
}

// What went wrong is told, unless what it was asked from says so itself, or the
// user called it off. A permission that has a Problem is no reason: a banner
// shows none.
func TestAskPermissionToldOnce(t *testing.T) {
	for _, tc := range []struct {
		err     error
		problem string
		shows   bool
		told    bool
	}{
		{err: errors.New("exit status 1"), told: true},
		{err: errors.New("exit status 1"), shows: true, told: true},
		{err: errors.New("exit status 1"), problem: "exit status 1", told: true},
		{err: errors.New("exit status 1"), problem: "exit status 1", shows: true},
		{err: errors.New("exit status 1"), problem: "上次的问题", shows: true, told: true},
		{err: app.ErrAuthCanceled},
		{err: &app.AuthError{Permission: perm.VPN, State: perm.Denied}},
	} {
		for _, op := range []app.PermissionOp{"", perm.RegisterCore} {
			w := newPermWindow()
			id := app.Permission(perm.VPN)
			if op != "" {
				id = op.Permission()
			}
			w.api.SetPermission(id, perm.Denied, false)
			if tc.problem != "" {
				w.api.SetPermissionProblem(id, tc.problem)
			}
			w.api.Answer = func(app.Permission, app.PermissionOp) error { return tc.err }
			var from []env.PermissionAsker
			if tc.shows {
				from = []env.PermissionAsker{{ShowsProblem: func() bool { return true }}}
			}
			if op == "" {
				w.AskPermission(id, from...)
			} else {
				w.RunPermissionOp(op, from...)
				w.agree()
			}
			var want []string
			switch {
			case !tc.told:
			case op == "":
				want = []string{"「VPN」授权没有完成"}
			default:
				want = []string{"「切换内核」没有完成"}
			}
			if !slices.Equal(w.toasts, want) {
				t.Errorf("%s%s: %v, on the line %q (%v): toasts %q, want %q", id, op, tc.err, tc.problem, tc.shows, w.toasts, want)
			}
		}
	}
}

// A row, a switch and a banner over the same note, in the three layouts: the
// button is at the row's end, or below it on a phone; a prompt that is up
// turns and is called off with another click, and a refusal is read out.
func TestPermissionParts(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		w := newPermWindow()
		w.SetForm(form)
		w.api.SetPermission(perm.VPN, perm.NotAsked, true)
		tt := frame(form, false, ui.Preferences{}, func(c *ui.Context) {
			n := w.PermissionNote(env.PermissionUse{ID: perm.VPN})
			ui.Column(c).Padding(16).Gap(12).Children(func() {
				env.Card(c).Children(func() { w.PermissionRow(c, "VPN", n, nil) })
				env.PermissionSwitch(c.Key("switch"), env.SwitchRow, false, "连接", n, func() { w.AskPermission(perm.VPN) })
				env.BannerSlot(c.Key("banner"), n.Missing, env.BannerPlace{}, "warn", "横幅", func() {
					env.PermissionButton(c, n)
				})
			})
		})
		buttons := func() (all []ui.AccessInfo) {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == "继续" {
					all = append(all, a)
				}
			}
			return all
		}
		row := buttons()
		if len(row) != 2 || row[0].Description != "无法连接" || row[0].Busy {
			t.Fatalf("form %d: the buttons are %+v", form, row)
		}
		name, _ := tt.Find("VPN")
		if below := row[0].Bounds.Y >= name.Y+name.H; below != (form == env.FormPhone) {
			t.Errorf("form %d: the button is below its row: %v", form, below)
		}

		w.api.SetWaiting(perm.VPN, true)
		tt.Frame()
		tt.Frame()
		row = buttons()
		sw, _ := tt.AccessByRole(ui.RoleSwitch, "连接")
		if line, ok := tt.AccessByRole(ui.RoleStatus, "等待你允许 VPN"); !ok || len(row) != 2 || !row[0].Busy || !sw.Busy || !sw.Mixed || sw.Value != "等待你允许 VPN" {
			t.Fatalf("form %d, waiting: the line %+v, buttons %+v, switch %+v", form, line, row, sw)
		}
		w.api.Calls()
		for _, b := range []ui.Rect{row[0].Bounds, sw.Bounds, row[1].Bounds} {
			tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			wantCalls(t, w, "a click while it waits", "cancel vpn")
		}

		w.api.SetWaiting(perm.VPN, false)
		w.api.SetPermission(perm.VPN, perm.Denied, false)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleAlert, "无法连接"); !ok {
			t.Errorf("form %d: the refusal is not read out", form)
		}

		w.api.SetPermission(perm.VPN, perm.Restricted, false)
		tt.Frame()
		want := "此设备的管理员不允许"
		if form == env.FormDesktop {
			want = "此电脑的管理员不允许"
		}
		if sw, _ := tt.AccessByRole(ui.RoleSwitch, "连接"); !sw.Disabled || sw.Description != want {
			t.Errorf("form %d: not allowed by the administrator, the switch is %+v", form, sw)
		}
	}
}

// The longest names and lines fit a narrow phone and a computer's row, in
// every language and with large text.
func TestPermissionRowsFit(t *testing.T) {
	lang := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(lang) })
	for _, l := range i18n.Languages {
		i18n.SetLang(l)
		for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
			for _, scale := range []float32{1, 2} {
				for _, id := range perm.All {
					w := newPermWindow()
					w.SetForm(form)
					w.api.SetPermission(id, perm.Blocked, false)
					var note env.PermissionNote
					tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
						name, _ := env.PermissionName(id)
						note = w.PermissionNote(env.PermissionUse{ID: id})
						env.Card(c).FillWidth().Children(func() { w.PermissionRow(c, name, note, nil) })
					}), 328, 700, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
					for _, a := range tt.AccessAll() {
						if a.Name != "" && (a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > 328) {
							t.Errorf("%s, form %d, ×%g, %s: %q is at %+v", l, form, scale, id, a.Name, a.Bounds)
						}
					}
					if text := strings.Join(tt.Texts(), " "); !strings.Contains(text, note.Text) || !strings.Contains(text, note.Button) {
						t.Errorf("%s, form %d, ×%g, %s: %q", l, form, scale, id, text)
					}
				}
			}
		}
	}
}

// Once the user is known to have agreed there is nothing to call off: the line
// says that it is being done, and neither its button nor the switch does
// anything.
func TestPermissionAgreed(t *testing.T) {
	for state, button := range map[perm.State]string{perm.NotAsked: "安装…", perm.Allowed: ""} {
		w := newPermWindow()
		w.api.SetPermission(perm.Helper, state, false)
		w.api.SetAgreed(true)
		w.api.SetWaiting(perm.Helper, true)
		for name, n := range map[string]env.PermissionNote{
			"permission": w.PermissionNote(env.PermissionUse{ID: perm.Helper, Purpose: "用途"}),
			"TUN":        w.TUNNote("idle", nil),
		} {
			if n.Text != "正在处理" || !n.Waiting || !n.Busy || n.OnTap != nil || n.Button != button || n.Tone != env.PermissionMuted {
				t.Errorf("%s, %s: %+v", state, name, n)
			}
		}
		if !env.HelperAsked(w.api) {
			t.Errorf("%s: TUN could be switched meanwhile", state)
		}
		tt := frame(env.FormDesktop, false, ui.Preferences{}, func(c *ui.Context) {
			n := w.PermissionNote(env.PermissionUse{ID: perm.Helper})
			ui.Column(c).Padding(16).Gap(12).Children(func() {
				env.Card(c).Children(func() { w.PermissionRow(c, "权限组件", n, nil) })
				env.PermissionSwitch(c.Key("switch"), env.SwitchRow, false, "TUN", n, func() { t.Error("switched") })
			})
		})
		tt.Frame()
		w.api.Calls()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton || a.Role == ui.RoleSwitch {
				tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			}
		}
		wantCalls(t, w, "clicks while it is done")
	}
}

// The card of a prompt, or of what follows it, says which: of a permission that
// was given, that it was.
func TestAskPermissionTitles(t *testing.T) {
	for _, x := range []struct {
		op    app.PermissionOp
		given bool
		want  string
	}{
		{want: "「通知」授权没有完成"},
		{given: true, want: "「通知」已授权，但没有完全生效"},
		{op: perm.RemoveHelper, want: "「卸载权限组件」没有完成"},
		{op: perm.RegisterCore, want: "「切换内核」没有完成"},
		{op: perm.RemoveCertificate, want: "「移除抓包根证书」没有完成"},
		{op: perm.MergeKeychain, want: "「合并已保存的密码」没有完成"},
	} {
		w := newPermWindow()
		var said []env.Note
		w.Notify = func(n env.Note) { said = append(said, n) }
		id := app.Permission(perm.Notifications)
		if x.op != "" {
			id = x.op.Permission()
		}
		w.api.SetPermission(id, perm.NotAsked, false)
		w.api.Answer = func(app.Permission, app.PermissionOp) error {
			if x.given {
				w.api.SetPermission(id, perm.Allowed, false)
			}
			return errors.New("exit status 1")
		}
		if x.op == "" {
			w.AskPermission(id)
		} else {
			w.RunPermissionOp(x.op)
			if w.agree != nil {
				w.agree()
			}
		}
		if len(said) != 1 || said[0].Title != x.want || said[0].Detail != "" || said[0].Raw != "exit status 1" {
			t.Errorf("%s%s: %+v, want %s", id, x.op, said, x.want)
		}
	}
}
