// Package applogo has the looks of the app's icon the user may choose in
// 设置 › 主题配置, drawn by scripts/icon.
package applogo

import (
	"embed"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// Auto is the default look: the icon of the app's bundle, and on the app's own
// pages the light or the dark one, as the window is.
const Auto = ""

// Looks lists the looks, Auto first.
var Looks = []string{Auto, "light", "dark", "blue", "teal", "purple", "red", "orange"}

//go:embed icon-*.png
var icons embed.FS

var (
	chosen  atomic.Pointer[string]
	decoded sync.Map // the name of a look → ui.ImageSource
)

// Set makes the look called id the one shown, Auto where there is none of that
// name. From any goroutine.
func Set(id string) {
	if !slices.Contains(Looks, id) {
		id = Auto
	}
	chosen.Store(&id)
}

// Chosen is the look Set was given last.
func Chosen() string {
	if id := chosen.Load(); id != nil {
		return *id
	}
	return Auto
}

// Image is the look called id, without a margin, for a page that is dark or
// not; nil where it cannot be read.
func Image(id string, dark bool) ui.ImageSource {
	if id == Auto {
		id = "light"
		if dark {
			id = "dark"
		}
	}
	if img, ok := decoded.Load(id); ok {
		return img.(ui.ImageSource)
	}
	data, err := icons.ReadFile("icon-" + id + ".png")
	if err != nil {
		return nil
	}
	img, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	decoded.Store(id, img)
	return img
}
