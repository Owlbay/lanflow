package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// 下载镜像 (Settings.DownloadMirror), in 设置 › 内核: a select of the
// preset GitHub mirrors (app.MirrorPresets) with a custom entry, and
// 「测速」, which HEAD-requests a GitHub link through every preset. The
// mirror applies to the core download and to the geo database links the
// core is given; the stored links are not rewritten.

const (
	mirrorDirect = "直连 GitHub"
	mirrorCustom = "自定义…"
)

// mirrorErrorW is the most a reason takes beside the row's label on a tablet.
const mirrorErrorW = 220

func mirrorLabel(m string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(m, "https://"), "http://"), "/")
}

// The notes of 下载镜像.
func mirrorNote() string {
	return i18n.T("镜像站由第三方运营，Lanflow 不对其内容负责；无法直连 GitHub 时再使用")
}

func mirrorUse() string {
	return i18n.T("用于下载内核和地理数据库；后者在下次重新加载配置时生效")
}

func (p *Page) mirrorSection(c *ui.Context, s model.Settings) {
	e := p.e
	opts := []string{i18n.T(mirrorDirect)}
	for _, m := range app.MirrorPresets {
		opts = append(opts, mirrorLabel(m))
	}
	opts = append(opts, i18n.T(mirrorCustom))
	cur := opts[0]
	custom := s.DownloadMirror != "" || p.f2.mirrorCustomMode
	for i, m := range app.MirrorPresets {
		if m == s.DownloadMirror {
			cur, custom = opts[i+1], false
		}
	}
	if custom {
		cur = opts[len(opts)-1]
	}
	e.Kit.Section(c, i18n.T("下载镜像"), mirrorNote(), func() {
		wrapRow(c, i18n.T("GitHub 镜像"), mirrorUse(), func() {
			ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
				ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
					if custom {
						f := &p.f2.mirrorCustom
						if p.f2.mirrorErr == "" {
							f.show(s.DownloadMirror)
						}
						in := env.AddressKeys(rowInput(c, "mirror-custom", &f.text, 240, p.f2.mirrorErr)).Font("monospace").
							Placeholder("https://ghfast.top/").Label(i18n.T("镜像地址"))
						if in.Changed() {
							p.f2.mirrorErr = ""
						}
						if f.commit(in) {
							p.setMirror(s, f.text)
						}
					}
					selectOf(c, "mirror", i18n.T("GitHub 镜像"), cur, opts, func(v string) {
						switch v {
						case opts[0]:
							p.f2.mirrorCustomMode = false
							p.setMirror(s, "")
						case opts[len(opts)-1]:
							// Shows the field; nothing is saved until a URL is committed.
							p.f2.mirrorCustomMode = true
							p.f2.mirrorCustom.text, p.f2.mirrorCustom.editing = "", true
						default:
							p.f2.mirrorCustomMode = false
							for i, o := range opts {
								if o == v && i >= 1 && i-1 < len(app.MirrorPresets) {
									p.setMirror(s, app.MirrorPresets[i-1])
								}
							}
						}
					})
				})
				if p.f2.mirrorErr != "" {
					errorText(c, p.f2.mirrorErr).MaxWidth(360).TextAlign(ui.End)
				}
			})
		})
		e.Kit.Row(c, i18n.T("镜像测速"), i18n.T("会直连访问每个镜像站"), func() {
			ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
				k := env.Tokens(c)
				label := i18n.T("测速")
				if p.f2.mirrorTesting {
					label = i18n.T("测速中…")
				}
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: label, Disabled: p.f2.mirrorTesting, OnClick: p.testMirrors})
				for i, r := range p.f2.mirrorResults {
					ui.Row(c.Key("mirror-result-" + strconv.Itoa(i))).Gap(8).AlignItems(ui.Center).Children(func() {
						env.Text(c, env.TextCaption, mirrorLabel(r.URL)).TextColor(k.Muted)
						e.Kit.Delay(c, r.Ms, false)
						if r.Error != "" && r.Ms < 0 && !e.Mobile {
							env.OneLine(c, errorText(c, r.Error)).MaxWidth(120).Tooltip(r.Error)
						}
						if r.Ms > 0 && r.URL != s.DownloadMirror {
							env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("使用"), Disabled: p.saving,
								OnClick: func() { p.setMirror(s, r.URL) }})
						}
					})
					if r.Error != "" && r.Ms < 0 && e.Mobile {
						// Nothing hovers there: the reason is whole, under the name.
						errorText(c, r.Error).MaxWidth(mirrorErrorW).TextAlign(ui.End)
					}
				}
			})
		})
	})
}

