package settings

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// dialogSize returns the content size of a dialog whose body is one long
// text that takes the height left (覆写 YAML, 运行时配置): env.DialogWidth
// of baseW wide, prefH high on a window of the default height and taller
// on taller windows (never past the room ui.Modal allows), or all the
// room when full (env.ExpandButton toggles it). A fixed size left these a
// small box on a large window. On a phone the room is what the system's
// bars and the keyboard leave.
func dialogSize(c *ui.Context, baseW, prefH float32, full bool) (w, h float32) {
	const margin = 82 // ui.Modal's 20 to the window, the panel's 20 of padding and 1 of border, each side
	ww, wh := env.DialogArea(c)
	if ww <= 0 || wh <= 0 { // no window yet
		return baseW, prefH
	}
	roomW, roomH := max(ww-margin, 0), max(wh-margin, 0)
	if full {
		return roomW, roomH
	}
	return env.DialogWidth(c, baseW), min(max(prefH, prefH*wh/780), roomH)
}
