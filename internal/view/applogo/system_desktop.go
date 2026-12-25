//go:build !ios && !android

package applogo

import "embed"

//go:embed system-*.png
var system embed.FS

// System is the look called id as a PNG image for the Dock and the taskbar,
// with the margin of an app's icon; nil for Auto, which leaves the system the
// app's own.
func System(id string) []byte {
	if id == Auto {
		return nil
	}
	data, err := system.ReadFile("system-" + id + ".png")
	if err != nil {
		return nil
	}
	return data
}
