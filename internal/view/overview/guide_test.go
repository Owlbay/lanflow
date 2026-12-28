package overview

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

var guideForms = map[string]env.Form{"desktop": env.FormDesktop, "tablet": env.FormTablet, "phone": env.FormPhone}

// tap presses the button label and draws what comes of it.
func tap(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
}

// importedPage is the page right after the first import, with nothing on that
// sends traffic to the core on a computer.
func importedPage(t *testing.T, api *firstImport, form env.Form) (*Page, *rec, *ui.Tester) {
	t.Helper()
	if err := api.SetSystemProxy(false); err != nil {
		t.Fatal(err)
	}
	p, _, r, tt := firstRunPage(api, form)
	tt.SetClipboard("https://example.com/sub")
	tap(t, tt, "从剪贴板导入")
	return p, r, tt
}

// TestGuide: the first import leads to the step that connects, which on a
// computer turns the system proxy on, then to the one about the nodes, whose
// button opens 代理. After that the guide does not come by itself again.
func TestGuide(t *testing.T) {
	for name, form := range guideForms {
		t.Run(name, func(t *testing.T) {
			api := newFirstImport()
			_, r, tt := importedPage(t, api, form)
			if form == env.FormDesktop {
				if !tt.HasText("没有应用走代理") || tt.HasText("下一步") {
					t.Fatalf("before the proxy: %q", tt.Texts())
				}
				a, ok := tt.AccessByRole(ui.RoleButton, "打开系统代理")
				if !ok {
					t.Fatalf("no button: %q", tt.Texts())
				}
				tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				tt.Frame()
				if !api.Status().SystemProxy {
					t.Error("the system proxy is off")
				}
			} else {
				if tt.HasText("打开系统代理") || !tt.HasText("未连接") {
					t.Errorf("a system proxy, or connected by itself, on a %s: %q", name, tt.Texts())
				}
				a, ok := tt.AccessByRole(ui.RoleButton, "连接 VPN")
				if !ok {
					t.Fatalf("no button: %q", tt.Texts())
				}
				tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				tt.Frame()
			}
			if !tt.HasText("已连接") {
				t.Fatalf("not connected: %q", tt.Texts())
			}
			tap(t, tt, "下一步")
			a, ok := tt.AccessByRole(ui.RoleButton, "选择节点")
			if !ok || len(r.nav) != 0 {
				t.Fatalf("no step about the nodes: %q, went to %q", tt.Texts(), r.nav)
			}
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			tt.Frame()
			if want := []string{"proxies:" + api.Proxies().MainGroup}; !slices.Equal(r.nav, want) {
				t.Errorf("went to %q, want %q", r.nav, want)
			}
			if tt.HasText("完成") || !tt.HasText("出口") || !api.UIState().GuideDone {
				t.Errorf("after it: %q", tt.Texts())
			}

			api.ClearSubscriptions()
			tt.Frame()
			tap(t, tt, "从剪贴板导入")
			if tt.HasText("跳过") || !tt.HasText("出口") {
				t.Errorf("the guide again: %q", tt.Texts())
			}
		})
	}
}

// TestGuideSkip: 跳过 shows 概览, and another window does not start the guide.
func TestGuideSkip(t *testing.T) {
	api := newFirstImport()
	_, _, tt := importedPage(t, api, env.FormDesktop)
	tap(t, tt, "跳过")
	if tt.HasText("跳过") || !tt.HasText("出口") {
		t.Fatalf("after 跳过: %q", tt.Texts())
	}
	api.ClearSubscriptions()
	if _, _, tt = importedPage(t, api, env.FormDesktop); tt.HasText("跳过") {
		t.Errorf("in another window: %q", tt.Texts())
	}
}

// TestGuideWaitsForErrors: while the connection fails, at once or during the
// guide, 概览 shows, whose card says why. The guide does not come back while the
// core only starts, and goes on once it runs.
func TestGuideWaitsForErrors(t *testing.T) {
	for name, form := range guideForms {
		for _, atOnce := range []bool{true, false} {
			api := newFirstImport()
			api.broken = atOnce
			p, _, tt := importedPage(t, api, form)
			if !atOnce {
				if !tt.HasText("跳过") {
					t.Fatalf("%s: no guide: %q", name, tt.Texts())
				}
				api.broken = true
				tt.Frame()
			}
			if tt.HasText("跳过") || !tt.HasText("permission denied") {
				t.Errorf("%s, at once %v: %q", name, atOnce, tt.Texts())
			}
			st := api.Status()
			st.Core, st.CoreError = model.CoreStarting, ""
			if p.guiding(st) {
				t.Errorf("%s: the guide while the core starts again", name)
			}
			api.broken = false
			if form != env.FormDesktop { // there the import started it
				_ = api.StartCore()
			}
			tt.Frame()
			if !tt.HasText("跳过") || p.guide.step != guideConnect {
				t.Errorf("%s, at once %v: the guide does not go on: %q", name, atOnce, tt.Texts())
			}
		}
	}
}

