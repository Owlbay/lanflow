package overview

import (
	"errors"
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
