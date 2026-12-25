package view

import (
	"log"

	"github.com/egoist/mygo"

	"lanflow/internal/model"
	"lanflow/internal/view/applogo"
	"lanflow/internal/view/env"
)

// ApplyTheme applies what the user chose of the look in 设置 › 主题配置, but
// for the icon the system shows, which needs the window (Shell.Attach).
func ApplyTheme(t model.Theme) {
	env.SetAccent(t.Accent)
	env.SetText(env.TextChoice{Scale: t.TextScale, Font: t.Font})
	applogo.Set(t.Logo)
}

// showLogo has the system show the look of the icon chosen: in the Dock, or in
// the taskbar and the window's title bar.
func (s *Shell) showLogo() {
	if s.opts.Mobile || s.win == nil {
		return
	}
	png := applogo.System(applogo.Chosen())
	var err error
	if s.opts.Mac {
		err = mygo.App.Dock.SetIcon(png)
	} else {
		err = s.win.SetIcon(png)
	}
	if err != nil {
		log.Printf("lanflow: the app's icon: %v", err)
	}
}
