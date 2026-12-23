package stats

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// PhoneActions are the top bar's on a phone: the export menu and ⋯.
func (p *Page) PhoneActions(c *ui.Context) {
	e := p.e
	exp := env.IconButton(c, e.Kit, "upload", i18n.T("导出…")).Disabled(!hasData(p.loadStats()))
	env.Menu(c, exp, p.exportMenu, env.MenuOptions{End: true})
	env.Menu(c, env.IconButton(c, e.Kit, "more", i18n.T("更多")), p.moreMenu, env.MenuOptions{End: true})
}
