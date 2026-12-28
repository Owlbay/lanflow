package settings

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 设置 › 关于 › 反馈问题 and 反馈上报 (docs/feedback-api.md): the entry to
// the 反馈问题 dialog, and where reports go — the endpoint, its token in
// the keychain and the optional automatic report. Empty by default: reports
// can then only be saved to a file.

// feedbackDocURL explains the report contract for a self-hosted endpoint.
const feedbackDocURL = "https://github.com/Owlbay/lanflow/blob/main/docs/feedback-api.md"

// repoURL is the project's GitHub page, where 关于 › 在 GitHub 上点 Star
// sends the user.
const repoURL = "https://github.com/Owlbay/lanflow"

type feedbackUI struct {
	open         bool
	endpoint     field
	fields       savingFields
	token        string
	tokenSession int
}

func validEndpoint(v string) bool {
	return strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://localhost") || strings.HasPrefix(v, "http://127.0.0.1")
}

// feedbackRows are the rows of 关于.
func (p *Page) feedbackRows(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	info := e.API.FeedbackInfo()
	e.Kit.Row(c, i18n.T("反馈问题"), "", func() {
		cardButton(c, i18n.T("反馈问题…"), e.OpenFeedback == nil, func() {
			if e.OpenFeedback != nil {
				e.OpenFeedback()
			}
		})
	})
	desc := i18n.T("未设置上报地址：反馈只能保存到文件")
	if info.Endpoint != "" {
		desc = i18n.Tf("发送到 %s", info.Endpoint)
		if info.AutoReport {
			desc += i18n.T(" · 出错时自动上报错误摘要")
		}
	}
	e.Kit.Row(c, i18n.T("反馈上报"), desc, func() {
		cardButton(c, i18n.T("配置…"), false, func() { p.fbk.open = true }).Description(i18n.T("反馈上报"))
	})
}

// phoneFeedback is 反馈问题 and 反馈上报 on a phone: 反馈问题 as a row,
// the endpoint and the token each with an editor behind, the switch.
func (p *Page) phoneFeedback(c *ui.Context, t *ui.Theme, s model.Settings) {
	e := p.e
	info := e.API.FeedbackInfo()
	phoneBlock(c, "", "", func() {
		if e.OpenFeedback != nil && p.navRow(c, i18n.T("反馈问题"), "", "") {
			e.OpenFeedback()
		}
	})
	foot := i18n.T("未设置上报地址：反馈只能保存到文件")
	if info.Endpoint != "" {
		foot = i18n.Tf("发送到 %s", info.Endpoint)
	}
	phoneBlock(c, i18n.T("反馈上报"), foot, func() {
		host := strings.TrimPrefix(strings.TrimPrefix(s.Feedback.Endpoint, "https://"), "http://")
		if p.navRow(c, i18n.T("上报地址"), "", valueOr(host, i18n.T("未设置"))) {
			p.pushEdit(i18n.T("上报地址"), i18n.T("填你自己部署的服务地址；留空则反馈只能保存到文件。"), s.Feedback.Endpoint, func(v string) error {
				v = strings.TrimRight(strings.TrimSpace(v), "/")
				s := p.current()
				switch {
				case v != "" && !validEndpoint(v):
					return errors.New(i18n.T("上报地址须是以 https:// 开头的完整地址"))
				case v != s.Feedback.Endpoint:
					s.Feedback.Endpoint = v
					if v == "" {
						s.Feedback.AutoReport = false
					}
					p.save(s, "", nil)
				}
				return nil
			}, address, placeholderOpt("https://lanflow-feedback.example.workers.dev"), doneOpt(i18n.T("保存")))
		}
		tok := i18n.T("未设置")
		if info.TokenSet {
			tok = i18n.T("已设置")
		}
		if p.navRow(c, i18n.T("访问令牌"), "", tok) {
			p.fbk.token = ""
			p.pushPage(i18n.T("访问令牌"), p.phoneFeedbackToken)
		}
		if s.Feedback.Endpoint != "" {
			p.switchRow(c, i18n.T("出错时自动上报"), i18n.T("只发送错误摘要（时间、类别、脱敏后的消息与版本），不含诊断信息和日志"), s.Feedback.AutoReport, func(on bool) {
				s.Feedback.AutoReport = on
				p.save(s, "", nil)
			})
		}
	})
}

// saveFeedbackToken stores the token typed. Until it is stored it stays in its
// field; saved runs then, nil for nothing.
func (p *Page) saveFeedbackToken(saved func()) {
	f := &p.fbk
	tok := f.token
	if strings.TrimSpace(tok) == "" {
		return
	}
	p.e.WithKey(env.KeyWork{Name: "feedback-token", Do: func() error { return p.e.API.SetFeedbackToken(tok) }, Done: func(err error) {
		if err != nil {
			p.e.Failed(i18n.T("访问令牌没有保存"), err)
			return
		}
		if f.token == tok { // not another typed since
			f.token = ""
			f.tokenSession++
		}
		if saved != nil {
			saved()
		}
	}})
}

