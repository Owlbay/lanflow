// Package emoji tells which emoji the system has a picture of.
//
// Apple's systems draw a crossed box in place of some flags, as that of
// Taiwan, on devices set to some regions. The font names the same glyph for it
// there, and nothing the app may read tells of it for certain: it has to be
// drawn to be seen.
package emoji

import "sync"

var known sync.Map // string → bool

// Draws reports whether the system draws the emoji s as a picture. It is true
// where that cannot be told. The answer is kept: it holds while the app runs.
func Draws(s string) bool {
	if v, ok := known.Load(s); ok {
		return v.(bool)
	}
	ok := draws(s)
	known.Store(s, ok)
	return ok
}
