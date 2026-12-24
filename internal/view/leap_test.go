package view

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// TestLeapShowsTheSame: what a test reads at rest is the same whether what
// moved on the way there was drawn or not (leap), pages, dialogs and
// notifications alike, and in less than half the frames.
func TestLeapShowsTheSame(t *testing.T) {
	type shown struct {
		step string
		all  []ui.AccessInfo
	}
	// walk tells what shows after each step, and how often the view was built.
	walk := func(t *testing.T, phone, leaps bool) (out []shown, built int) {
		s := New(fake.NewInstant(), Options{Mac: !phone, Mobile: phone, Sync: true})
		t.Cleanup(s.Close)
		w, h := DefaultWidth, DefaultHeight
		if phone {
			w, h = 390, 844
		}
		tt := ui.NewTester(func(c *ui.Context) {
			built++
			s.View(c)
		}, w, h)
		tt.SetScale(sketchScale)
		if leaps {
			leap(t, tt)
		}
		look := func(step string) { out = append(out, shown{step, tt.AccessAll()}) }
		at := func(step string) {
			tt.Frame() // what moves starts
			settlePhone(tt)
			look(step)
		}
		s.navigate(env.Settings, "proxy")
		at("settings")
		if phone {
			phoneClick(t, tt, i18n.T("测速超时"))
			at("a setting's editor")
			click(t, tt, i18n.T("返回"))
			at("back")
			tt.Scroll(195, 400, 0, 300)
			at("scrolled")
		}
		s.askReq(&confirmReq{title: "标题", body: "说明", ok: "执行", onOK: func() {}})
		at("a question")
		click(t, tt, "取消")
		at("answered")
		showNote(s, tt, env.Note{Title: "提示"})
		look("a notification")
		if !tt.HasText("提示") {
			t.Errorf("phone %v, leaps %v: no notification: %q", phone, leaps, tt.Texts())
		}
		pass(tt, 10*time.Second)
		at("its time over")
		if tt.HasText("提示") {
			t.Errorf("phone %v, leaps %v: the notification stays", phone, leaps)
		}
		s.navigate(env.Settings, "dns")
		at("another section")
		return out, built
	}
	compare := func(t *testing.T, phone bool) {
		want, all := walk(t, phone, false)
		got, few := walk(t, phone, true)
		for i := range want {
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Errorf("phone %v, %s: leaps to\n%+v\nwant\n%+v", phone, want[i].step, got[i].all, want[i].all)
			}
		}
		if few*2 > all {
			t.Errorf("phone %v: built %d times, %d without leaps", phone, few, all)
		}
	}
	t.Run("desktop", func(t *testing.T) { compare(t, false) })
	mobileLooks(t, func(t *testing.T) { compare(t, true) })
}

// TestTimePasses: the tests let time go by with pass. In a window that leaps,
// Advance draws nothing, and a check after it would read what was there before,
// so that one for what must not show could never fail.
func TestTimePasses(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, name := range files {
		if name == "sketch_test.go" || name == "leap_test.go" {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, ".Advance(") {
				t.Errorf("%s:%d: use pass(tt, d), not Advance: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