// clearFeedbackToken forgets the one stored.
func (p *Page) clearFeedbackToken() {
	p.e.WithKey(env.KeyWork{Name: "feedback-token", Failed: i18n.T("访问令牌没有清除"), Do: func() error { return p.e.API.SetFeedbackToken("") }})
}

// phoneFeedbackToken is the token's page on a phone: a new one to type
// and 保存, 清除 when one is set.
func (p *Page) phoneFeedbackToken(c *ui.Context) {
	f := &p.fbk
	set := p.e.API.FeedbackInfo().TokenSet
	ph := i18n.T("输入令牌")
	if set {
		ph = "••••••••"
	}
	save := func() {
		page := p.sub
		p.saveFeedbackToken(func() {
			if p.sub == page {
				p.sub = nil
			}
		})
	}
	env.RowGroup(c, func() {
		if env.RowInput(c, &f.token, env.RowInputOptions{Label: i18n.T("访问令牌"), Placeholder: ph}).Password().Submitted() {
			save()
		}
	}, env.RowGroupOptions{Note: i18n.T("可选，保存在本机的安全存储中")})
	wideSubmit(c, env.Btn{Kind: env.Primary, Label: i18n.T("保存"), Disabled: strings.TrimSpace(f.token) == "", OnClick: save})
	if set || p.lost(model.UnreadableFeedback) {
		env.RowGroup(c.Key("clear"), func() {
			env.RowAction(c, env.Btn{Kind: env.Danger, Label: i18n.T("清除令牌"), OnClick: func() {
				p.sub = nil
				p.clearFeedbackToken()
			}})
		})
	}
}

// feedbackConfigDialog is where reports go. The address saves as it commits,
// and as the dialog closes.
func (p *Page) feedbackConfigDialog(c *ui.Context, t *ui.Theme, s model.Settings, info model.FeedbackInfo) {
	e := p.e
	f := &p.fbk
	if !f.open {
		return
	}
	saveEndpoint := func(v string) string {
		v = strings.TrimRight(v, "/")
		switch {
		case v != "" && !validEndpoint(v):
			return i18n.T("上报地址须是以 https:// 开头的完整地址")
		case v != s.Feedback.Endpoint:
			s.Feedback.Endpoint = v
			if v == "" {
				s.Feedback.AutoReport = false
			}
			p.save(s, "", nil)
		}
		return ""
	}
	env.Dialog(c.Key("feedback-config"), &f.open, env.DialogOptions{Title: i18n.T("反馈上报")}, func() {
		f.fields.view(c, func() {
			k := env.Tokens(c)
			size, _ := env.TextStyle(c, env.TextCaption)
			ui.RichText(c).FontSize(size).TextColor(k.Muted).Children(func() {
				ui.Text(c, i18n.T("反馈会发送到你自己部署的服务，接口约定见 "))
				env.Link(c, "docs/feedback-api.md", feedbackDocURL)
				ui.Text(c, i18n.T("。留空则反馈只能保存到文件。"))
			})
			env.RowGroup(c, func() {
				env.AddressKeys(f.fields.row(c, &f.endpoint, s.Feedback.Endpoint,
					env.RowInputOptions{Label: i18n.T("上报地址"), Placeholder: "https://feedback.example.com"}, saveEndpoint))
			})
			tokNote := i18n.T("可选，保存在系统凭据管理器中")
			if !e.Windows {
				tokNote = i18n.T("可选，保存在本机的安全存储中")
			}
			env.RowGroup(c, func() {
				secretRow(c, i18n.T("访问令牌"), i18n.T("输入令牌"), f.tokenSession, &f.token, info.TokenSet, func() { p.saveFeedbackToken(nil) })
				if info.TokenSet || p.lost(model.UnreadableFeedback) {
					env.RowAction(c, env.Btn{Label: i18n.T("清除令牌"), OnClick: p.clearFeedbackToken})
				}
			}, env.RowGroupOptions{Note: tokNote})
			env.RowGroup(c, func() {
				auto := s.Feedback.AutoReport
				if env.RowSwitch(c, i18n.T("出错时自动上报"), i18n.T("只发送错误摘要（时间、类别、脱敏后的消息与版本），不含诊断信息和日志"), &auto).
					Disabled(p.saving || s.Feedback.Endpoint == "").Changed() {
					s.Feedback.AutoReport = auto
					p.save(s, "", nil)
				}
			})
		})
	}, nil)
	f.fields.closing(c, &f.open)
}
