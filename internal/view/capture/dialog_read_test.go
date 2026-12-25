package capture

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// late reads a record when the test says so.
type late struct {
	*fake.Fake
	read chan struct{}
}

func (l late) CaptureFlow(id int64) (model.CaptureFlowDetail, error) {
	<-l.read
	return l.Fake.CaptureFlow(id)
}

// The address takes the focus once the record is loaded, but not from a user
// who has moved it, and not on a phone, where the keyboard would come up.
// Until then Enter opens no menu.
func TestReplayFocus(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
		for _, moved := range []bool{false, true} {
			api := late{fake.NewInstant(), make(chan struct{})}
			arg := ""
			e, _ := testEnv(api.Fake, &arg)
			e.API = api
			e.Phone = form == env.FormPhone
			p := New(e)
			w, h := 1300, 900
			if e.Phone {
				w, h = 390, 640
			}
			tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) { p.replayModal(c) }), w, h)
			p.openReplay(3, false)
			tt.Frame()
			rest(tt)
			tt.Key(0, ui.KeyEnter)
			rest(tt)
			if tt.ChooseMenuItem("复制为 cURL") == nil {
				t.Fatalf("form %v: Enter opened the menu while loading", form)
			}
			if moved {
				tt.Key(0, ui.KeyTab)
				rest(tt)
			}
			api.read <- struct{}{}
			waitFor(t, tt, func() bool { p.rp.mu.Lock(); defer p.rp.mu.Unlock(); return !p.rp.loading })
			rest(tt)
			focused := func() bool {
				a, ok := tt.AccessByRole(ui.RoleTextField, "网址")
				return ok && a.Focused
			}
			if want := !moved && !e.Phone; focused() != want {
				t.Errorf("form %v, moved %v: the address has the focus: %v", form, moved, focused())
			}
			// Once: the focus stays where it is taken next.
			if focused() {
				tt.Key(0, ui.KeyTab)
				rest(tt)
				if focused() {
					t.Errorf("form %v: the address took the focus back", form)
				}
			}
		}
	}
}

// A screen reader is told the status of an answer once; an error is already
// an alert.
func TestReplaySaid(t *testing.T) {
	api := slow{fake.NewInstant(), make(chan error, 1)}
	arg := ""
	e, _ := testEnv(api.Fake, &arg)
	e.API = api
	p := New(e)
	tt := newTester(p.replayModal, 1300, 900)
	openEditor(t, api, p, tt)
	tt.Announcements()
	tap(t, tt, ui.RoleButton, "发送")
	api.answer <- nil
	waitFor(t, tt, func() bool { return tt.HasText("200 OK") })
	rest(tt)
	if said := tt.Announcements(); !slices.Equal(said, []string{"200 OK"}) {
		t.Errorf("said %q", said)
	}
	p.rp.big = true
	rest(tt)
	p.rp.open = false
	rest(tt)
	p.rp.open = true // as it was left
	rest(tt)
	if said := tt.Announcements(); len(said) != 0 {
		t.Errorf("said again: %q", said)
	}
	tap(t, tt, ui.RoleButton, "发送")
	api.answer <- errors.New("连不上服务器")
	waitFor(t, tt, func() bool { return tt.HasText("连不上服务器") })
	rest(tt)
	if said := tt.Announcements(); slices.Contains(said, "200 OK") {
		t.Errorf("after a failure: %q", said)
	}
}

// refused is a server that cannot be reached: an answer that says why.
type refused struct{ *fake.Fake }

func (refused) ReplayRequest(model.ReplayRequest) (model.ReplayResult, error) {
	return model.ReplayResult{Error: "connection refused"}, nil
}

func TestReplayRefusedSaid(t *testing.T) {
	api := refused{fake.NewInstant()}
	arg := ""
	e, _ := testEnv(api.Fake, &arg)
	e.API = api
	p := New(e)
	tt := newTester(p.replayModal, 1300, 900)
	openEditor(t, api, p, tt)
	tt.Announcements()
	tap(t, tt, ui.RoleButton, "发送")
	waitFor(t, tt, func() bool { p.rp.mu.Lock(); defer p.rp.mu.Unlock(); return p.rp.res != nil })
	rest(tt)
	if _, ok := tt.AccessByRole(ui.RoleAlert, "请求失败（0 ms）：connection refused"); !ok {
		t.Errorf("no alert: %q", tt.Texts())
	}
	if said := tt.Announcements(); slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, "0") }) {
		t.Errorf("a status of none is said: %q", said)
	}
}
