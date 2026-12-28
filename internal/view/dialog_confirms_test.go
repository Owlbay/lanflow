package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The error detail is called what happened and does not say that again under
// it; a first line too long for a title is whole there, called what it says
// before its first colon. 复制 has the whole.
func TestErrorDetailTitle(t *testing.T) {
	const get = `Get "https://sub.example.com:8443/api": dial tcp 203.0.113.7:443: i/o timeout`
	for _, x := range []struct{ text, title, body string }{
		{"更新订阅失败\nline 2: i/o timeout", "更新订阅失败", "line 2: i/o timeout"},
		{"超时", "超时", ""},
		// A file that was not written: what failed, not where.
		{"导出失败：open /Volumes/USB/conns.csv: permission denied", "导出失败", "导出失败：open /Volumes/USB/conns.csv: permission denied"},
		{"更新失败：超时", "更新失败：超时", ""},
		{"更新失败：" + get, "更新失败", "更新失败：" + get},
		{"更新失败: " + get, "更新失败", "更新失败: " + get},
		{"更新失败：" + get + "\n第二行", "更新失败", "更新失败：" + get + "\n第二行"},
		// A colon in quotes, an address, a port or a time cuts nothing.
		{"「公司：北京」这个订阅没有能够按时完成更新：超时", "「公司：北京」这个订阅没有能够按时完成更新：超时",
			"「公司：北京」这个订阅没有能够按时完成更新：超时"},
		{"连不上 https://sub.example.com:8443/api 从 12:30:05 起一直这样", "连不上 https://sub.example.com:8443/api 从 12:30:05 起一直这样",
			"连不上 https://sub.example.com:8443/api 从 12:30:05 起一直这样"},
		// What is before the colon is too long itself.
		{"这个订阅在最近二十四小时里连续多次没有能够完成更新操作：超时", "这个订阅在最近二十四小时里连续多次没有能够完成更新操作：超时",
			"这个订阅在最近二十四小时里连续多次没有能够完成更新操作：超时"},
	} {
		_, s, tt := newSketch(t)
		s.showDetail("", x.text)
		tt.Frame()
		panel, in := panelOf(tt)
		if panel == nil || panel.label != x.title {
			t.Errorf("%q: called %v, want %q", x.text, panel, x.title)
			continue
		}
		var texts []string
		for _, e := range in {
			if e.text != "" {
				texts = append(texts, e.text)
			}
		}
		want := x.title
		if x.body != "" {
			want += "|" + x.body
		}
		if got := strings.Join(texts, "|"); got != want {
			t.Errorf("%q: it reads %q, want %q", x.text, got, want)
		}
		click(t, tt, "复制")
		if got := tt.Clipboard(); got != x.text {
			t.Errorf("copied %q, want %q", got, x.text)
		}
	}
}

// The details of a notification and of a message are called what that is, and
// have what it explains and the original text under it, never as the title. A
// title that does not fit is whole there too.
func TestDetailOfNoteTitle(t *testing.T) {
	const raw = "Config: IPC failed"
	long := strings.Repeat("这个标题很长", 10)
	for _, x := range []struct {
		name              string
		note              env.Note
		title, body, copy string
	}{
		{"original text alone", env.Note{Title: "没能连接", Raw: raw}, "没能连接", raw, "没能连接\n" + raw},
		{"explained", env.Note{Title: "TUN 没有开启", Detail: "连接超时。", Raw: raw}, "TUN 没有开启", "连接超时。\n" + raw, "TUN 没有开启\n连接超时。\n" + raw},
		{"a long title", env.Note{Title: long, Detail: "连接超时。"}, long, long + "\n连接超时。", long + "\n连接超时。"},
		{"nothing but a long title", env.Note{Title: long}, long, long, long},
	} {
		t.Run(x.name, func(t *testing.T) {
			_, s, tt := newPhoneSketch(t)
			x.note.Level = env.Attention
			showNote(s, tt, x.note)
			click(t, tt, "查看详情")
			settlePhone(tt)
			checkDetail(t, tt, x.title, x.body, x.copy)
		})
	}
	t.Run("message", func(t *testing.T) {
		api, s, tt := newTest(t)
		api.PushNotice(app.NewNotice(app.EvRollback, "新配置没有生效", "已恢复之前的配置。").Because(errors.New(raw)))
		told(s)
		clickBell(t, tt)
		click(t, tt, "查看原因")
		settle(tt)
		checkDetail(t, tt, "新配置没有生效", "已恢复之前的配置。\n"+raw, "新配置没有生效\n已恢复之前的配置。\n"+raw)
	})
}