// TestGuideResumes: a guide left unfinished goes on in the next window, but
// does not start for who has a subscription and never saw it.
func TestGuideResumes(t *testing.T) {
	api := newFirstImport()
	importedPage(t, api, env.FormDesktop)
	_, _, _, tt := firstRunPage(api, env.FormDesktop)
	if tt.Frame(); !tt.HasText("跳过") {
		t.Fatalf("does not go on: %q", tt.Texts())
	}
	tap(t, tt, "跳过")
	_, _, _, tt = firstRunPage(api, env.FormDesktop)
	if tt.Frame(); tt.HasText("跳过") {
		t.Errorf("after 跳过: %q", tt.Texts())
	}
	_, _, _, tt = firstRunPage(fake.NewInstant(), env.FormDesktop)
	if tt.Frame(); tt.HasText("跳过") {
		t.Errorf("for a user from before: %q", tt.Texts())
	}
}

// TestGuideAsked: 设置 opens the guide from its first step, whatever state the
// connection is in; without a subscription that is the first-run screen.
func TestGuideAsked(t *testing.T) {
	for name, form := range guideForms {
		for _, broken := range []bool{false, true} {
			api := newFirstImport()
			_, _, tt := importedPage(t, api, form)
			tap(t, tt, "跳过")
			api.broken = broken
			p, e, _, tt := firstRunPage(api, form)
			tt.Frame()
			if p.guide.step != guideOff {
				t.Fatalf("%s: the guide without being asked for", name)
			}
			arg := env.OpenGuide
			e.Arg = func(env.Page) string {
				a := arg
				arg = ""
				return a
			}
			tt.Frame()
			if !tt.HasText("导入订阅") || tt.HasText("从剪贴板导入") || !p.PhoneUntitled() {
				t.Fatalf("%s: no first step: %q", name, tt.Texts())
			}
			tap(t, tt, "下一步")
			if broken {
				tap(t, tt, "下一步")
				tap(t, tt, "完成")
				if p.PhoneUntitled() {
					t.Errorf("%s: still there: %q", name, tt.Texts())
				}
			}
		}
	}
	api := newFirstImport()
	_, e, _, tt := firstRunPage(api, env.FormDesktop)
	e.Arg = func(env.Page) string { return env.OpenGuide }
	if tt.Frame(); !welcomes(tt) || !tt.HasText("从剪贴板导入") {
		t.Errorf("without a subscription: %q", tt.Texts())
	}
}

// TestGuideSceneRests: a scene plays and then rests on its end, asking for no
// more frames; with less motion it is there at once.
func TestGuideSceneRests(t *testing.T) {
	for name, form := range guideForms {
		for step := guideImport; step <= guideNode; step++ {
			open := func(reduce bool) *ui.Tester {
				e, _ := testEnv(fake.NewInstant())
				e.SetForm(form)
				p := New(e)
				tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { p.guideScene(c, step, sceneW) }), sceneW, sceneH)
				tt.SetPreferences(ui.Preferences{ReduceMotion: reduce, TextScale: 1})
				tt.Frame()
				return tt
			}
			tt, still := open(false), open(true)
			end := bytes.Clone(still.Image().Pix)
			if bytes.Equal(tt.Image().Pix, end) || !tt.FramePending() {
				t.Errorf("%s, step %d: does not play", name, step)
			}
			tt.Advance(sceneRuns*sceneTime + time.Second)
			tt.Frame()
			if !bytes.Equal(tt.Image().Pix, end) || tt.FramePending() {
				t.Errorf("%s, step %d: does not rest on its end", name, step)
			}
			if still.FramePending() {
				t.Errorf("%s, step %d: moves with less motion", name, step)
			}
		}
	}
}
