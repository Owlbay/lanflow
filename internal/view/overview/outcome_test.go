package overview

import (
	"errors"
	"strings"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// proxyLeft stops the core and leaves the system proxy behind, with the
// service's own words.
type proxyLeft struct{ *fake.Fake }

func (s proxyLeft) StopCore() error {
	_ = s.Fake.StopCore()
	return errors.New("内核已停止，但关闭系统代理失败：exit status 4。请在系统设置中手动关闭代理。")
}

func (s proxyLeft) Status() model.Status {
	st := s.Fake.Status()
	st.SystemProxy = true
	return st
}

// Where only the system proxy was left behind, the card does not say that the
// connection was not ended: it was.
func TestProxyLeftBehind(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = proxyLeft{f}
	var said []env.Note
	e.Notify = func(n env.Note) { said = append(said, n) }
	New(e).tapConnect()
	if len(said) != 1 || said[0].Title != "系统代理没有关闭" || said[0].Detail != "内核已停止，但关闭系统代理失败：exit status 4。请在系统设置中手动关闭代理。" {
		t.Errorf("%+v, status %+v", said, f.Status().Core)
	}
}

// nothingWorks fails whatever this page's buttons do.
type nothingWorks struct{ *fake.Fake }

var errNothing = errors.New("exit status 1")

func (nothingWorks) TestAllDelays() error                     { return errNothing }
func (nothingWorks) CancelDelayTests() error                  { return errNothing }
func (nothingWorks) RestartCore() error                       { return errNothing }
func (nothingWorks) SetMode(model.Mode) error                 { return errNothing }
func (nothingWorks) UpdateSettings(_, _ model.Settings) error { return errNothing }
func (nothingWorks) UpdateSubscription(string) error          { return errNothing }
func (nothingWorks) UpdateAllSubscriptions() error            { return errNothing }

// A card says which of them failed; the error's text is behind 查看详情.
func TestFailureTitles(t *testing.T) {
	for title, do := range map[string]func(p *Page){
		"测速没有完成":     (*Page).testAllDelays,
		"测速没有停止":     (*Page).cancelTests,
		"内核没有重启":     (*Page).restartCore,
		"模式切换没有完成":   func(p *Page) { p.setMode(model.ModeGlobal) },
		"内核文件没有启用":   func(p *Page) { p.useCoreFile("/tmp/mihomo") },
		"「我的机场」没有更新": func(p *Page) { p.updateSub(p.e.API.Subscriptions()[0]) },
		"有订阅没有更新":    (*Page).updateAllSubs,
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

// allUpdated updates every subscription, unlike the fake.
type allUpdated struct{ *fake.Fake }

func (allUpdated) UpdateAllSubscriptions() error { return nil }

// What was done is said where it does not show: the delays on 代理 only, the
// updates on 订阅, the core's file on this page.
func TestDoneSaidWhereItDoesNotShow(t *testing.T) {
	for _, x := range []struct {
		do    func(p *Page)
		says  string
		shows env.Page
	}{
		{(*Page).testAllDelays, " 个超时", env.Proxies},
		{func(p *Page) { p.updateSub(p.e.API.Subscriptions()[0]) }, "已更新「我的机场」", env.Subs},
		{(*Page).updateAllSubs, "订阅已更新", env.Subs},
		{func(p *Page) { p.useCoreFile("/tmp/mihomo") }, "已选择内核文件", env.Overview},
	} {
		for _, on := range []env.Page{env.Overview, env.Proxies, env.Subs, env.Logs} {
			f := fake.NewInstant()
			e, r := testEnv(f)
			e.API = allUpdated{f}
			e.Shows = func(p env.Page) bool { return p == on }
			x.do(New(e))
			if told := len(r.toasts) == 1 && strings.HasSuffix(r.toasts[0], x.says); told != (on != x.shows) || !told && len(r.toasts) != 0 {
				t.Errorf("%s on %s: %q", x.says, on, r.toasts)
			}
		}
	}
}
