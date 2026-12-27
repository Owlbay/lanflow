package env

import (
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// with is k, an appearance's grounds and fixed colors, with the accent's.
func (k TokenSet) with(a accentSet) TokenSet {
	k.Accent, k.OnAccent, k.AccentText, k.AccentSoft = a.Fill, a.OnFill, a.Text, a.Soft
	k.Ring, k.RingWidth, k.Focus = a.Fill, 2, a.Text
	k.Selection = a.Fill.Alpha(k.selected)
	return k
}

// palette is an accent's four token sets.
type palette struct {
	id                                       string
	light, dark, lightContrast, darkContrast TokenSet
}

func newPalette(a accent) *palette {
	p := &palette{id: a.ID, light: lightBase.with(a.Light), dark: darkBase.with(a.Dark)}
	p.lightContrast, p.darkContrast = p.light.contrast(false), p.dark.contrast(true)
	return p
}

func (p *palette) tokens(dark, contrast bool) *TokenSet {
	switch {
	case dark && contrast:
		return &p.darkContrast
	case dark:
		return &p.dark
	case contrast:
		return &p.lightContrast
	}
	return &p.light
}

// made reports whether themeFor made t with p.
func (p *palette) made(t *ui.Theme) bool {
	k := p.tokens(t.Dark, false)
	s := t.Selection
	return t.Focus == k.Focus && s.R == k.Accent.R && s.G == k.Accent.G && s.B == k.Accent.B
}

// paletteTable is every accent's palette and the current one. It is replaced
// whole, never changed: any goroutine may read it.
type paletteTable struct {
	all []*palette
	now *palette
}

var palettes atomic.Pointer[paletteTable]

func init() {
	t := &paletteTable{}
	for _, a := range accents {
		t.all = append(t.all, newPalette(a))
	}
	t.now = t.all[0]
	palettes.Store(t)
}

// find returns the palette of the accent called id, nil for none.
func (t *paletteTable) find(id string) *palette {
	for _, p := range t.all {
		if p.id == id {
			return p
		}
	}
	return nil
}

// paletteOf returns the palette t was made with: another than the current one
// in a frame ApplyThemeAs draws. A theme that is not ours has the current one.
func paletteOf(t *ui.Theme) *palette {
	table := palettes.Load()
	if table.now.made(t) {
		return table.now
	}
	for _, p := range table.all {
		if p.made(t) {
			return p
		}
	}
	return table.now
}

// SetAccent makes the accent called id the current one, the default where
// there is none of that name; the windows have it from their next frame on.
// From any goroutine.
func SetAccent(id string) {
	for {
		was := palettes.Load()
		p := was.find(id)
		if p == nil {
			p = was.all[0]
		}
		if p == was.now || palettes.CompareAndSwap(was, &paletteTable{all: was.all, now: p}) {
			return
		}
	}
}

// Accents lists the accents' IDs, the default, "", first.
func Accents() []string {
	ids := make([]string, len(accents))
	for i, a := range accents {
		ids[i] = a.ID
	}
	return ids
}

// AccentFill is the fill of the accent called id in the appearance around.
func AccentFill(c *ui.Context, id string) ui.Color {
	if p := palettes.Load().find(id); p != nil {
		return p.tokens(c.Theme().Dark, false).Accent
	}
	return Tokens(c).Accent
}

// Look is what a window's colors come from, but for the system's contrast.
type Look struct {
	Accent string // an accent's ID, "" for the default
	Dark   bool
}

// LookOf returns the look of the theme around.
func LookOf(c *ui.Context) Look {
	t := c.Theme()
	return Look{Accent: paletteOf(t).id, Dark: t.Dark}
}

// ApplyThemeAs is ApplyTheme for a look given, whatever the current accent
// and the system's appearance are: the frame being built has it, the next
// ones what they are given. An unknown accent is the current one.
func ApplyThemeAs(c *ui.Context, form Form, l Look) {
	beginModalPass(c)
	if f := ui.Local(c.Root(), formKey{}, func() Form { return form }); f != nil {
		*f = form
	}
	table := palettes.Load()
	p := table.find(l.Accent)
	if p == nil {
		p = table.now
	}
	c.SetTheme(themeFor(p, l.Dark, c.Preferences()))
}

// TokensFor returns the current accent's colors for what has no ui.Context,
// as the tray's icon and native menu: read only, shared by all.
func TokensFor(dark, contrast bool) *TokenSet { return palettes.Load().now.tokens(dark, contrast) }

// TryAccent makes a made-up accent the current one, for a test of what
// follows it; restore puts back what was. Its colors are the fill, the text
// on it, the accent-colored text and the tint.
func TryAccent(id string, light, dark [4]ui.Color) (restore func()) {
	set := func(c [4]ui.Color) accentSet { return accentSet{Fill: c[0], OnFill: c[1], Text: c[2], Soft: c[3]} }
	was, p := palettes.Load(), newPalette(accent{ID: id, Light: set(light), Dark: set(dark)})
	palettes.Store(&paletteTable{all: append(was.all[:len(was.all):len(was.all)], p), now: p})
	return func() { palettes.Store(was) }
}
