// Package trayart draws the menu bar / notification area icon and
// composes the text beside it (docs/design.md §7), for the tray and the
// settings preview.
package trayart

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// State is one of the four icon states (docs/design.md §7).
type State int

const (
	Off   State = iota // core stopped: faint
	On                 // running, system proxy on: solid
	Half               // running, system proxy off: translucent
	Error              // error: with a red badge
)

// The menu bar / notification area icon (docs/design.md §7): the Lanflow
// mark, three flat waves. The state shows in which of them are solid: all three
// when traffic is taken over (system proxy or TUN), the middle one when only
// the core runs, none when it is stopped. A dot in the top right corner marks
// HTTPS decryption, a red one an error; the top wave is cut short of it. A ring
// in the bottom left corner says that an agent waits for the user's answer
// (specs/notifications §10), beside whatever else shows. On macOS a small
// traffic graph may follow the mark.

// Look is everything the icon shows.
type Look struct {
	State      State
	TUN        bool      // TUN mode active: drawn in a distinct colour
	Capture    bool      // HTTPS decryption on
	Ask        bool      // an agent waits for the user's answer
	Graph      []float64 // nil = no graph; else bar heights 0..1, oldest first
	SpeedLines [2]string // optional 2-line stacked speed (macOS compact bar: [0]=up, [1]=down)
}

func (l Look) hasSpeed() bool {
	return l.SpeedLines[0] != "" || l.SpeedLines[1] != ""
}

func (l Look) Key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%v|%v|%v|%v|%s|%s|", l.State, l.TUN, l.Capture, l.Ask, l.Graph != nil, l.SpeedLines[0], l.SpeedLines[1])
	for _, v := range l.Graph {
		fmt.Fprintf(&b, "%.2f,", v)
	}
	return b.String()
}

// Ink is the icon's colour scheme (docs/design.md §3.7, §7): macOS
// uses template icons (black with alpha, the bar tints them), except for
// the error badge and TUN's distinct colour; Windows draws in colour: Lanflow's
// blue when running, green when TUN is active, grey when stopped.
type Ink struct {
	Windows bool
	Dark    bool // the bar is dark
}

const (
	waveWidth = 1.4
	// The opacity of what is not solid, by the bar: white shows fainter on a
	// dark bar than black does on a light one.
	faintLight = 0.34
	faintDark  = 0.38
	GraphBars  = 8
	// graphLevels is how many heights above zero a bar of the graph takes.
	graphLevels = 10
	graphW      = 18.0 // the graph's width in points, after a 2.5-point gap
	// speedW is the 2-line stacked speed block width in points (at 2× = 100px):
	// wide enough for "999.9 KB/s" while keeping a tight, balanced gap beside
	// the mark and neighboring macOS menu bar icons.
	speedW = 50.0
)

func iconWidth(l Look) float64 {
	w := 18.0
	if l.Graph != nil {
		w += 3 + graphW
	}
	return w
}

// The waves, drawn in the 18pt frame; waveTopCut is the top one with a dot
// beside it.
const (
	waveTop    = "M3.4 6c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0"
	waveTopCut = "M3.4 6c1.9-1.5 3.7-1.5 5.6 0"
	waveMid    = "M3.4 9.2c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0"
	waveBottom = "M3.4 12.4c1.9-1.5 3.7-1.5 5.6 0s3.7 1.5 5.6 0"
)

func faintOpacity(dark bool) float64 {
	if dark {
		return faintDark
	}
	return faintLight
}

// waveOpacity is the opacity of the top, middle and bottom wave.
func waveOpacity(state State, faint float64) [3]float64 {
	switch state {
	case On:
		return [3]float64{1, 1, 1}
	case Half:
		return [3]float64{faint, 1, faint}
	default: // off, error
		return [3]float64{faint, faint, faint}
	}
}

