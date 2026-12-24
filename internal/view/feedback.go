// 反馈问题 (docs/feedback-api.md): the dialog that builds a report, shows
// everything it would send, and sends it or saves it to a file; and the
// prompt after a crash of the previous run. Opened from 设置 › 关于, the
// tray menu and the crash prompt.

package view

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// feedbackDialog is the state of the 反馈问题 dialog.
type feedbackDialog struct {
	open     bool
	session  int // keys the inputs, so a new dialog starts empty
	desc     string
	prefill  string // what desc started as
	contact  string
	withDiag bool
	withLog  bool
	busy     string // "build", "send", "save" while a job runs
	err      string
	report   *model.FeedbackReport // the preview; nil while composing
	preview  string                // the report's JSON as sent
	expanded map[string]*bool      // attachments opened in the preview

	crash     *model.ErrorRecord // the crash prompt
	crashOpen bool
	big       bool // enlarged to the window (env.ExpandButton)
}

// OpenFeedback opens the 反馈问题 dialog (Env.OpenFeedback); safe from any
// goroutine. prefill, when not empty, starts the description.
func (s *Shell) OpenFeedback(prefill string) {
	s.post(func() {
		f := &s.fb
		if !f.open {
			f.session++
			f.desc, f.contact, f.err = prefill, "", ""
			f.prefill = prefill
			f.withDiag, f.withLog = true, false
			f.report, f.preview, f.expanded = nil, "", nil
		}
		f.open = true
	})
	s.ShowWindow()
}

// crashNotice is the "crash-report" notice: ask whether to report.
func (s *Shell) crashNotice() {
	info := s.api.FeedbackInfo()
	if info.LastCrash == nil {
		return
	}
	s.fb.crash, s.fb.crashOpen = info.LastCrash, true
}