// checkDetail has the detail dialog called title, with body under it, and 复制
// copy all of copied.
func checkDetail(t *testing.T, tt *ui.Tester, title, body, copied string) {
	t.Helper()
	panel, in := panelOf(tt)
	if panel == nil || panel.label != title {
		t.Fatalf("called %v, want %q: %q", panel, title, tt.Texts())
	}
	var texts []string
	for _, e := range in {
		if e.text != "" {
			texts = append(texts, e.text)
		}
	}
	if want := []string{title, body}; !slices.Equal(texts, want) {
		t.Errorf("it reads %q, want %q", texts, want)
	}
	click(t, tt, "复制")
	if got := tt.Clipboard(); got != copied {
		t.Errorf("copied %q, want %q", got, copied)
	}
}

// The narrowest phone has the title of a failed update whole, in two lines, in
// each language.
func TestErrorDetailTitleOnPhone(t *testing.T) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	mobile.SetLook(mobile.Material)
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		api, s, tt := newPhoneSketch(t)
		speak(t, api, lang)
		tt.SetSize(360, 780)
		for _, text := range []string{
			fmt.Errorf(i18n.T("%w。仍在使用上次的配置。"), errors.New(i18n.Tf("没有可用的节点：%s", i18n.Tf("下载失败：无法连接到 %s，请检查网络或链接", "sub.example.com")))).Error(),
			i18n.Tf("以下订阅更新失败：%s。详情见订阅列表。", "a, b, c"),
			i18n.Tf("下载失败：无法连接到 %s，请检查网络或链接", "sub.example.com"),
		} {
			s.showDetail("", text)
			settlePhone(tt)
			panel, in := panelOf(tt)
			if want := beforeColon(text); panel == nil || want == "" || panel.label != want {
				t.Errorf("%s: called %v, want %q", lang, panel, want)
				continue
			}
			line := linesHeight(t, panel.label, 17, 1000) // in the font of its script
			for _, e := range in {
				if e.text == panel.label && (e.cut || e.box.H > 2*line+1) {
					t.Errorf("%s: %v does not show in two lines (cut %v)", lang, e, e.cut)
				}
			}
		}
	}
}

// Enlarged text leaves a title room for less: a line that no longer fits is
// whole under it.
func TestErrorDetailTitleLargeText(t *testing.T) {
	const text = "订阅没有能够完成更新，请稍后再试一次"
	_, s, tt := newSketch(t)
	s.showDetail("", text)
	for _, x := range []struct {
		scale float32
		times int
	}{{1, 1}, {2, 2}} {
		tt.SetPreferences(ui.Preferences{TextScale: x.scale})
		tt.Frame()
		tt.Frame()
		n := 0
		_, in := panelOf(tt)
		for _, e := range in {
			if e.text == text {
				n++
			}
		}
		if n != x.times {
			t.Errorf("at %v it is there %d times, want %d: %q", x.scale, n, x.times, tt.Texts())
		}
	}
}

// 放弃修改？ of a page is the one Dialog asks: 继续编辑, which has the focus, or
// 放弃, which takes no click as it comes up.
func TestConfirmDiscard(t *testing.T) {
	for _, x := range []struct{ title, body, shown string }{
		{"", "", "放弃修改？"},
		{"放弃未应用的更改？", "「嗅探」中的修改会丢失。", "放弃未应用的更改？"},
	} {
		_, s, tt := newSketch(t)
		discarded := 0
		ask := func() {
			s.env.ConfirmDiscard(x.title, x.body, func() { discarded++ })
			tt.Frame()
			tt.Frame()
			if panel, _ := panelOf(tt); panel == nil || panel.label != x.shown || x.body != "" && !tt.HasText(x.body) {
				t.Fatalf("asked %v: %q", panel, tt.Texts())
			}
		}
		ask()
		click(t, tt, "放弃") // too soon
		tt.Frame()
		if discarded != 0 || !s.confirmOpen {
			t.Fatalf("a click as it came up discarded: %d", discarded)
		}
		tt.Key(0, ui.KeyEnter) // 继续编辑 has the focus
		tt.Frame()
		tt.Frame()
		if discarded != 0 || len(s.confirms) != 0 {
			t.Fatalf("Enter: discarded %d, %d waiting", discarded, len(s.confirms))
		}
		ask()
		click(t, tt, "继续编辑")
		tt.Frame()
		ask()
		answer(t, tt, "放弃")
		tt.Frame()
		if discarded != 1 {
			t.Errorf("discarded %d times", discarded)
		}
	}
}

// Content that does not work, which the user just asked for, is said by the
// dialog alone, with no toast beside it, and 复制 has the error.
func TestInvalidConfigWithoutToast(t *testing.T) {
	_, s, tt := newSketch(t)
	s.navigate(env.Subs, "")
	tt.Frame()
	click(t, tt, "更多 备用机场")
	if err := tt.ChooseMenuItem("使用此订阅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !s.invalidOpen {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	if tt.HasText("查看详情") {
		t.Errorf("a toast beside it: %q", tt.Texts())
	}
	click(t, tt, "复制")
	if got := tt.Clipboard(); !strings.Contains(got, "line 42") {
		t.Errorf("copied %q", got)
	}
}

