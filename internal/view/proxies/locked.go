package proxies

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Manual nodes whose password cannot be read (API.Unreadable): each says so
// under its name, with a button in place of the delay it cannot have.

// lockedText is what a node says for its protocol then.
func lockedText(c *ui.Context) ui.Element {
	return env.OneLine(c, env.Text(c, env.TextCaption, i18n.T("密码读不到"))).TextColor(env.Tokens(c).BadText).
		Shrink(1).MinWidth(0).IgnoreInput(true)
}

// lockedAct is the button of the manual node id: it has the keychain asked
// about, or once the key is lost opens the node for its password to be entered.
func (p *Page) lockedAct(id string) (label string, act func()) {
	if p.unreadable.ToEnter() {
		return i18n.T("重新填写"), func() { p.editManualNode(id) }
	}
	return p.e.UnlockLabel(), p.e.UnlockKeychain
}

// lockedButton is lockedAct on a node's card or row, sized as delayButton.
func (p *Page) lockedButton(c *ui.Context, it nodeItem, padX, padY float32) {
	label, act := p.lockedAct(it.locked)
	k := env.Tokens(c)
	b := ui.ButtonBase(c.Key("locked")).Label(label).Description(it.name).Padding(padY, padX).Margin(-padY, -padX).
		AlignItems(ui.Center).Justify(ui.End).Shrink(0).Radius(env.RadiusFull).Cursor(ui.CursorPointer).OnClick(act)
	if env.FormOf(c) != env.FormDesktop {
		b.MinHeight(env.TouchSize)
	}
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() { env.Text(c, env.TextCaption, label).TextColor(k.AccentText).SingleLine() })
}

// editManualNode opens the editor of the stored node id, once its password can
// be read.
func (p *Page) editManualNode(id string) {
	edit := func() {
		for _, n := range p.e.API.ManualNodes() {
			if n.ID == id {
				p.openManualNode(n)
			}
		}
	}
	p.e.Reading("node:"+id, func(u model.Unreadable) bool { return u.NodeLocked(id) }, edit, edit)
}
