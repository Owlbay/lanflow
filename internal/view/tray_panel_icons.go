package view

import (
	"bytes"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/procicon"
)

// groupIcon draws a group's icon; ground is what is behind it, against which
// one of a single color has to show (procicon.OnGround).
func (p *trayPanel) groupIcon(c *ui.Context, ref string, ground ui.Color) {
	ref = strings.TrimSpace(ref)
	if ref == "" || p.iconFail[ref] {
		return
	}
	src, ok := p.icons[ref]
	if !ok {
		src = p.loadIcon(ref)
		if src == nil {
			return
		}
	}
	procicon.OnGround(c, p.iconInk[ref], ground, env.Tokens(c).Text, trayGroupIconSz, func() {
		ui.Image(c, src).Size(trayGroupIconSz, trayGroupIconSz).Shrink(0).Radius(trayGroupIconRad)
	})
}

func (p *trayPanel) loadIcon(ref string) ui.ImageSource {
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
		p.icons[ref] = src
		ink := procicon.InkOf(img)
		p.iconInk[ref] = [2]procicon.Ink{ink, ink}
		return src
	}
	if busy {
		return nil
	}
	data, have := p.h.hostAPI().IconData(ref)
	if !have {
		return nil
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml")) {
		if s, err := ui.ParseSVG(trimmed); err == nil {
			p.icons[ref], p.iconInk[ref] = s, procicon.SVGInk(s, trayGroupIconPx)
			return s
		}
		p.iconFail[ref] = true
		return nil
	}
	p.mu.Lock()
	p.iconBusy[ref] = true
	p.mu.Unlock()
	redraw := p.redraw
	go func() {
		decodedImg, _ := procicon.DecodeImage(data, trayGroupIconPx)
		p.mu.Lock()
		delete(p.iconBusy, ref)
		p.iconDone[ref] = decodedImg
		p.mu.Unlock()
		if redraw != nil {
			redraw()
		}
	}()
	return nil
}
