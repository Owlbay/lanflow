package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// overrideDialog is the state of 编辑覆写 (design §6.9): the YAML editor of
// one override entry, keyed by its ID ("global" and a subscription's ID
// name the legacy entries, created when first saved).
type overrideDialog struct {
	// session numbers this opening of the editor: a job started from one
	// (预览差异, 保存) drops its result when another has opened since.
	session    int
	open       bool
	key, title string
	state      *editor.State
	diff       *editor.DiffState
	showDiff   bool
	saving     bool
	previewing bool
	err        string
	saved      string // text as saved, to tell edits
}

// openOverride opens the editor for key: an override ID, "global" (the
// global entry) or a subscription ID (its own entry).
func (p *Page) openOverride(key string) {
	e := p.e
	var text string
	title := i18n.T("编辑覆写")
	found := false
	for _, o := range e.API.OverrideList() {
		if o.ID == key {
			text, found = o.Text, true
			if key != "global" {
				title = i18n.Tf("编辑覆写 · %s", o.Name)
			}
		}
	}
	if key == "global" {
		title = i18n.T("编辑全局覆写")
	} else if !found {
		for _, s := range e.API.Subscriptions() {
			if s.ID == key {
				title = i18n.Tf("编辑覆写 · %s", s.Name)
			}
		}
	}
	buf := editor.NewBuffer(text)
	buf.SetLanguage(yaml)
	p.ov = overrideDialog{session: p.ov.session + 1, open: true, key: key, title: title, saved: text,
		state: &editor.State{Buffer: buf, SoftWrap: true, Label: i18n.T("覆写 YAML"), Placeholder: i18n.T("# 在这里写 YAML 覆写，例如\n# log-level: warning\n# +rules:\n#   - DOMAIN-SUFFIX,example.com,DIRECT")}}
}

// OverrideText returns the editor's current text (for tests).
func (p *Page) OverrideText() string {
	if p.ov.state == nil {
		return ""
	}
	return p.ov.state.Buffer.String()
}

// SetOverrideText replaces the editor's text (for tests).
func (p *Page) SetOverrideText(s string) {
	if p.ov.state != nil {
		p.ov.state.Buffer.Set(s)
	}
}

func (p *Page) overrideEditor(c *ui.Context, t *ui.Theme) {
	d := &p.ov
	if !d.open {
		return
	}
	modified := d.state.Buffer.String() != d.saved
	dlg := ui.Modal(c, &d.open, func() {
		w, h := dialogSize(c, 580, 460, p.dlgFull)
		ui.Column(c.Key("ov-" + d.key)).Width(w).Height(h).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, d.title).FontSize(15).Bold().SingleLine().Shrink(1)
				ui.Spacer(c)
				env.ExpandButton(c, &p.dlgFull)
			})
			ui.RichText(c,
				ui.Span{Text: "key", Font: "monospace", Size: 12},
				ui.Span{Text: i18n.T(" 整体替换 · "), Color: t.TextMuted, Size: 12},
				ui.Span{Text: "+key", Font: "monospace", Size: 12},
				ui.Span{Text: i18n.T(" 插到前面 · "), Color: t.TextMuted, Size: 12},
				ui.Span{Text: "key+", Font: "monospace", Size: 12},
				ui.Span{Text: i18n.T(" 追加到后面"), Color: t.TextMuted, Size: 12},
			)
			if d.showDiff && d.diff != nil {
				editor.DiffView(c, d.diff).Grow(1).Basis(0).MinHeight(120).FillWidth().Radius(6).Border(1, t.Border)
			} else {
				d.state.ReadOnly = d.saving
				editor.View(c, d.state).Grow(1).Basis(0).MinHeight(120).FillWidth().Radius(6).Border(1, t.Border)
			}
			if d.err != "" {
				// a long validation error scrolls instead of pushing the
				// buttons out of the fixed-height dialog
				ui.Scroll(c.Key("ov-err")).MaxHeight(120).Shrink(0).Children(func() {
					ui.Text(c, d.err).FontSize(12).TextColor(t.Danger).Selectable()
				})
			}
			ui.Row(c).Gap(8).Children(func() {
				switch {
				case d.showDiff:
					if ui.Button(c, i18n.T("返回编辑")).Clicked() {
						d.showDiff = false
					}
				case d.previewing:
					ui.Row(c).Gap(6).Children(func() {
						ui.Spinner(c)
						ui.Text(c, i18n.T("生成差异…")).TextColor(t.TextMuted)
					})
				default:
					ui.Button(c, i18n.T("预览差异")).Disabled(d.saving).OnClick(p.previewOverride)
				}
				ui.Spacer(c)
				ui.Button(c, i18n.T("取消")).Disabled(d.saving).OnClick(func() { p.closeOverride(modified) })
				label := i18n.T("保存")
				if d.saving {
					label = i18n.T("校验中…")
				}
				ui.PrimaryButton(c, label).Disabled(d.saving || d.previewing).OnClick(p.saveOverride)
			})
		})
	})
	if dlg.Dismissed() && (modified || d.saving) {
		d.open = true
		if !d.saving {
			p.closeOverride(true)
		}
	}
}

