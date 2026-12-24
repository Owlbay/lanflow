package env

import "github.com/egoist/mygo/ui"

// Facts is a muted line of facts, as 「6 个节点 · 14 个代理组 · 已用 12 / 100 GB」.
// Where they do not all fit, a fact goes to the next line whole: half a number
// or half a date says nothing.
func Facts(c *ui.Context, facts ...string) ui.Element {
	const sep = " · "
	size, weight := TextStyle(c, TextCaption)
	width := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight, Features: "tnum"})
		return w
	}
	box := ui.Column(c).MinWidth(0)
	room := box.Bounds().W // of the last frame
	if room == 0 {
		c.Invalidate()
	}
	var lines []string
	for _, f := range facts {
		if n := len(lines); f == "" {
			continue
		} else if n > 0 && (room == 0 || width(lines[n-1]+sep+f) <= room) {
			lines[n-1] += sep + f
		} else {
			lines = append(lines, f)
		}
	}
	return box.Children(func() {
		for _, l := range lines {
			OneLine(c, Num(c, TextCaption, l)).TextColor(Tokens(c).Muted).Tooltip(l)
		}
	})
}
