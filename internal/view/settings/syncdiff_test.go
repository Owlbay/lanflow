package settings

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// eachLook runs f under each appearance, with and without increased contrast.
func eachLook(f func(o ui.TesterOptions)) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			f(ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{HighContrast: high, ReduceMotion: true}})
		}
	}
}

// colorsIn counts the pixels of each color in r.
func colorsIn(tt *ui.Tester, r ui.Rect) map[ui.Color]int {
	n, img := map[ui.Color]int{}, tt.Image()
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			px := img.RGBAAt(x, y)
			n[ui.Color{R: px.R, G: px.G, B: px.B, A: px.A}]++
		}
	}
	return n
}

// TestSyncDiffCode: the lines a sync would change are in the colors of code,
// on its ground, with an Edge around them.
func TestSyncDiffCode(t *testing.T) {
	eachLook(func(o ui.TesterOptions) {
		var ground, added, deleted, edge ui.Color
		res := model.ConfigApplyResult{Diff: []model.DiffLine{{Op: '+', Text: "████"}, {Op: '-', Text: "████"}}}
		tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			code := env.CodeTheme(c)
			ground, added, deleted, edge = code.Background, code.Added, code.Deleted, env.Edge(c)
			syncDiffBody(c, syncDiff{res: res})
		}), 400, 200, o)
		n := colorsIn(tt, ui.Rect{W: 400, H: 200})
		if n[ground] < 1000 || n[added] < 100 || n[deleted] < 100 {
			t.Errorf("%+v: %d pixels of the ground, %d of added, %d of deleted lines", o, n[ground], n[added], n[deleted])
		}
		if n[edge] < 300 { // its top, at least
			t.Errorf("%+v: %d pixels of the line around, %v", o, n[edge], edge)
		}
	})
}

// TestReleaseListEdge: the list of versions to install has an Edge around it.
func TestReleaseListEdge(t *testing.T) {
	eachLook(func(o ui.TesterOptions) {
		var edge ui.Color
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			// What Edge is in a dialog, which the list is in.
			k := env.Tokens(c)
			edge = k.FloatLine
			if k.OutlineWidth > 0 {
				edge = k.Outline
			}
			p.installDialog(c)
		}), 1000, 760, o)
		p.cores.installOpen = true
		p.loadReleases(model.CoreChannelStable, false)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		list := p.cores.releases[model.CoreChannelStable]
		if len(list) == 0 {
			t.Fatal("no versions")
		}
		// Left from the first version's name, over the list's side.
		r, ok := tt.Find(list[0].Version)
		if !ok {
			t.Fatalf("no %q: %q", list[0].Version, tt.Texts())
		}
		if n := colorsIn(tt, ui.Rect{X: r.X - 30, Y: r.Y + r.H/2, W: 30, H: 1}); n[edge] != 1 {
			t.Errorf("%+v: no line of %v beside the list: %v", o, edge, n)
		}
	})
}

// TestOverrideErrorColor: why an override cannot be saved is an alert in
// BadText under the editor.
func TestOverrideErrorColor(t *testing.T) {
	eachLook(func(o ui.TesterOptions) {
		var bad ui.Color
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := ui.NewTesterWith(envtest.Themed(env.FormDesktop, func(c *ui.Context) {
			bad = env.Tokens(c).BadText
			p.overrideEditor(c, c.Theme())
		}), 1000, 760, o)
		p.openOverride("global")
		tt.Frame()
		p.ov.err = strings.Repeat("█", 6)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find(p.ov.err)
		if !ok {
			t.Fatalf("no error: %q", tt.Texts())
		}
		if n := colorsIn(tt, r); n[bad] < 100 {
			t.Errorf("%+v: %d pixels of the error are %v", o, n[bad], bad)
		}
		alert := false
		for _, a := range tt.AccessAll() {
			alert = alert || a.Role == ui.RoleAlert
		}
		if !alert {
			t.Errorf("%+v: the error is no alert", o)
		}
	})
}
