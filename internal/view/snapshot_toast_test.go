package view

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// downNotice is a failure with an explanation and two buttons, todoNotice what
// the user has to do, with the original text behind 「查看详情」, and
// vaultNotice the longest explanation there is.
func downNotice() app.Notice {
	space := "" // between sentences, as the service writes them
	if l := i18n.Lang(); l == i18n.EN || l == i18n.KO {
		space = " "
	}
	return app.NewNotice(app.EvConnDown, i18n.T("连接已中断"), i18n.T("内核意外退出，重新启动失败。")+space+i18n.T("系统代理已关闭，网络恢复直连。"))
}

func todoNotice() app.Notice {
	return app.NewNotice(app.EvDNSNotSet, i18n.T("部分 DNS 查询可能绕过 Lanflow"), i18n.T("没能修改系统 DNS。")).Because(errors.New("networksetup: exit status 4"))
}

func vaultNotice() app.Notice {
	return app.NewNotice(app.EvVaultLocked, i18n.T("有加密内容读不到"),
		i18n.Tf("读不到本机的加密密钥，这些内容暂时不能用：%s。数据仍在本机。", i18n.T("订阅链接|项")+i18n.T("、")+i18n.T("手动节点|项"))+
			i18n.T("配置同步、备份和导出已暂停。")+"\n"+i18n.T("请完全退出 Lanflow 再重新打开；如果仍然这样，说明原来的密钥已丢失，需要重新填写这些内容。"))
}

func newsNotice() app.Notice {
	return app.NewNotice(app.EvWiFiSwitched, i18n.Tf("已切换到「%s」", "备用机场"), i18n.Tf("连上了 Wi-Fi「%s」。", "Office"))
}

// tell has the service tell ns, as each comes.
func tell(s *Shell, tt *ui.Tester, ns ...app.Notice) {
	for _, n := range ns {
		queueNotice(s, n)
		tt.Frame()
	}
	settleToast(tt)
}

// snapDelete deletes name, with the way back.
func snapDelete(s *Shell, name string) {
	d := deletionOf(name, nil)
	d.Title = i18n.Tf("已删除「%s」", name)
	s.env.Undoable(d.Undo)
}

// noteSnapshots are the notifications of every level, in every place and one
// over another, on a computer, a tablet and a phone.
var noteSnapshots = []snapshot{
	{name: "note-done", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		showNote(s, tt, env.Note{Title: i18n.T("已复制")})
		showNote(s, tt, env.Note{Title: i18n.T("已复制")})
	}},
	{name: "note-doing", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(s, tt, app.NewNotice(app.EvPortWait, i18n.T("正在等待端口释放"), ""))
	}},
	{name: "note-undo", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		snapDelete(s, "A")
		snapDelete(s, "B")
		settleToast(tt)
		pass(tt, 2*time.Second)
	}},
	{name: "note-news", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(s, tt, newsNotice())
	}},
	{name: "note-todo", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		n := todoNotice()
		n.Count = 3
		tell(s, tt, n)
	}},
	{name: "note-fail", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(s, tt, downNotice())
	}},
	{name: "note-long", page: env.Overview, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(s, tt, vaultNotice())
	}},
	{name: "note-stack", page: env.Subs, prep: noteStack},
	{name: "note-under", page: env.Subs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		n := env.Note{Level: env.Attention, Title: downNotice().Title, Detail: downNotice().Detail, Unasked: true,
			Second: i18n.T("查看详情"), OnSecond: func() {}, Action: i18n.T("重新启动"), OnAction: func() {}}
		tell(s, tt, newsNotice())
		showNote(s, tt, n)
		if !s.opts.Mobile {
			tt.Key(0, ui.KeyF6)
			settleToast(tt)
		}
	}},
	{name: "note-logs", page: env.Logs, prep: func(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
		tell(s, tt, downNotice())
		at, _ := tt.Find(downNotice().Title)
		for range 5 {
			tt.Scroll(at.X, 330, 0, -300)
			tt.Frame()
		}
		tt.Move(1, 1)
		settleToast(tt)
	}},
}

// noteStack fills the three places, with cards under the one that shows.
func noteStack(_ *testing.T, _ *fake.Fake, s *Shell, tt *ui.Tester) {
	snapDelete(s, "A")
	tell(s, tt, newsNotice(), downNotice(), todoNotice())
	showNote(s, tt, env.Note{Title: i18n.T("已复制")})
}

// phoneNoteSnapshots are those of a phone held sideways, with its keyboard up,
// and with large text.
var phoneNoteSnapshots = []snapshot{
	{name: "note-side", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		w, h := 844, 390
		if env.Material() {
			w, h = 780, 360
		}
		tt.SetInsets(0, 59, 21, 59)
		tt.SetSize(w, h)
		noteStack(t, api, s, tt)
	}},
	{name: "note-keyboard", page: env.Proxies, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetInsets(47, 0, 336, 0)
		noteStack(t, api, s, tt)
	}},
	{name: "note-large", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tell(s, tt, downNotice())
		snapDelete(s, "A")
		settleToast(tt)
	}},
	{name: "note-large-keyboard", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tt.SetInsets(47, 0, 336, 0)
		noteStack(t, api, s, tt)
	}},
	{name: "note-large-side", page: env.Subs, prep: func(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
		tt.SetPreferences(ui.Preferences{TextScale: 2})
		tt.SetInsets(0, 0, 21, 50)
		tt.SetSize(780, 360)
		snapDelete(s, "HK 香港 IPLC 专线 03 [x2] 备用机场 Premium")
		tell(s, tt, downNotice())
		showNote(s, tt, env.Note{Title: i18n.Tf("已切换到「%s」", "备用机场")})
	}},
}