// A host too long for the title of the question loses its middle there, and is
// whole under it.
func TestCaptureHostTitle(t *testing.T) {
	_, s, tt := newSketch(t)
	const host = "a-very-long-name-of-a-service.in-some-region.cdn.example.com"
	s.navigate(env.Capture, "add-host:"+host)
	tt.Frame()
	tt.Frame()
	panel, _ := panelOf(tt)
	if panel == nil || panel.label != "解密 a-very-long-…n.example.com？" {
		t.Fatalf("title %v: %q", panel, tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "+."+host) {
		t.Errorf("the host is nowhere whole: %q", tt.Texts())
	}
}

// What the system asks for before it trusts a root is said first: macOS wants a
// password, Windows a yes. It asks nothing where the user installs the root.
func TestNewRootSaysPassword(t *testing.T) {
	const password, yes = "系统会要求登录密码", "系统会要求确认"
	for _, x := range []struct {
		opts           Options
		renew, install string // "" for no such question
	}{
		{Options{Mac: true}, password + "，可能询问两次。", password + "。"},
		{Options{Windows: true}, yes + "，可能询问两次。", yes + "。"},
		{Options{Linux: true}, "", ""},
	} {
		says := func(tt *ui.Tester, title, want string) {
			t.Helper()
			panel, in := panelOf(tt)
			if panel == nil || panel.label != title {
				t.Fatalf("%+v: no %s: %q", x.opts, title, tt.Texts())
			}
			var all string
			for _, e := range in {
				all += e.text + "\n"
			}
			for _, w := range []string{password, yes} {
				if strings.Contains(all, w) != (want != "" && strings.HasPrefix(want, w)) {
					t.Errorf("%+v, %s: %q", x.opts, title, all)
				}
			}
			if !strings.Contains(all, want) {
				t.Errorf("%+v, %s: %q, want %q", x.opts, title, all, want)
			}
		}
		_, s, tt := certShell(t, x.opts)
		headerMenu("重新生成根证书…")(t, nil, s, tt)
		tt.Frame()
		says(tt, "重新生成根证书？", x.renew)

		api, _, tt := certShell(t, x.opts)
		api.SetCaptureCA(model.CANone, time.Time{}, time.Time{})
		settle(tt)
		if x.install == "" {
			if tt.HasText("安装根证书") {
				t.Errorf("%+v: %q", x.opts, tt.Texts())
			}
			continue
		}
		click(t, tt, "安装根证书")
		settle(tt)
		says(tt, "安装抓包根证书", x.install)
	}
}

// A program's name is whole in the title where that takes two lines at most, of
// which the first may end after one of its points; else it is cut there, and whole
// in the body. Enlarged text scrolls the title, which
// then has it whole.
func TestAppNameTitle(t *testing.T) {
	const google = "com.google.android.googlequicksearchbox"
	const long = "com.example.internationalbusiness.android.enterprisemessaging.notificationservice"
	for _, x := range []struct {
		name  string
		phone bool
		scale float32
		cut   bool
	}{
		{"com.apple.WebKit.Networking", false, 1, false},
		{"Google Chrome Helper (Renderer)", false, 1, false},
		{google, false, 1, false},
		{google, true, 1, false},
		{long, true, 1, true},
		{"nsurlsessiond", true, 1, false},
		{google, true, 2, false},
		{long, true, 2, false},
	} {
		var s *Shell
		var tt *ui.Tester
		if x.phone {
			mobile.SetLook(mobile.Cupertino)
			t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })
			_, s, tt = newPhoneSketch(t)
			tt.SetSize(360, 640)
			tt.SetPreferences(ui.Preferences{TextScale: x.scale})
			settlePhone(tt)
			s.env.ConfirmNamed("解密程序 %s？", x.name, "正文", "添加", func() {})
		} else {
			_, s, tt = newSketch(t)
			s.navigate(env.Capture, "add-app:/usr/local/bin/"+x.name+"\n"+x.name)
		}
		tt.Frame()
		tt.Frame()
		pass(tt, time.Second)
		tt.Frame()
		panel, in := panelOf(tt)
		if panel == nil {
			t.Fatalf("%+v: no dialog: %q", x, tt.Texts())
		}
		var texts []string
		for _, e := range in {
			if e.text != "" {
				texts = append(texts, e.text)
				if strings.ReplaceAll(e.text, "\u200b", "") == panel.label && e.cut {
					t.Errorf("%+v: the title is cut off", x)
				}
			}
		}
		if h, ok := tt.AccessByRole(ui.RoleHeading, panel.label); !ok {
			t.Errorf("%+v: no title %q for a screen reader: %+v", x, panel.label, h)
		}
		whole := panel.label == "解密程序 "+x.name+"？"
		if whole == x.cut || x.cut && !strings.Contains(panel.label, "…") {
			t.Errorf("%+v: called %q", x, panel.label)
		}
		if len(texts) < 2 || strings.HasPrefix(texts[1], x.name+"\n") != x.cut {
			t.Errorf("%+v: it reads %q", x, texts)
		}
	}
}
