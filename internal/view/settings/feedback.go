package settings

import (
	"errors"
	"strconv"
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
	endpointErr  string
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
		cardButton(c, i18n.T("配置…"), false, func() { p.fbk.open, p.fbk.endpointErr = true, "" }).Description(i18n.T("反馈上报"))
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
			}, address, placeholderOpt("https://lanflow-feedback.example.workers.dev"))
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

// phoneFeedbackToken is the token's page on a phone: a new one to type
// and 保存, 清除 when one is set.
func (p *Page) phoneFeedbackToken(c *ui.Context) {
	e := p.e
	f := &p.fbk
	info := e.API.FeedbackInfo()
	ph := i18n.T("输入令牌")
	if info.TokenSet {
		ph = "••••••••"
	}
	save := func() {
		tok := f.token
		if strings.TrimSpace(tok) == "" {
			return
		}
		f.token = ""
		f.tokenSession++
		p.sub = nil
		e.Run(func() error { return e.API.SetFeedbackToken(tok) }, i18n.T("令牌已保存"))
	}
	phoneGroup(c, func() {
		if phoneField(c, "fb-token-"+strconv.Itoa(f.tokenSession), i18n.T("访问令牌"), ph, &f.token, true, false).Submitted() {
			save()
		}
	})
	phoneFoot(c, i18n.T("可选，保存在本机的安全存储中"))
	wideButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("保存"), Disabled: strings.TrimSpace(f.token) == "", OnClick: save})
	if info.TokenSet {
		phoneSpacer(c)
		phoneGroup(c, func() {
			if actionRow(c, i18n.T("清除令牌"), true, false).Clicked() {
				p.sub = nil
				e.Run(func() error { return e.API.SetFeedbackToken("") }, i18n.T("令牌已清除"))
			}
		})
	}
}

const feedbackWidth = 520 // of feedbackConfigDialog

// feedbackFieldWidth is how wide the address may be beside its example, which
// breaks at its spaces and hyphens: 280, or what the dialog has room for.
func feedbackFieldWidth(c *ui.Context, example string) float32 {
	if env.TextScale(c) > 1 {
		return 280 // under it
	}
	size, weight := env.TextStyle(c, env.TextCaption)
	long := float32(0)
	for _, word := range strings.FieldsFunc(example, func(r rune) bool { return r == ' ' || r == '-' }) {
		w, _ := c.MeasureText(0, ui.Span{Text: word, Size: size, Weight: weight})
		long = max(long, w)
	}
	// Of the panel: what is around the card, in the row and between its parts.
	return min(280, feedbackWidth-2*env.Sizes(c).DialogPad-2-36-2*12-long-1)
}

func (p *Page) feedbackConfigDialog(c *ui.Context, t *ui.Theme, s model.Settings, info model.FeedbackInfo) {
	e := p.e
	f := &p.fbk
	if !f.open {
		return
	}
	saveEndpoint := func() {
		v := strings.TrimRight(strings.TrimSpace(f.endpoint.text), "/")
		switch {
		case v != "" && !validEndpoint(v):
			f.endpointErr = i18n.T("上报地址须是以 https:// 开头的完整地址")
		case v != s.Feedback.Endpoint:
			s.Feedback.Endpoint = v
			if v == "" {
				s.Feedback.AutoReport = false
			}
			p.save(s, "", nil)
		}
	}
	env.Dialog(c.Key("feedback-config"), &f.open, env.DialogOptions{Title: i18n.T("反馈上报"), Width: feedbackWidth},
		func() {
			k := env.Tokens(c)
			size, _ := env.TextStyle(c, env.TextCaption)
			ui.RichText(c).FontSize(size).TextColor(k.Muted).Children(func() {
				ui.Text(c, i18n.T("反馈会发送到你自己部署的服务，接口约定见 "))
				env.Link(c, "docs/feedback-api.md", feedbackDocURL)
				ui.Text(c, i18n.T("。留空则反馈只能保存到文件。"))
			})
			env.Card(c).Shrink(0).Dividers(1, env.CardHair(c)).Children(func() {
				example := i18n.T("例如 https://lanflow-feedback.example.workers.dev")
				e.Kit.Row(c, i18n.T("上报地址"), example, func() {
					ui.Column(c).Gap(4).AlignItems(ui.End).Shrink(1).MinWidth(0).MaxWidthPercent(100).Children(func() {
						if f.endpointErr == "" {
							f.endpoint.show(s.Feedback.Endpoint)
						}
						in := env.AddressKeys(rowInput(c, "fb-endpoint", &f.endpoint.text, feedbackFieldWidth(c, example), f.endpointErr)).Label(i18n.T("上报地址"))
						if in.Changed() {
							f.endpointErr = ""
						}
						if f.endpoint.commit(in) {
							saveEndpoint()
						}
						if f.endpointErr != "" {
							errorText(c, f.endpointErr)
						}
					})
				})
				tokDesc := i18n.T("可选，保存在系统钥匙串中")
				if info.TokenSet {
					tokDesc = i18n.T("已设置；保存在系统钥匙串中")
				}
				if !e.Mac {
					tokDesc = i18n.T("可选，保存在系统凭据管理器中")
					if info.TokenSet {
						tokDesc = i18n.T("已设置；保存在系统凭据管理器中")
					}
				}
				if e.Mobile { // the field's dots say that one is set
					tokDesc = i18n.T("可选，保存在本机的安全存储中")
				}
				e.Kit.Row(c, i18n.T("访问令牌"), tokDesc, func() {
					ui.Row(c.Key("fb-token-" + strconv.Itoa(f.tokenSession))).Gap(8).Wrap().AlignItems(ui.Center).Justify(ui.End).Children(func() {
						ph := i18n.T("输入令牌")
						if info.TokenSet {
							ph = "••••••••"
						}
						in := rowInput(c, "fb-token", &f.token, 160, "").Password().Placeholder(ph).Label(i18n.T("访问令牌"))
						save := func() {
							tok := f.token
							if strings.TrimSpace(tok) == "" {
								return
							}
							f.token = ""
							f.tokenSession++
							e.Run(func() error { return e.API.SetFeedbackToken(tok) }, i18n.T("令牌已保存"))
						}
						if in.Submitted() {
							save()
						}
						cardButton(c, i18n.T("保存"), strings.TrimSpace(f.token) == "", save)
						if info.TokenSet {
							cardButton(c, i18n.T("清除"), false, func() {
								e.Run(func() error { return e.API.SetFeedbackToken("") }, i18n.T("令牌已清除"))
							})
						}
					})
				})
				e.Kit.Row(c, i18n.T("出错时自动上报"), i18n.T("只发送错误摘要（时间、类别、脱敏后的消息与版本），不含诊断信息和日志"), func() {
					v := s.Feedback.AutoReport
					if flip(c, "fb-auto", i18n.T("出错时自动上报"), &v, p.saving || s.Feedback.Endpoint == "") {
						s.Feedback.AutoReport = v
						p.save(s, "", nil)
					}
				})
			})
		},
		func() {
			env.SubmitButton(c, env.Btn{Kind: env.Primary, Label: i18n.T("完成"), OnClick: func() {
				if f.endpoint.take() {
					saveEndpoint()
				}
				f.open = false
			}})
		})
}
