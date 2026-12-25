// Command icon draws the app's icons from their sources, scripts/icon/icon.svg
// (light) and icon-dark.svg (dark):
//
//		go run ./scripts/icon
//
//	  - resources/icon.png: the icon MyGo bundles for every platform, light
//	  - out/Assets.car: the macOS 26 icon, light and dark (macos.icon of
//	    mygo.json), compiled from out/AppIcon.icon. It is committed, so that a
//	    build needs no Xcode 26; it is made only where actool is (macOS)
//	  - out/ios-light.png, out/ios-dark.png: the iOS icon to the edges, which
//	    the system rounds itself (scripts/build-ios.sh)
//	  - out/android-foreground.png: the swallow of the Android launcher icon
//	  - the Android widgets' logo, drawable-nodpi/ic_lanflow_logo.png
//	  - the looks the user may choose in 设置 › 主题配置, light, dark and the
//	    colored ones (tints): internal/view/applogo/icon-*.png, without the
//	    margin, for the app's own pages, and system-*.png for the Dock and the
//	    taskbar
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	dir       = "scripts/icon"
	out       = dir + "/out"
	widgetPNG = "internal/platform/tunnel/android/kotlin/src/main/res/drawable-nodpi/ic_lanflow_logo.png"
	logoDir   = "internal/view/applogo"

	// The plate takes 824 of the canvas's 1024 pixels, as macOS wants it.
	plate = 824.0
	size  = 1024.0
)

func main() {
	log.SetFlags(0)
	light, dark := read("icon.svg"), read("icon-dark.svg")

	writePNG("resources/icon.png", light.all, 1024)
	writePNG(out+"/ios-light.png", light.fullBleed(), 1024)
	writePNG(out+"/ios-dark.png", dark.fullBleed(), 1024)
	// A launcher may cut an adaptive icon to a circle 66 of its 108 dp wide.
	writePNG(out+"/android-foreground.png", scaled(light.swallow, 0.78), 1024)
	writePNG(widgetPNG, crop(light.all), 144)
	writeLogo("light", light.all)
	writeLogo("dark", dark.all)
	for _, p := range tints {
		writeLogo(p.name, p.paint(dark))
	}

	icon := out + "/AppIcon.icon"
	write(icon+"/Assets/light.svg", []byte(scaled(light.swallow, size/plate)))
	write(icon+"/Assets/dark.svg", []byte(scaled(dark.swallow, size/plate)))
	write(icon+"/icon.json", iconJSON())
	compile(icon)
}

// source is one look of the icon.
type source struct {
	all           string // the whole document
	base, swallow string // the contents of its two groups
}

func read(name string) source {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		log.Fatal(err)
	}
	s := source{all: string(b)}
	_, rest, ok1 := strings.Cut(s.all, `<g id="base">`)
	base, rest, ok2 := strings.Cut(rest, "</g>\n<g id=\"swallow\">")
	i := strings.LastIndex(rest, "</g>")
	if !ok1 || !ok2 || i < 0 {
		log.Fatalf("%s has no groups base and swallow", name)
	}
	s.base, s.swallow = base, rest[:i]
	return s
}

// writeLogo writes a look of the icon the user may choose.
func writeLogo(name, svg string) {
	writePNG(logoDir+"/icon-"+name+".png", crop(svg), 192)
	writePNG(logoDir+"/system-"+name+".png", svg, 512)
}

// rgb is a color, its parts from 0 to 255.
type rgb [3]float64

// tinted is a colored look: the dark one's white swallow on a plate whose
// grays, from black to the lightest, become deep, mid and light.
type tinted struct {
	name             string
	deep, mid, light rgb
}

var tints = []tinted{
	{"blue", rgb{16, 45, 130}, rgb{43, 102, 240}, rgb{110, 160, 255}},
	{"teal", rgb{0, 62, 66}, rgb{4, 138, 138}, rgb{70, 196, 188}},
	{"purple", rgb{58, 22, 112}, rgb{134, 72, 222}, rgb{186, 138, 255}},
	{"red", rgb{120, 20, 28}, rgb{222, 66, 62}, rgb{255, 138, 122}},
	{"orange", rgb{136, 56, 4}, rgb{232, 122, 28}, rgb{255, 182, 92}},
}

// The dark plate's grays: its lightest, and the one that takes mid.
const (
	plateLight = 0x6a
	plateMid   = 0x2c
)

var gray = regexp.MustCompile(`stop-color="#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})"`)