func (p *Page) closeOverride(modified bool) {
	if !modified {
		p.ov.open = false
		p.ov.state, p.ov.diff, p.ov.saved = nil, nil, ""
		return
	}
	p.e.Confirm(i18n.T("放弃修改？"), i18n.T("覆写内容已修改但尚未保存。"), i18n.T("放弃"), true, func() {
		p.ov.open = false
		p.ov.state, p.ov.diff, p.ov.saved = nil, nil, ""
	})
}

func (p *Page) previewOverride() {
	e := p.e
	d := &p.ov
	if d.previewing {
		return
	}
	key, text, session := d.key, d.state.Buffer.String(), d.session
	d.previewing, d.err = true, ""
	var diff *editor.DiffState
	e.Then(func() error {
		lines, err := e.API.PreviewOverride(key, text)
		if err == nil {
			diff = diffOf(lines)
		}
		return err
	}, func(err error) {
		// 取消 works while the preview runs: the editor may have closed,
		// or show another override by now. p.ov is that one's state.
		if d.session != session || !d.open {
			return
		}
		d.previewing = false
		if err != nil {
			d.err = err.Error()
			return
		}
		d.diff, d.showDiff = diff, true
	})
}

// diffOf turns preview lines into a unified diff view: the old text is
// the lines kept and removed, the new text the lines kept and added.
func diffOf(lines []model.DiffLine) *editor.DiffState {
	var oldText, newText strings.Builder
	for _, l := range lines {
		switch l.Op {
		case '+':
			newText.WriteString(l.Text + "\n")
		case '-':
			oldText.WriteString(l.Text + "\n")
		default:
			oldText.WriteString(l.Text + "\n")
			newText.WriteString(l.Text + "\n")
		}
	}
	o, n := editor.NewBuffer(oldText.String()), editor.NewBuffer(newText.String())
	o.SetLanguage(yaml)
	n.SetLanguage(yaml)
	return &editor.DiffState{Old: o, New: n, Layout: editor.DiffUnified, ExpandUnchanged: true, Wrap: true, Indicators: editor.DiffClassic}
}

func (p *Page) saveOverride() {
	e := p.e
	d := &p.ov
	if d.saving {
		return
	}
	key, text, session := d.key, d.state.Buffer.String(), d.session
	d.saving, d.err = true, ""
	e.Then(func() error { return e.API.SaveOverride(key, text) }, func(err error) {
		// The editor stays open while saving; the session is compared all
		// the same (a navigation arg can open another override).
		same := d.session == session
		if same {
			d.saving = false
		}
		switch {
		case err == nil:
			if same {
				d.saved, d.open, d.state = "", false, nil
			}
			e.Toast(i18n.T("覆写已保存，配置已重新加载"), false)
		case same:
			d.err = err.Error() // shown inline; the current config is unchanged
		default:
			e.Toast(err.Error(), true)
		}
	})
}