// fbJob runs one feedback action off the UI thread; done runs on the UI
// thread with its outcome.
func (s *Shell) fbJob(kind string, job func() error, done func(err error)) {
	s.fb.busy, s.fb.err = kind, ""
	if s.opts.Sync { // tests
		err := job()
		s.fb.busy = ""
		if err != nil {
			s.fb.err = err.Error()
		}
		if done != nil {
			done(err)
		}
		return
	}
	go func() {
		err := job()
		s.post(func() {
			s.fb.busy = ""
			if err != nil {
				s.fb.err = err.Error()
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

// previewJSON is the report as the server receives it, attachments listed
// by name and size (their text is shown below it).
func previewJSON(rep model.FeedbackReport) string {
	type file struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	w := struct {
		ID          string              `json:"id"`
		Kind        string              `json:"kind"`
		CreatedAt   time.Time           `json:"createdAt"`
		Description string              `json:"description"`
		Contact     string              `json:"contact,omitempty"`
		App         model.FeedbackApp   `json:"app"`
		Errors      []model.ErrorRecord `json:"errors"`
		Log         string              `json:"log,omitempty"`
		Attachments []file              `json:"attachments"`
	}{rep.ID, rep.Kind, rep.CreatedAt, rep.Description, rep.Contact, rep.App, rep.Errors, rep.Log, []file{}}
	for _, a := range rep.Attachments {
		w.Attachments = append(w.Attachments, file{a.Name, a.Size})
	}
	b, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func fmtSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func endpointHost(ep string) string {
	if u, err := url.Parse(strings.TrimSpace(ep)); err == nil && u.Host != "" {
		return u.Host
	}
	return ep
}

// footButton is a button of a dialog's bottom row.
func (s *Shell) footButton(c *ui.Context, b env.Btn) ui.Element {
	b.OnCard = b.Kind == env.Secondary
	return env.DialogButton(env.Button(c, b), s.env.Touch)
}

// feedbackDialogs draws the crash prompt and the 反馈问题 dialog.
func (s *Shell) feedbackDialogs(c *ui.Context) {
	tk := env.Tokens(c)
	k := s.env.Kit
	f := &s.fb
	if f.crash != nil {
		cr := f.crash
		env.Dialog(c, &f.crashOpen, env.DialogOptions{
			Title: i18n.T("上次异常退出，是否反馈？"), Width: 440,
			Icon: func() { ui.Box(c).TextColor(tk.Warn).Children(func() { k.Icon(c, "warn", 18) }) },
		}, func() {
			env.Text(c, env.TextBody, i18n.T("反馈会附上崩溃记录，发送前可以查看全部内容。")).Shrink(0)
			env.LongText(c, cr.Message, true)
		}, func() {
			if s.footButton(c, env.Btn{Kind: env.Secondary, Label: i18n.T("不用了")}).Clicked() {
				f.crashOpen = false
			}
			if s.footButton(c, env.Btn{Label: i18n.T("反馈…")}).Clicked() {
				f.crashOpen = false
				s.OpenFeedback(i18n.Tf("上次澜流意外退出（%s）。", cr.Time.Local().Format("2006-01-02 15:04")))
			}
		})
		if !f.crashOpen {
			f.crash = nil
			if s.opts.Sync {
				s.api.DismissLastCrash()
			} else {
				go s.api.DismissLastCrash()
			}
		}
	}
	if !f.open {
		return
	}
	info := s.api.FeedbackInfo()
	title, next := i18n.T("反馈问题|标题"), i18n.T("预览将要发送的内容")
	if env.FormOf(c) == env.FormPhone {
		// They share the sheet's title bar with 取消.
		title, next = i18n.T("反馈问题|短"), i18n.T("预览")
		if f.report == nil {
			f.big = false // the bar has no 还原 for what the preview enlarged
		}
	}
	// What was typed is not lost to a click beside the dialog, or a pull.
	o := env.DialogOptions{Title: title, Width: 600, Expanded: &f.big,
		Unsaved: f.desc != f.prefill || f.contact != ""}
	var footer func()
	if f.report == nil {
		o.OK = &env.Btn{Label: next, Busy: f.busy == "build",
			Disabled: f.busy != "" || strings.TrimSpace(f.desc) == "",
			OnClick:  s.buildFeedback}
	} else {
		footer = func() {
			s.dialogFooter(c, func() { s.feedbackPreviewButtons(c, info) })
		}
	}
	env.Dialog(c, &f.open, o, func() {
		// Keyed by the session, so that a new dialog starts with empty
		// inputs.
		ui.Column(c.Key(fmt.Sprint("feedback-", f.session))).Gap(12).MinHeight(0).Shrink(1).Grow(1).Children(func() {
			if f.report == nil {
				s.feedbackCompose(c, info)
			} else {
				s.feedbackPreview(c, info)
			}
		})
	}, footer)
}

func (s *Shell) feedbackCompose(c *ui.Context, info model.FeedbackInfo) {
	f := &s.fb
	k := s.env.Kit
	busy := f.busy != ""
	tk, sz := env.Tokens(c), env.Sizes(c)
	caption := func(text string) {
		env.Text(c, env.TextCaption, text).TextColor(tk.Muted)
	}
	caption(i18n.T("发送前会展示将要上传的全部内容。"))
	maxLines := 10
	if f.big {
		maxLines = 30 // enlarged: room for a long account
	}
	size, _ := env.TextStyle(c, env.TextBody)
	desc := env.Typed(c, ui.TextArea(c.Key("fb-desc"), &f.desc)).Lines(4, maxLines).Placeholder(i18n.T("例如：开启 TUN 后部分网站打不开，重启内核后恢复")).Label(i18n.T("问题描述")).ReadOnly(busy).
		FontSize(size).Padding(8, 14).Radius(sz.FieldRadius).Border(0, ui.Transparent).Background(tk.Track)
	// The edge of env.Input, which has one line.
	desc.DrawOver(func(p *ui.Painter, r ui.Rect) {
		switch {
		case desc.Valid() && desc.Focused():
			p.Stroke(r, tk.Accent, sz.FieldRadius, 1.5)
		case tk.OutlineWidth > 0:
			p.Stroke(r, tk.Outline, sz.FieldRadius, tk.OutlineWidth)
		}
	})
	env.Input(c.Key("fb-contact"), &f.contact, "").Placeholder(i18n.T("邮箱或其他联系方式（可选）")).Label(i18n.T("联系方式")).ReadOnly(busy)
	ui.Column(c).Gap(6).Children(func() {
		env.Checkbox(c.Key("fb-diag"), &f.withDiag, i18n.T("附带诊断信息：脱敏后的设置与配置、内核的警告和错误、网络状态")).Disabled(busy)
		env.Checkbox(c.Key("fb-log"), &f.withLog, i18n.T("附带最近的澜流运行日志（已脱敏）")).Disabled(busy)
		if info.Errors > 0 {
			caption(i18n.Tf("最近的错误记录（至多 %d 条）会一并附上", 50))
		}
	})
	caption(i18n.T("节点地址、密码、订阅链接和令牌会被去除，公网 IP 会被遮盖；不包含连接明细和访问过的域名。"))
	if strings.TrimSpace(info.Endpoint) == "" {
		k.Banner(c, "info", i18n.T("未设置上报地址，报告只能保存到文件。可在 设置 › 关于 › 反馈上报 中配置。"), nil)
	}
	if f.err != "" {
		env.Text(c, env.TextCaption, f.err).TextColor(tk.BadText).Selectable()
	}
}

// buildFeedback makes the report to preview.
func (s *Shell) buildFeedback() {
	f := &s.fb
	opts := model.FeedbackOptions{Description: f.desc, Contact: f.contact, IncludeDiagnostics: f.withDiag, IncludeLog: f.withLog}
	var rep model.FeedbackReport
	s.fbJob("build", func() (err error) {
		rep, err = s.api.BuildFeedback(opts)
		return err
	}, func(err error) {
		if err == nil {
			f.report, f.preview, f.expanded = &rep, previewJSON(rep), map[string]*bool{}
		}
	})
}

func (s *Shell) feedbackPreview(c *ui.Context, info model.FeedbackInfo) {
	f := &s.fb
	rep := f.report
	where := i18n.T("未设置上报地址，只能保存到文件")
	if info.Endpoint != "" {
		where = i18n.Tf("将发送到 %s", endpointHost(info.Endpoint))
	}
	tk, sz := env.Tokens(c), env.Sizes(c)
	env.Num(c, env.TextCaption, i18n.Tf("报告 %s · 共 %s · %s", rep.ID, fmtSize(rep.Size), where)).TextColor(tk.Muted).Selectable()
	// The report fills the dialog's height and scrolls in its frame, which
	// stays; enlarged, it has nearly the whole window.
	ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Padding(8, 10).Radius(sz.FieldRadius).Background(tk.Track).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			env.Text(c, env.TextMini, f.preview).Font("monospace").Selectable()
			if len(rep.Attachments) > 0 {
				env.Text(c, env.TextBodyStrong, i18n.Tf("附件：诊断包 diagnostics.tar.gz，%d 个文件", len(rep.Attachments)))
				for _, a := range rep.Attachments {
					open := f.expanded[a.Name]
					if open == nil {
						open = new(bool)
						f.expanded[a.Name] = open
					}
					att := ui.CollapsibleBase(c.Key("fb-att-"+a.Name), open)
					row := att.Trigger.Gap(6).Padding(4, 0).AlignItems(ui.Center)
					if env.FormOf(c) != env.FormDesktop {
						row.MinHeight(env.TouchSize)
					}
					row.Children(func() {
						ui.Box(c).TextColor(tk.Muted).Shrink(0).Rotate(90 * att.Progress()).Children(func() { s.env.Kit.Icon(c, "chevron", sz.IconInline) })
						env.OneLine(c, env.Num(c, env.TextBody, a.Name+" · "+fmtSize(a.Size))).Shrink(1)
					})
					att.Panel(func() {
						env.Text(c, env.TextMini, a.Content).Font("monospace").Selectable().Padding(4, 0, 4, sz.IconInline+6)
					})
				}
			}
		})
	})
	if f.err != "" {
		env.Text(c, env.TextCaption, f.err).TextColor(tk.BadText).Selectable()
	}
}

// feedbackPreviewButtons is the footer of the preview step.
func (s *Shell) feedbackPreviewButtons(c *ui.Context, info model.FeedbackInfo) {
	f := &s.fb
	rep := f.report
	busy := f.busy != ""
	switch f.busy {
	case "send":
		env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在发送"))
	case "save":
		env.Spinner(c, env.Sizes(c).IconInline, i18n.T("正在保存"))
	}
	if s.footButton(c, env.Btn{Kind: env.Secondary, Label: i18n.T("返回修改"), Disabled: busy}).Clicked() {
		f.report, f.preview, f.err = nil, "", ""
	}
	ui.Spacer(c)
	// Without an endpoint the file is all the report can go to: it is the
	// main button, and there is no 发送.
	save := env.Btn{Kind: env.Secondary, Label: i18n.T("保存到文件…"), Disabled: busy}
	if info.Endpoint == "" {
		save.Kind = env.Primary
	}
	if s.footButton(c, save).Clicked() {
		id := rep.ID
		go s.saveFeedback(id)
	}
	if info.Endpoint == "" {
		return
	}
	if s.footButton(c, env.Btn{Label: i18n.T("发送"), Disabled: busy}).Clicked() {
		id := rep.ID
		var sent model.FeedbackSent
		s.fbJob("send", func() (err error) {
			sent, err = s.api.SendFeedback(id)
			return err
		}, func(err error) {
			if err != nil {
				return
			}
			f.open = false
			msg := i18n.T("反馈已发送")
			if sent.Duplicate {
				msg = i18n.T("这份反馈之前已发送过")
			}
			detail := i18n.Tf("报告 ID：%s", sent.ID)
			if sent.URL != "" {
				detail += "\n" + sent.URL
			}
			s.toast(env.Note{Title: msg, Detail: detail})
		})
	}
}

// saveFeedback asks where to save the report and writes it there.
func (s *Shell) saveFeedback(id string) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       i18n.T("保存反馈报告"),
		Message:     i18n.T("报告与预览中的内容相同，可以自行发送给开发者。"),
		DefaultPath: "lanflow-feedback-" + time.Now().Format("20060102-1504") + ".zip",
		Filters:     []mygo.FileFilter{{Name: i18n.T("ZIP 压缩包"), Extensions: []string{"zip"}}},
	})
	if err != nil || path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".zip"
	}
	s.post(func() {
		s.fbJob("save", func() error { return s.api.SaveFeedback(id, path) }, func(err error) {
			if err != nil {
				return
			}
			env.RevealInFolder(path)
			s.toast(env.Note{Title: i18n.Tf("已保存到 %s", filepath.Base(path))})
		})
	})
}
