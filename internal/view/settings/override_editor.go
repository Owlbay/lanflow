package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

// overrideDialog is the state of 编辑覆写 (design §6.9): the editor of one
// override entry, keyed by its ID ("global" and a subscription's ID name the
// legacy entries, created when first saved). The entry is YAML, or a
// JavaScript script (model.OverrideJS) when 类型 says so.
type overrideDialog struct {
	// session numbers this opening of the editor: a job started from one
	// (预览差异, 保存) drops its result when another has opened since.
	session    int
	open       bool
	key, title string
	typ        string // model.OverrideYAML or model.OverrideJS
	state      *editor.State
	diff       *editor.DiffState
	showDiff   bool
	saving     bool
	previewing bool
	err        string
	saved      string // text as saved, to tell edits
	savedType  string // type as saved, to tell a switch of 类型
	// templated is true while the script template below is only the one
	// setOverrideType filled in, so switching back to YAML can take it away
	// again without touching text the user wrote.
	templated bool
}

// setOverrideType switches the dialog between a YAML override and a script:
// the editor's syntax, label and placeholder follow, an empty editor starts
// from the script template, and that template is taken away again when the
// user switches straight back to YAML (text the user wrote is kept).
func (d *overrideDialog) setOverrideType(typ string) {
	d.typ = typ
	buf := d.state.Buffer
	if typ == model.OverrideJS {
		buf.SetLanguage(nil) // plain text: no YAML keys inside a script
		if strings.TrimSpace(buf.String()) == "" {
			buf.Set(profile.ScriptTemplate)
			d.templated = true
		}
		d.state.Label = i18n.T("覆写脚本")
		d.state.Placeholder = i18n.T("// main(config, profileName) 返回修改后的配置")
		return
	}
	buf.SetLanguage(yaml)
	// 只收回“切换时自己填进去、并且没被改过”的模板：原本就长这样的 YAML 覆写不受影响。
	if d.templated {
		d.templated = false
		if strings.TrimSpace(buf.String()) == strings.TrimSpace(profile.ScriptTemplate) {
			buf.Set("")
		}
	}
	d.state.Label = i18n.T("覆写 YAML")
	d.state.Placeholder = i18n.T("# 例如 log-level: warning")
}

// openOverride opens the editor for key: an override ID, "global" (the
// global entry) or a subscription ID (its own entry).
func (p *Page) openOverride(key string) {
	e := p.e
	var text, typ string
	title := i18n.T("编辑覆写")
	found := false
	for _, o := range e.API.OverrideList() {
		if o.ID == key {
			text, typ, found = o.Text, o.Type, true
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
	if typ != model.OverrideJS {
		typ = model.OverrideYAML
	}
	buf := editor.NewBuffer(text)
	p.ov = overrideDialog{session: p.ov.session + 1, open: true, key: key, title: title, saved: text, savedType: typ,
		state: &editor.State{Buffer: buf, SoftWrap: true}}
	p.ov.setOverrideType(typ)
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

func (p *Page) overrideEditor(c *ui.Context, _ *ui.Theme) {
	d := &p.ov
	if !d.open {
		d.state, d.diff = nil, nil
		return
	}
	o := env.DialogOptions{Title: d.title, Width: env.DialogWideWidth, Expanded: &p.dlgFull,
		Unsaved: d.state.Buffer.String() != d.saved || d.typ != d.savedType,
		OK:      &env.Btn{Label: i18n.T("保存"), Busy: d.saving, Disabled: d.previewing, OnClick: p.saveOverride},
		Working: i18n.T("校验中…"), Err: d.err}
	body := func() { p.overrideFields(c, d) }
	if d.showDiff && d.diff != nil {
		o.Title, o.Layer, o.Back = i18n.T("预览差异"), 1, func() { d.showDiff = false }
		body = func() {
			d.diff.Theme = env.CodeTheme(c)
			codeBox(c, codeHeight(c, 350, 180, p.dlgFull), func() { editor.DiffView(c, d.diff).Grow(1).Basis(0).MinHeight(0).FillWidth() })
		}
	}
	env.Dialog(c.Key("ov-"+d.key), &d.open, o, body, nil)
}

// overrideFields are 编辑覆写: the type, the editor, and 预览差异, whose result
// is the dialog's next layer.
func (p *Page) overrideFields(c *ui.Context, d *overrideDialog) {
	k := env.Tokens(c)
	ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		types := []string{model.OverrideYAML, model.OverrideJS}
		idx := 0
		if d.typ == model.OverrideJS {
			idx = 1
		}
		env.Segment(c.Key("ov-type"), []string{"YAML", i18n.T("JavaScript")}, idx, func(i int) { d.setOverrideType(types[i]) }).
			Label(i18n.T("覆写类型")).Disabled(d.saving)
		ui.Spacer(c)
		if d.typ == model.OverrideJS {
			return
		}
		size, _ := env.TextStyle(c, env.TextCaption)
		ui.RichText(c,
			ui.Span{Text: "key", Font: "monospace", Size: size},
			ui.Span{Text: i18n.T(" 整体替换 · "), Color: k.Muted, Size: size},
			ui.Span{Text: "+key", Font: "monospace", Size: size},
			ui.Span{Text: i18n.T(" 插到前面 · "), Color: k.Muted, Size: size},
			ui.Span{Text: "key+", Font: "monospace", Size: size},
			ui.Span{Text: i18n.T(" 追加到后面"), Color: k.Muted, Size: size},
		).Shrink(1)
	})
	rest := float32(290) // the title, the type, 预览差异 and the buttons
	if env.FormOf(c) != env.FormDesktop {
		rest = 350
	}
	d.state.ReadOnly, d.state.Theme = d.saving, env.CodeTheme(c)
	codeBox(c, codeHeight(c, 350, rest, p.dlgFull), func() { editor.View(c, d.state).Grow(1).Basis(0).MinHeight(0).FillWidth() })
	env.RowGroup(c, func() {
		env.RowAction(c, env.Btn{Label: i18n.T("预览差异"), Busy: d.previewing, OnClick: p.previewOverride})
	})
}

// codeBox is the frame around an editor h high, which paints its background
// over a border of its own.
func codeBox(c *ui.Context, h float32, editor func()) {
	env.Frame(c, ui.Column(c)).Height(h).Shrink(0).FillWidth().Clip().Children(editor)
}

func (p *Page) previewOverride() {
	e := p.e
	d := &p.ov
	if d.previewing {
		return
	}
	key, typ, text, session := d.key, d.typ, d.state.Buffer.String(), d.session
	d.previewing, d.err = true, ""
	var diff *editor.DiffState
	e.Then(func() error {
		lines, err := e.API.PreviewOverride(key, typ, text)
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
	key, typ, text, session := d.key, d.typ, d.state.Buffer.String(), d.session
	d.err = ""
	e.FlushUndo()
	done := p.sayAway(i18n.T("覆写已保存，配置已重新加载"))
	e.WithKey(env.KeyWork{Name: "override:" + strconv.Itoa(session), Do: func() error { return e.API.SaveOverride(key, typ, text) }, Busy: func(on bool) {
		if d.session == session {
			d.saving = on
		}
	}, Done: func(err error) {
		// The editor stays open while saving; the session is compared all
		// the same (a navigation arg can open another override).
		same := d.session == session
		switch {
		case err == nil:
			if same {
				d.saved, d.savedType, d.open, d.state = "", "", false, nil
			}
			done()
		case same:
			d.err = err.Error() // shown inline; the current config is unchanged
		default:
			e.Failed(i18n.T("覆写的修改没有生效"), err)
		}
	}})
}