// phoneMirror is 下载镜像 on a phone: the mirror as a value with its
// choices behind (自定义… pushes the address's editor), 测速 as a row and
// each result as a row whose tap uses it.
func (p *Page) phoneMirror(c *ui.Context, s model.Settings) {
	opts := []string{i18n.T(mirrorDirect)}
	for _, m := range app.MirrorPresets {
		opts = append(opts, mirrorLabel(m))
	}
	opts = append(opts, i18n.T(mirrorCustom))
	cur, custom := opts[0], s.DownloadMirror != ""
	for i, m := range app.MirrorPresets {
		if m == s.DownloadMirror {
			cur, custom = opts[i+1], false
		}
	}
	if custom {
		cur = opts[len(opts)-1]
	}
	editCustom := func() {
		p.pushEdit(i18n.T("镜像地址"), mirrorUse(), p.current().DownloadMirror, func(v string) error {
			if strings.TrimSpace(v) == "" {
				return nil // nothing typed: the mirror stays
			}
			p.setMirror(p.current(), v)
			return phoneErr(p.f2.mirrorErr)
		}, address, placeholderOpt("https://ghfast.top/"))
	}
	phoneBlock(c, i18n.T("下载镜像"), mirrorNote(), func() {
		p.selectRow(c, i18n.T("GitHub 镜像"), mirrorUse(), cur, opts, func(v string) {
			p.f2.mirrorErr = ""
			switch v {
			case opts[0]:
				p.setMirror(p.current(), "")
			case opts[len(opts)-1]:
				editCustom()
			default:
				for i, o := range opts {
					if o == v && i >= 1 && i-1 < len(app.MirrorPresets) {
						p.setMirror(p.current(), app.MirrorPresets[i-1])
					}
				}
			}
		})
		if custom && p.navRow(c, i18n.T("镜像地址"), "", mirrorLabel(s.DownloadMirror)) {
			editCustom()
		}
	})
	phoneBlock(c, "", i18n.T("会直连访问每个镜像站"), func() {
		label := i18n.T("镜像测速")
		if p.f2.mirrorTesting {
			label = i18n.T("测速中…")
		}
		if actionRow(c, label, false, p.f2.mirrorTesting).Clicked() {
			p.testMirrors()
		}
		for _, r := range p.f2.mirrorResults {
			r := r
			if phoneMirrorResult(c, p.e.Kit, r, r.URL == s.DownloadMirror) && r.Ms > 0 && r.URL != s.DownloadMirror && !p.saving {
				p.setMirror(p.current(), r.URL)
			}
		}
	})
}

// phoneMirrorResult is a mirror's test result: its name (the error under
// it), the delay and a check on the one in use. It reports a tap.
func phoneMirrorResult(c *ui.Context, kit env.Kit, r model.MirrorTest, inUse bool) bool {
	k, z := env.Tokens(c), env.Sizes(c)
	name := mirrorLabel(r.URL)
	row := ui.ButtonBase(c.Key("mirror-result:"+r.URL)).Row().MinHeight(z.SettingRow).Padding(8, 20).Gap(10).AlignItems(ui.Center).FillWidth().
		Label(name).Role(ui.RoleRadio).Checked(inUse).Disabled(r.Ms <= 0).Cursor(ui.CursorPointer)
	hoverGround(c, row, 0)
	why := ""
	if r.Ms < 0 {
		why = r.Error
	}
	// It cannot be chosen, but why is there to be read: only the name is faint.
	row.Description(why).DimDisabled(false)
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).Basis(0).MinWidth(0).Children(func() {
			title := env.Text(c, env.TextBodyStrong, name)
			if r.Ms <= 0 {
				title.TextColor(k.Muted)
			}
			if why != "" {
				errorText(c, why)
			}
		})
		kit.Delay(c, r.Ms, false)
		if inUse {
			ui.Box(c).TextColor(k.AccentText).Children(func() { kit.Icon(c, "check", z.Icon) })
		}
	})
	return row.Clicked()
}

// setMirror validates and saves a mirror prefix ("" = direct).
func (p *Page) setMirror(s model.Settings, m string) {
	m, err := app.NormalizeMirror(m)
	if err != nil {
		p.f2.mirrorErr = err.Error()
		return
	}
	p.f2.mirrorErr = ""
	if m == s.DownloadMirror {
		return
	}
	s.DownloadMirror = m
	p.save(s, "", nil)
}

// testMirrors runs the HEAD tests off the UI thread.
func (p *Page) testMirrors() {
	e := p.e
	p.f2.mirrorTesting = true
	away := p.away()
	var res []model.MirrorTest
	e.Then(func() error {
		res = e.API.TestMirrors()
		return nil
	}, func(error) {
		p.f2.mirrorResults, p.f2.mirrorTesting = res, false
		best := ""
		for _, r := range res {
			if r.Ms > 0 && (best == "" || r.Ms < bestMs(res, best)) {
				best = r.URL
			}
		}
		if best == "" {
			e.Note(env.Note{Level: env.Attention, Title: i18n.T("所有镜像站都无法访问")})
		} else if away() {
			e.Toast(i18n.Tf("最快的镜像：%s", mirrorLabel(best)), false)
		}
	})
}

func bestMs(res []model.MirrorTest, u string) int {
	for _, r := range res {
		if r.URL == u {
			return r.Ms
		}
	}
	return 0
}
