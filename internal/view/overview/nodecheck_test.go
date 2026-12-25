package overview

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// nodeAPI is the first import with a node whose latency the test sets; a
// latency test gives it result.
type nodeAPI struct {
	*firstImport
	node   string
	delay  int
	result int
	tested []string
	groups []string
}

func (a *nodeAPI) Proxies() model.ProxySnapshot {
	px := a.firstImport.Proxies()
	if n, ok := px.Proxies[a.node]; ok {
		n.Delay = a.delay
		px.Proxies[a.node] = n
	}
	return px
}

func (a *nodeAPI) TestProxyDelay(name string) error {
	a.tested = append(a.tested, name)
	a.delay = a.result
	return nil
}

func (a *nodeAPI) TestGroupDelay(group string) error {
	a.groups = append(a.groups, group)
	return nil
}

func newNodeAPI(t *testing.T, result int) *nodeAPI {
	t.Helper()
	a := &nodeAPI{firstImport: newFirstImport(), result: result}
	a.node, _ = mainNode(a.firstImport.Proxies())
	if a.node == "" {
		t.Fatal("no node in use")
	}
	return a
}

// TestGuideNodeDown: once connected, the guide tests the node in use, once,
// and says when it does not answer; choosing another tests the group.
func TestGuideNodeDown(t *testing.T) {
	for name, form := range guideForms {
		api := newNodeAPI(t, -1)
		_, _, r, tt := firstRunPage(api, form)
		if err := api.SetSystemProxy(false); err != nil {
			t.Fatal(err)
		}
		tt.SetClipboard("https://example.com/sub")
		tap(t, tt, "从剪贴板导入")
		if form == env.FormDesktop {
			if len(api.tested) != 0 {
				t.Errorf("tested %q before anything goes through it", api.tested)
			}
			a, _ := tt.AccessByRole(ui.RoleButton, "打开系统代理")
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			tt.Frame()
		}
		tt.Frame()
		tt.Frame()
		if !tt.HasText("已连接，但节点没有响应") || !slices.Equal(api.tested, []string{api.node}) {
			t.Fatalf("%s: tested %q: %q", name, api.tested, tt.Texts())
		}
		tap(t, tt, "下一步")
		if !tt.HasText("当前节点没有响应，请换一个") {
			t.Errorf("%s: the last step does not say so: %q", name, tt.Texts())
		}
		a, _ := tt.AccessByRole(ui.RoleButton, "选择节点")
		tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
		main := api.Proxies().MainGroup
		if !slices.Equal(api.groups, []string{main}) || !slices.Equal(r.nav, []string{"proxies:" + main}) {
			t.Errorf("%s: tested groups %q, went to %q", name, api.groups, r.nav)
		}
	}
}

// TestCardNodeDown: the connection card says that the node does not answer,
// until a test gets an answer. No node is asked while traffic goes direct.
func TestCardNodeDown(t *testing.T) {
	api := newNodeAPI(t, -1)
	if _, err := api.Fake.ImportSubscriptionURL("https://example.com/sub", "", "", false, true); err != nil {
		t.Fatal(err)
	}
	if err := api.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := api.SetSystemProxy(true); err != nil {
		t.Fatal(err)
	}
	p, _, _, tt := firstRunPage(api, env.FormDesktop)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("已连接，但节点没有响应") || len(api.tested) != 1 {
		t.Fatalf("tested %q: %q", api.tested, tt.Texts())
	}
	api.result = 80
	tap(t, tt, "重新测试")
	if !tt.HasText("已连接") || tt.HasText("重新测试") || len(api.tested) != 2 {
		t.Errorf("after an answer, tested %q: %q", api.tested, tt.Texts())
	}
	st := api.Status()
	st.Mode, api.delay = model.ModeDirect, 0
	if h := p.checkNode(st); h != nodeUnknown || len(api.tested) != 2 {
		t.Errorf("direct: %v, tested %q", h, api.tested)
	}
}