// paint is the dark icon with its plate in p's colors.
func (p tinted) paint(dark source) string {
	base := gray.ReplaceAllStringFunc(dark.base, func(stop string) string {
		m := gray.FindStringSubmatch(stop)
		v, err := strconv.ParseUint(m[1], 16, 8)
		if err != nil || m[1] != m[2] || m[2] != m[3] {
			log.Fatalf("the dark plate has a color that is no gray: %s", stop)
		}
		from, to, t := p.deep, p.mid, float64(v)/plateMid
		if v > plateMid {
			from, to, t = p.mid, p.light, min(float64(v-plateMid)/(plateLight-plateMid), 1)
		}
		var c [3]int
		for i := range c {
			c[i] = int(math.Round(from[i] + (to[i]-from[i])*t))
		}
		return fmt.Sprintf(`stop-color="#%02x%02x%02x"`, c[0], c[1], c[2])
	})
	return strings.Replace(dark.all, dark.base, base, 1)
}

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">`

// scaled is part of an icon, k times as large about the canvas's center.
func scaled(part string, k float64) string {
	return fmt.Sprintf(`%s<g transform="translate(512 512) scale(%.5f) translate(-512 -512)">%s</g></svg>`, svgOpen, k, part)
}

// fullBleed is the icon without the plate's outline: its first color, the
// gradient g1, from edge to edge behind the swallow.
func (s source) fullBleed() string {
	gradient, _, ok := strings.Cut(strings.TrimSpace(s.base), "\n")
	if !ok || !strings.Contains(gradient, `id="g1"`) {
		log.Fatal("the plate does not start with its gradient g1")
	}
	return scaled(gradient+`<rect x="0" y="0" width="1024" height="1024" fill="url(#g1)"/>`+s.swallow, size/plate)
}

// crop is the document without the margin around the plate.
func crop(svg string) string {
	return strings.Replace(svg, `viewBox="0 0 1024 1024"`, `viewBox="96 96 832 832"`, 1)
}

func writePNG(path, svg string, px int) {
	s, err := ui.ParseSVG([]byte(svg))
	if err != nil {
		log.Fatal(err)
	}
	if u := s.Unsupported(); len(u) > 0 {
		log.Fatalf("%s uses what the renderer does not draw: %v", path, u)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, s.Image(px, px, nil)); err != nil {
		log.Fatal(err)
	}
	write(path, b.Bytes())
}

func write(path string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

// iconJSON is the Icon Composer document: the plate's gradient as the fill,
// which the system cuts to its own shape, and the swallow as one flat layer.
func iconJSON() []byte {
	type m = map[string]any
	fill := func(from, to string) m {
		return m{"linear-gradient": []string{from, to},
			"orientation": m{"start": m{"x": 0.35, "y": 0}, "stop": m{"x": 0.65, "y": 1}}}
	}
	doc := m{
		"fill-specializations": []m{
			{"value": fill("srgb:1.00000,1.00000,1.00000,1.00000", "srgb:0.83000,0.83000,0.83000,1.00000")},
			{"appearance": "dark", "value": fill("srgb:0.33000,0.33000,0.33000,1.00000", "srgb:0.07000,0.07000,0.07000,1.00000")},
		},
		"groups": []m{{
			"layers": []m{{
				"name": "swallow", "glass": false,
				"image-name-specializations": []m{{"value": "light.svg"}, {"appearance": "dark", "value": "dark.svg"}, {"appearance": "tinted", "value": "dark.svg"}},
			}},
			"shadow":       m{"kind": "none", "opacity": 0},
			"translucency": m{"enabled": false, "value": 0.5},
		}},
		"supported-platforms": m{"squares": []string{"macOS"}},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	return append(b, '\n')
}

// compile makes out/Assets.car of the document, as MyGo would.
func compile(icon string) {
	if runtime.GOOS != "darwin" {
		log.Print("Assets.car is not made anew: that needs macOS with Xcode 26 or later")
		return
	}
	tmp, err := os.MkdirTemp("", "lanflow-icon")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	msg, err := exec.Command("xcrun", "actool", icon, "--compile", tmp, "--output-format", "human-readable-text",
		"--platform", "macosx", "--target-device", "mac", "--minimum-deployment-target", "12.0",
		"--app-icon", "AppIcon", "--output-partial-info-plist", filepath.Join(tmp, "partial.plist")).CombinedOutput()
	car, carErr := os.ReadFile(filepath.Join(tmp, "Assets.car"))
	if err != nil || carErr != nil {
		log.Printf("Assets.car is not made anew (it needs Xcode 26 or later): %v\n%s", err, msg)
		return
	}
	write(out+"/Assets.car", car)
}
