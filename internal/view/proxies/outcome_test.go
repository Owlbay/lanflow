package proxies

import (
	"errors"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 全部更新 of the providers is told of while their card is folded: only open it
// says when each was updated.
func TestProvidersUpdatedTold(t *testing.T) {
	for _, open_ := range []bool{false, true} {
		f := fake.NewInstant()
		e, toasts := testEnv(f)
		e.Shows = func(p env.Page) bool { return p == env.Proxies }
		p := New(e)
		tt := open(p, 1000, 900)
		p.provOpen = open_
		tt.Frame()
		*toasts = nil
		if err := tt.Click("全部更新"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if told := len(*toasts) == 1; told == open_ {
			t.Errorf("open %v: %q", open_, *toasts)
		}
	}
}

// nothingWorks fails whatever the page asks of the core.
type nothingWorks struct{ *fake.Fake }

var errNothing = errors.New("exit status 1")

func (nothingWorks) SetMode(model.Mode) error         { return errNothing }
func (nothingWorks) StartCore() error                 { return errNothing }
func (nothingWorks) SelectProxy(string, string) error { return errNothing }
func (nothingWorks) UnfixProxy(string) error          { return errNothing }
func (nothingWorks) TestAllDelays() error             { return errNothing }
func (nothingWorks) TestGroupDelay(string) error      { return errNothing }
func (nothingWorks) TestProxyDelay(string) error      { return errNothing }
func (nothingWorks) CancelDelayTests() error          { return errNothing }
func (nothingWorks) SetProxyChains([]model.ProxyChain) ([]model.ProxyChain, error) {
	return nil, errNothing
}

// A card says what failed, one node or group by name, and has the error's text
// behind 查看详情.
func TestFailureTitles(t *testing.T) {
	for title, do := range map[string]func(p *Page){
		"节点没有切换":        func(p *Page) { p.pick("节点选择", "香港 01") },
		"节点没有固定":        func(p *Page) { p.fix("自动选择", "香港 01") },
		"没能取消固定":        func(p *Page) { p.unfix("自动选择") },
		"测速没有完成":        func(p *Page) { p.test(allGroups, p.e.API.TestAllDelays) },
		"「节点选择」测速没有完成":  func(p *Page) { p.testGroup("节点选择") },
		"「香港 01」测速没有完成": func(p *Page) { p.testNode("香港 01") },
		"「中转」测速没有完成":    func(p *Page) { p.testChain("中转") },
		"测速没有停止":        (*Page).cancelTests,
		"链路没有保存": func(p *Page) {
			p.applyChains(func(c []model.ProxyChain) []model.ProxyChain { return c }, false)
		},
	} {
		f := fake.NewInstant()
		e, _ := testEnv(f)
		e.API = nothingWorks{f}
		var said []env.Note
		e.Notify = func(n env.Note) { said = append(said, n) }
		do(New(e))
		if len(said) != 1 || said[0].Title != title || said[0].Detail != "" || said[0].Raw != errNothing.Error() {
			t.Errorf("%s: %+v", title, said)
		}
	}
}