// SVG is the icon (mark and optional traffic graph) as SVG in points (18 tall),
// for a bar as dark as ink says; its colours are Render's.
func SVG(l Look, ink Ink) string {
	faint := faintOpacity(ink.Dark)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g 18" fill="currentColor"><g fill="none" stroke="currentColor" stroke-width="%g" stroke-linecap="round">`, iconWidth(l), waveWidth)
	top := waveTop
	if l.Capture || l.State == Error {
		top = waveTopCut
	}
	opacity := waveOpacity(l.State, faint)
	for i, d := range []string{top, waveMid, waveBottom} {
		fmt.Fprintf(&b, `<path d="%s" stroke-opacity="%.2f"/>`, d, opacity[i])
	}
	b.WriteString(`</g>`)
	switch {
	case l.State == Error:
		b.WriteString(`<circle cx="14" cy="4.6" r="2.4" fill="#FF3B30"/>`)
	case l.Capture:
		b.WriteString(`<circle cx="14" cy="4.6" r="2.1"/>`)
	}
	if l.Ask {
		b.WriteString(`<circle cx="3" cy="16" r="1.3" fill="none" stroke="currentColor" stroke-width="1.1"/>`)
	}
	if l.Graph != nil {
		// bars on a faint baseline, bottom-aligned with the mark
		x0, base, h := 21.0, 15.5, 12.0
		step := graphW / GraphBars
		bw := step * 0.62
		fmt.Fprintf(&b, `<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="currentColor" stroke-width="1" stroke-linecap="round" stroke-opacity="0.3"/>`, x0, base+0.6, x0+graphW-(step-bw), base+0.6)
		alpha := 1.0
		if l.State != On && l.State != Half {
			alpha = faint
		}
		for i, v := range l.Graph {
			if v <= 0 {
				continue
			}
			bh := math.Max(1, math.Min(1, v)*h)
			fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="0.5" fill="currentColor" fill-opacity="%.2f"/>`,
				x0+float64(i)*step, base-bh, bw, bh, alpha)
		}
	}
	b.WriteString(`</svg>`)
	return b.String()
}

type baseIconKey struct {
	state   State
	tun     bool
	capture bool
	ask     bool
	dark    bool // sets the opacity of the faint waves
	col     color.NRGBA
}

var (
	baseIconMu    sync.Mutex
	baseIconCache = map[baseIconKey]*image.RGBA{}
	fastPNGEnc    = png.Encoder{CompressionLevel: png.BestSpeed}
)

// CompactRate formats a rate for the 2-line stacked menu bar icon, matching
// Clash Party's calcTraffic format: "0.00 B/s", "512.0 B/s", "9.75 KB/s",
// "12.34 KB/s", "100.5 KB/s", "1.32 MB/s".
func CompactRate(b int64) string {
	if b < 0 {
		b = 0
	}
	v := float64(b)
	switch {
	case b < 1024:
		return formatTrayNum(v) + " B/s"
	case b < 1<<20:
		return formatTrayNum(v/1024) + " KB/s"
	case b < 1<<30:
		return formatTrayNum(v/(1<<20)) + " MB/s"
	default:
		return formatTrayNum(v/(1<<30)) + " GB/s"
	}
}

func formatTrayNum(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	if len(s) <= 5 {
		return s
	}
	if len(s) == 6 {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.0f", math.Round(v))
}

// tunColor returns the distinct icon colour used when TUN mode is active,
// tuned for contrast against light and dark taskbars / menu bars.
func tunColor(dark bool) color.NRGBA {
	if dark {
		return color.NRGBA{52, 211, 126, 255} // bright emerald on dark bar
	}
	return color.NRGBA{0x1C, 0x7A, 0x3E, 255} // #1C7A3E
}

// runColor is the icon's colour on the Windows taskbar while the core runs:
// Lanflow's blue, not the system accent, which can be the taskbar's own colour.
func runColor(dark bool) color.NRGBA {
	if dark {
		return color.NRGBA{0x5B, 0x8C, 0xFF, 255} // #5B8CFF
	}
	return color.NRGBA{0x2B, 0x66, 0xF0, 255} // #2B66F0
}

// plainColor is the ink of an icon without a colour of its own.
func plainColor(dark bool) color.NRGBA {
	if dark {
		return color.NRGBA{255, 255, 255, 255}
	}
	return color.NRGBA{0, 0, 0, 255}
}

// Render draws the icon at 2× (36 pixels tall) as an image.Image without PNG encoding.
func Render(l Look, ink Ink) image.Image {
	var col color.NRGBA
	if l.TUN && l.State == On {
		col = tunColor(ink.Dark)
	} else if ink.Windows {
		grey := color.NRGBA{110, 110, 110, 255}
		if ink.Dark {
			grey = color.NRGBA{160, 160, 160, 255}
		}
		col = grey
		if l.State == On || l.State == Half {
			col = runColor(ink.Dark)
		}
	} else {
		col = plainColor(ink.Dark)
	}

	iconPx := int(math.Round(iconWidth(l) * 2))
	var img *image.RGBA
	if l.Graph == nil {
		bk := baseIconKey{state: l.State, tun: l.TUN, capture: l.Capture, ask: l.Ask, dark: ink.Dark, col: col}
		baseIconMu.Lock()
		img = baseIconCache[bk]
		baseIconMu.Unlock()
		if img == nil {
			s := ui.MustParseSVG([]byte(SVG(l, ink)))
			img = s.Image(iconPx, 36, col)
			baseIconMu.Lock()
			if len(baseIconCache) > 32 {
				clear(baseIconCache)
			}
			baseIconCache[bk] = img
			baseIconMu.Unlock()
		}
	} else {
		s := ui.MustParseSVG([]byte(SVG(l, ink)))
		img = s.Image(iconPx, 36, col)
	}

	if !l.hasSpeed() {
		return img
	}
	// Trim 1pt (2px) of internal left inset from the 18pt frame so
	// the combined status item aligns cleanly with neighboring macOS menu
	// bar icons without double left padding.
	const trimLeft = 2
	effIconPx := iconPx - trimLeft
	speedPx := int(math.Round(speedW * 2))
	totalW := effIconPx + speedPx
	dst := image.NewNRGBA(image.Rect(0, 0, totalW, 36))
	draw.Draw(dst, image.Rect(0, 0, effIconPx, 36), img, image.Point{X: trimLeft, Y: 0}, draw.Src)
	drawSpeedLines(dst, effIconPx, speedPx, l.SpeedLines, plainColor(ink.Dark)) // text beside the mark: never TUN's green
	return dst
}

// PNG renders the icon at 2× (36 pixels tall), optionally followed by two
// stacked lines of native-font speed text (matching Clash Party on macOS).
func PNG(l Look, ink Ink) []byte {
	var buf bytes.Buffer
	_ = fastPNGEnc.Encode(&buf, Render(l, ink))
	return buf.Bytes()
}

// StatusDotPNG renders a 32×32 PNG status indicator for the tray menu
// "status" row, in the text colors of k, the menu's, which show on it at 3:1 and
// more.
func StatusDotPNG(state model.CoreState, k *env.TokenSet) []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const (
		cx     = 15.5
		cy     = 15.5
		outerR = 6.5
		innerR = 4.0
	)
	tone := k.Muted
	hollow := false
	switch state {
	case model.CoreRunning:
		tone = k.OkText
	case model.CoreStarting:
		tone = k.WarnText
	case model.CoreError, model.CoreMissing:
		tone = k.BadText
	default:
		hollow = true
	}
	col := color.NRGBA{tone.R, tone.G, tone.B, 255}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			d := math.Hypot(float64(x)-cx, float64(y)-cy)
			cov := math.Max(0, math.Min(1, outerR+0.5-d))
			if hollow && cov > 0 {
				hole := math.Max(0, math.Min(1, innerR+0.5-d))
				cov = math.Max(0, cov-hole)
			}
			if cov <= 0 {
				continue
			}
			c := col
			c.A = uint8(math.Round(float64(col.A) * cov))
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// Graph turns the traffic history (bytes/s, oldest first) into bar
// heights: the last GraphBars seconds of up + down, square-root scaled
// against the window's peak (at least 32 KiB/s, so idle noise stays low).
func Graph(up, down []int64) []float64 {
	n := max(len(up), len(down))
	out := make([]float64, GraphBars)
	var peak float64 = 32 << 10
	vals := make([]float64, GraphBars)
	for i := 0; i < GraphBars; i++ {
		j := n - GraphBars + i
		if j < 0 {
			continue
		}
		var v int64
		if j < len(up) {
			v += up[j]
		}
		if j < len(down) {
			v += down[j]
		}
		vals[i] = float64(max(v, 0))
		peak = math.Max(peak, vals[i])
	}
	for i, v := range vals {
		// A few levels only: every different graph is an SVG rasterized
		// and a PNG encoded for the menu bar, once a second while there
		// is traffic. A bar is some 14 points high at most; ten steps
		// are as fine as it shows.
		out[i] = math.Round(math.Sqrt(v/peak)*graphLevels) / graphLevels
	}
	return out
}

// StateOf is the icon state of a status: on when traffic is taken over
// by the system proxy or TUN.
func StateOf(st model.Status) State {
	switch {
	case st.Core == model.CoreError || st.Core == model.CoreMissing:
		return Error
	case st.Core == model.CoreRunning && (st.SystemProxy || st.TUN):
		return On
	case st.Core == model.CoreRunning || st.Core == model.CoreStarting:
		return Half
	}
	return Off
}

// SpeedLinesFor returns the 2-line stacked speed for the macOS menu bar
// icon when both directions are enabled and the core is running.
func SpeedLinesFor(st model.Status, set model.Settings) [2]string {
	if st.Core != model.CoreRunning || set.HideTraySpeed {
		return [2]string{}
	}
	if set.TraySpeed == model.TraySpeedOff || set.TraySpeed == model.TraySpeedDown {
		return [2]string{}
	}
	return [2]string{CompactRate(st.Up), CompactRate(st.Down)}
}

// Title is the text beside the macOS icon, from the settings: mode
// (when not rule), current node, speed, in that order.
func Title(st model.Status, node string, set model.Settings) string {
	return TitleForBar(st, node, set, false)
}

// TitleForBar is Title with stackedSpeed=true when both-direction speed is
// already rendered in two stacked lines inside the tray icon PNG.
func TitleForBar(st model.Status, node string, set model.Settings, stackedSpeed bool) string {
	if st.Core != model.CoreRunning {
		return ""
	}
	var parts []string
	if set.TrayMode && st.Mode != "" && st.Mode != model.ModeRule {
		parts = append(parts, env.ModeName(st.Mode))
	}
	if set.TrayNode && node != "" {
		parts = append(parts, env.CutMiddle(env.Shown(strings.TrimSpace(node)), func(s string) bool { return utf8.RuneCountInString(s) <= 12 }))
	}
	switch set.TraySpeed {
	case model.TraySpeedOff:
	case model.TraySpeedDown:
		parts = append(parts, "↓"+Rate(st.Down)) // padded: the width stays put
	default:
		if !set.HideTraySpeed && !stackedSpeed {
			parts = append(parts, Speed(st.Up, st.Down))
		}
	}
	return strings.Join(parts, "  ")
}

// Speed formats both directions compactly for the menu bar: "↓1.2M ↑ 12K".
// Values are padded with figure spaces so the title keeps its width.
func Speed(up, down int64) string {
	return "↓" + Rate(down) + " ↑" + Rate(up)
}

// Rate is a 4-character rate: "  0B", "512B", "1.5K", " 12K", "999K", "1.2M", " 45M", "1.0G".
func Rate(b int64) string {
	if b < 0 {
		b = 0
	}
	var s string
	switch {
	case b < 1000:
		s = fmt.Sprintf("%dB", b)
	case b < 1<<20:
		s = unit(float64(b)/1024, "K")
	case b < 1<<30:
		s = unit(float64(b)/(1<<20), "M")
	default:
		s = unit(float64(b)/(1<<30), "G")
	}
	for n := len([]rune(s)); n < 4; n++ {
		s = " " + s
	}
	return s
}

func unit(v float64, unit string) string {
	if v < 9.95 {
		return fmt.Sprintf("%.1f%s", v, unit)
	}
	if v > 999 {
		v = 999
	}
	return fmt.Sprintf("%.0f%s", v, unit)
}
