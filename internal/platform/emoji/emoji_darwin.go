package emoji

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	utf8Encoding = 0x08000100 // kCFStringEncodingUTF8
	rgbaLast     = 1          // kCGImageAlphaPremultipliedLast
	side         = 32         // of the square an emoji is drawn on, in pixels
)

type coreText struct {
	release        func(ref uintptr)
	stringOf       func(alloc uintptr, b *byte, n int, encoding uint32, external bool) uintptr
	dictionaryOf   func(alloc uintptr, keys, values *uintptr, n int, keyCalls, valueCalls uintptr) uintptr
	attributed     func(alloc, s, attributes uintptr) uintptr
	fontOf         func(name uintptr, size float64, matrix uintptr) uintptr
	lineOf         func(s uintptr) uintptr
	drawLine       func(line, context uintptr)
	rgb            func() uintptr
	releaseSpace   func(space uintptr)
	contextOf      func(data unsafe.Pointer, w, h, bits, stride uintptr, space uintptr, info uint32) uintptr
	releaseContext func(context uintptr)
	setPosition    func(context uintptr, x, y float64)

	fontKey, keyCalls, valueCalls uintptr
}

// load is nil where the system lacks any of it.
var load = sync.OnceValue(func() *coreText {
	const frameworks = "/System/Library/Frameworks/"
	open := func(name string) uintptr {
		h, _ := purego.Dlopen(frameworks+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		return h
	}
	if runtime.GOOS != "ios" {
		// Before any font is made: those made without AppKit are not NSFonts,
		// and it throws once it is loaded and comes upon them.
		open("AppKit")
	}
	cf, ct, cg := open("CoreFoundation"), open("CoreText"), open("CoreGraphics")
	if cf == 0 || ct == 0 || cg == 0 {
		return nil
	}
	t, ok := &coreText{}, true
	find := func(lib uintptr, name string) uintptr {
		at, err := purego.Dlsym(lib, name)
		ok = ok && err == nil && at != 0
		return at
	}
	bind := func(lib uintptr, fn any, name string) {
		if at := find(lib, name); at != 0 {
			purego.RegisterFunc(fn, at)
		}
	}
	bind(cf, &t.release, "CFRelease")
	bind(cf, &t.stringOf, "CFStringCreateWithBytes")
	bind(cf, &t.dictionaryOf, "CFDictionaryCreate")
	bind(cf, &t.attributed, "CFAttributedStringCreate")
	bind(ct, &t.fontOf, "CTFontCreateWithName")
	bind(ct, &t.lineOf, "CTLineCreateWithAttributedString")
	bind(ct, &t.drawLine, "CTLineDraw")
	bind(cg, &t.rgb, "CGColorSpaceCreateDeviceRGB")
	bind(cg, &t.releaseSpace, "CGColorSpaceRelease")
	bind(cg, &t.contextOf, "CGBitmapContextCreate")
	bind(cg, &t.releaseContext, "CGContextRelease")
	bind(cg, &t.setPosition, "CGContextSetTextPosition")
	t.keyCalls = find(cf, "kCFTypeDictionaryKeyCallBacks")
	t.valueCalls = find(cf, "kCFTypeDictionaryValueCallBacks")
	key := find(ct, "kCTFontAttributeName")
	if !ok {
		return nil
	}
	t.fontKey = **(**uintptr)(unsafe.Pointer(&key)) // it is a CFStringRef
	return t
})

func (t *coreText) text(s string) uintptr {
	b := []byte(s)
	return t.stringOf(0, unsafe.SliceData(b), len(b), utf8Encoding, false)
}

func draws(s string) bool {
	if s == "" {
		return true
	}
	t := load()
	if t == nil {
		return true
	}
	pix := t.draw(s)
	return pix == nil || picture(pix)
}

// draw is s as Apple's emoji font has it, in black, as RGBA; nil if it cannot
// be drawn.
func (t *coreText) draw(s string) []byte {
	var made []uintptr
	defer func() {
		for _, ref := range made {
			t.release(ref)
		}
	}()
	ok := true
	keep := func(ref uintptr) uintptr {
		if ref == 0 {
			ok = false
			return 0
		}
		made = append(made, ref)
		return ref
	}
	name, str := keep(t.text("AppleColorEmoji")), keep(t.text(s))
	if !ok {
		return nil
	}
	font := keep(t.fontOf(name, side*3/4, 0))
	if !ok {
		return nil
	}
	dict := keep(t.dictionaryOf(0, &t.fontKey, &font, 1, t.keyCalls, t.valueCalls))
	if !ok {
		return nil
	}
	attributed := keep(t.attributed(0, str, dict))
	if !ok {
		return nil
	}
	line := keep(t.lineOf(attributed))
	if !ok {
		return nil
	}

	pix := make([]byte, side*side*4)
	var pin runtime.Pinner // the context keeps the address
	pin.Pin(&pix[0])
	defer pin.Unpin()
	space := t.rgb()
	if space == 0 {
		return nil
	}
	defer t.releaseSpace(space)
	context := t.contextOf(unsafe.Pointer(&pix[0]), side, side, 8, side*4, space, rgbaLast)
	if context == 0 {
		return nil
	}
	defer t.releaseContext(context)
	t.setPosition(context, 2, side/4)
	t.drawLine(line, context)
	return pix
}
