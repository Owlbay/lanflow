package proxies

import (
	"bytes"
	_ "image/jpeg" // group icons may be JPEG
	_ "image/png"  // or PNG
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// Group icons (docs/design.md §5.2, the proxy-group `icon` field) and
// 「定位当前节点」: scroll to the group's current member and tint it.

// iconSize is the icon's edge in the group header, in DIPs.
const iconSize = 16

// highlightFor is how long the located node stays tinted.
const highlightFor = 1500 * time.Millisecond

// locateState is the node being revealed: set by the header's ⋯, consumed by
// the list of that group's nodes and by its current member there.
type locateState struct {
	group string
	until time.Time // highlight end; zero = nothing to show
	shown bool      // the list was scrolled to it
}

// iconEdge is the longer edge a raster group icon is kept at, in pixels:
// three times its size on screen, whatever size the subscription links.
const iconEdge = 3 * iconSize

// groupIcon draws a group's icon at 16 pt, if the reference decodes to an
// image the UI can draw (SVG, PNG, JPEG); nothing otherwise. One of a
// single color that does not show on ground, what is behind it, is given a
// rounded ground of the text's color. Decoded
// images are cached by reference. The bytes come from the subscription:
// a raster one is decoded off the UI thread, refused when its header
// tells of a huge picture and kept scaled down (decodeIcon).
func (p *Page) groupIcon(c *ui.Context, ref string, ground ui.Color) {
	ref = strings.TrimSpace(ref)
	if ref == "" || p.iconFail[ref] {
		return
	}
	src, ok := p.icons[ref]
	if !ok {
		src = p.loadIcon(ref)
		if src == nil {
			return // not loaded or decoded yet, or never
		}
	}
	procicon.OnGround(c, p.iconInk[ref], ground, env.Tokens(c).Text, iconSize, func() {
		ui.Image(c, src).Size(iconSize, iconSize).Shrink(0).Radius(iconSize / 4) // design-ok: 订阅给的图标，圆角随图标大小
	})
}

// loadIcon returns the icon of ref once it is decoded, nil until then: it
// takes what a decoding goroutine left, or starts one for bytes the
// service has (TopicProxies redraws when they land).
func (p *Page) loadIcon(ref string) ui.ImageSource {
	p.mu.Lock()
	img, decoded := p.iconDone[ref]
	delete(p.iconDone, ref)
	busy := p.iconBusy[ref]
	p.mu.Unlock()
	if decoded {
		if img == nil {
			p.iconFail[ref] = true
			return nil
		}
		src := ui.NewBitmap(img)
		ink := procicon.InkOf(img)
		p.icons[ref], p.iconInk[ref] = src, [2]procicon.Ink{ink, ink}
		return src
	}
	if busy {
		return nil
	}
	data, have := p.e.API.IconData(ref)
	if !have {
		return nil
	}
	if isSVG(data) {
		// An SVG is parsed here: it holds no pixels to blow up.
		src := decodeIcon(data)
		if src == nil {
			p.iconFail[ref] = true
			return nil
		}
		p.icons[ref] = src
		if s, ok := src.(*ui.SVG); ok {
			p.iconInk[ref] = procicon.SVGInk(s, iconEdge)
		}
		return src
	}
	p.mu.Lock()
	p.iconBusy[ref] = true
	gen := p.iconGen
	p.mu.Unlock()
	redraw := p.e.Redraw
	p.decode(func() {
		img, _ := procicon.DecodeImage(data, iconEdge)
		p.mu.Lock()
		stale := p.iconGen != gen
		if !stale {
			delete(p.iconBusy, ref)
			p.iconDone[ref] = img // nil: no picture, or too large a one
		}
		p.mu.Unlock()
		if !stale && redraw != nil {
			redraw()
		}
	})
	return nil
}

// pruneIcons drops cached icon bitmaps, failed refs, and pending decoded images
// whose reference is no longer used by any group in px.
func (p *Page) pruneIcons(px model.ProxySnapshot) {
	p.mu.Lock()
	hasDone := len(p.iconDone) > 0
	p.mu.Unlock()
	if len(p.icons) == 0 && len(p.iconFail) == 0 && !hasDone {
		return
	}
	referenced := make(map[string]struct{}, len(px.Groups))
	for _, g := range px.Groups {
		if ref := strings.TrimSpace(g.Icon); ref != "" {
			referenced[ref] = struct{}{}
		}
	}
	for ref := range p.icons {
		if _, ok := referenced[ref]; !ok {
			delete(p.icons, ref)
			delete(p.iconInk, ref)
		}
	}
	for ref := range p.iconFail {
		if _, ok := referenced[ref]; !ok {
			delete(p.iconFail, ref)
		}
	}
	if hasDone {
		p.mu.Lock()
		for ref := range p.iconDone {
			if _, ok := referenced[ref]; !ok {
				delete(p.iconDone, ref)
			}
		}
		p.mu.Unlock()
	}
}

// Hidden drops cached snapshots, filter/sort results, list maps, and group
// icon bitmaps when the page or window is hidden, incrementing iconGen so any
// in-flight decode goroutines discard their stale results.
func (p *Page) Hidden() {
	p.mu.Lock()
	p.iconGen++
	clear(p.iconDone)
	clear(p.iconBusy)
	p.mu.Unlock()

	clear(p.icons)
	clear(p.iconInk)
	clear(p.iconFail)

	p.px = model.ProxySnapshot{}
	p.pxOK = false
	p.groupNameSet = nil
	p.visGroups = nil
	p.visGroupsOK = false
	clear(p.filterCache)
	clear(p.tallies)
	p.mu.Lock()
	clear(p.tested)
	p.mu.Unlock()

	p.listsLoaded = false
	p.manualNodes = nil
	p.chainList = nil
	p.manualByName = nil
	p.chainByName = nil
}

// isSVG reports whether image bytes are an SVG document.
func isSVG(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml"))
}

// decodeIcon turns image bytes into something ui.Image draws: an SVG, or
// a bitmap for the raster formats the standard library decodes, at most
// iconEdge pixels a side; nil for what does not decode or is too large
// to (procicon.MaxPixels).
func decodeIcon(data []byte) ui.ImageSource {
	if isSVG(data) {
		if s, err := ui.ParseSVG(bytes.TrimSpace(data)); err == nil {
			return s
		}
		return nil
	}
	img, err := procicon.DecodeImage(data, iconEdge)
	if err != nil {
		return nil
	}
	return ui.NewBitmap(img)
}

// locateNow asks the page to reveal the current member of group, the one
// shown: its list scrolls there, and it stays tinted for a moment. That
// chooses no group, unless only the search had this one shown.
func (p *Page) locateNow(c *ui.Context, group string) {
	p.query = "" // the node may not match
	if g, ok := p.chosen(p.visibleGroups(p.px, p.e.API.Status()), p.px); !ok || g.Name != group {
		p.sel = group
	}
	p.locate = locateState{group: group, until: c.Now().Add(highlightFor)}
}

// locateIndex is where among v's nodes the one to scroll to is, once after
// locateNow; -1 when there is nothing to scroll to.
func (p *Page) locateIndex(v *groupView) int {
	if l := &p.locate; l.group != v.Name || l.shown || l.until.IsZero() {
		return -1
	}
	p.locate.shown = true
	return slices.Index(v.nodes, v.now)
}

// located reports whether the current member of group is tinted now; it
// schedules the frame that ends the tint.
func (p *Page) located(c *ui.Context, group string) bool {
	l := &p.locate
	if l.group != group || l.until.IsZero() {
		return false
	}
	if !c.Now().Before(l.until) {
		*l = locateState{}
		return false
	}
	c.After(l.until.Sub(c.Now()))
	return true
}
