// Command icon draws the app's icons, three waves on a plate, in a light and a
// dark look:
//
//	go run ./scripts/icon
//
// The plates are kept by hand, plate-light.svg and plate-dark.svg in
// scripts/icon; the waves and all shadows are drawn from the numbers in
// waves.go. It makes:
//
//   - icon.svg, icon-dark.svg: the two looks whole
//   - resources/icon.png: the icon MyGo bundles for every platform, light
//   - out/Assets.car: the macOS 26 icon, light and dark (macos.icon of
//     mygo.json), compiled from out/AppIcon.icon. It is committed, so that a
//     build needs no Xcode 26; it is made only where actool is (macOS)
//   - out/ios-light.png, out/ios-dark.png: the iOS icon to the edges, which
//     the system rounds itself (scripts/build-ios.sh)
//   - out/android-foreground.png: the waves of the Android launcher icon
//   - the Android widgets' logo, drawable-nodpi/ic_lanflow_logo.png
//   - the looks the user may choose in 设置 › 主题配置, light, dark and the
//     colored ones (tints): internal/view/applogo/icon-*.png, without the
//     margin, for the app's own pages, and system-*.png for the Dock and the
//     taskbar
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"log"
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
	light, dark := draw("plate-light.svg", lightLook), draw("plate-dark.svg", darkLook)
	write(dir+"/icon.svg", []byte(light.whole()))
	write(dir+"/icon-dark.svg", []byte(dark.whole()))

	writePNG("resources/icon.png", light.whole(), 1024)
	writePNG(out+"/ios-light.png", light.fullBleed(), 1024)
	writePNG(out+"/ios-dark.png", dark.fullBleed(), 1024)
	// A launcher may cut an adaptive icon to a circle 66 of its 108 dp wide.
	writePNG(out+"/android-foreground.png", scaled(light.waves, 0.88), 1024)
	writePNG(widgetPNG, light.cropped(), 144)
	writeLogo("light", light)
	writeLogo("dark", dark)
	for _, p := range tints {
		writeLogo(p.name, p.paint(dark))
	}

	compile(map[string][]byte{
		"Assets/light.svg": []byte(scaled(light.waves, size/plate)),
		"Assets/dark.svg":  []byte(scaled(dark.waves, size/plate)),
		"icon.json":        iconJSON(),
	})
}

// source is one look of the icon: the contents of its groups, bottom to top.
type source struct {
	shadow string // the plate's, outside it
	base   string // the plate
	waves  string // with the shadows they cast on the plate
}

func draw(plateFile string, l look) source {
	b, err := os.ReadFile(filepath.Join(dir, plateFile))
	if err != nil {
		log.Fatal(err)
	}
	base, ok1 := strings.CutPrefix(string(b), svgOpen)
	base, ok2 := strings.CutSuffix(base, "</svg>\n")
	outline := plateOutline.FindStringSubmatch(base)
	if !ok1 || !ok2 || outline == nil {
		log.Fatalf("%s is not a plate: %s, its shapes, the outline first, </svg>", plateFile, svgOpen)
	}
	return source{shadow: l.plateShadow(outline[1]), base: base, waves: l.waves()}
}

// whole is the icon as a document.
func (s source) whole() string {
	return svgOpen + "\n<!-- Made by go run ./scripts/icon; change plate-*.svg or waves.go instead. -->\n" +
		`<g id="shadow">` + s.shadow + "</g>\n" + s.plateAndWaves() + "</svg>\n"
}

// cropped is the icon without the margin around the plate, nor the shadow that
// the crop would cut off.
func (s source) cropped() string {
	return strings.Replace(svgOpen, `viewBox="0 0 1024 1024"`, `viewBox="96 96 832 832"`, 1) + s.plateAndWaves() + "</svg>"
}

func (s source) plateAndWaves() string {
	return `<g id="base">` + s.base + "</g>\n" + `<g id="waves">` + s.waves + "</g>\n"
}

// writeLogo writes a look of the icon the user may choose.
func writeLogo(name string, s source) {
	writePNG(logoDir+"/icon-"+name+".png", s.cropped(), 192)
	writePNG(logoDir+"/system-"+name+".png", s.whole(), 512)
}

// rgb is a color, its parts from 0 to 255.
type rgb [3]float64

// tinted is a colored look: the dark one's white waves on a plate whose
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
func (p tinted) paint(dark source) source {
	dark.base = gray.ReplaceAllStringFunc(dark.base, func(stop string) string {
		m := gray.FindStringSubmatch(stop)
		v, err := strconv.ParseUint(m[1], 16, 8)
		if err != nil || m[1] != m[2] || m[2] != m[3] {
			log.Fatalf("the dark plate has a color that is no gray: %s", stop)
		}
		from, to, t := p.deep, p.mid, float64(v)/plateMid
		if v > plateMid {
			from, to, t = p.mid, p.light, min(float64(v-plateMid)/(plateLight-plateMid), 1)
		}
		return fmt.Sprintf(`stop-color="%s"`, from.mix(to, t))
	})
	return dark
}

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">`

// scaled is part of an icon, k times as large about the canvas's center.
func scaled(part string, k float64) string {
	return fmt.Sprintf(`%s<g transform="translate(512 512) scale(%.5f) translate(-512 -512)">%s</g></svg>`, svgOpen, k, part)
}

// fullBleed is the icon without the plate's outline: its first color, the
// gradient g1, from edge to edge behind the waves.
func (s source) fullBleed() string {
	gradient, _, ok := strings.Cut(strings.TrimSpace(s.base), "\n")
	if !ok || !strings.Contains(gradient, `id="g1"`) {
		log.Fatal("the plate does not start with its gradient g1")
	}
	return scaled(gradient+`<rect x="0" y="0" width="1024" height="1024" fill="url(#g1)"/>`+s.waves, size/plate)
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
// which the system cuts to its own shape, and the waves as one flat layer.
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
				"name": "waves", "glass": false,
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

// compile makes out/AppIcon.icon of these files, and out/Assets.car of that, as
// MyGo would. The two change together or not at all, so the document in out is
// always the one Assets.car was made of. actool puts the time and random names
// into what it makes, so an unchanged document is not compiled again.
func compile(doc map[string][]byte) {
	const icon, car = out + "/AppIcon.icon", out + "/Assets.car"
	_, err := os.Stat(car)
	made := err == nil
	for name, data := range doc {
		old, err := os.ReadFile(filepath.Join(icon, name))
		made = made && err == nil && bytes.Equal(old, data)
	}
	if made {
		return
	}
	if runtime.GOOS != "darwin" {
		log.Print("AppIcon.icon and Assets.car are not made anew: that needs macOS with Xcode 26 or later")
		return
	}
	tmp, err := os.MkdirTemp("", "lanflow-icon")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	for name, data := range doc {
		write(filepath.Join(tmp, "AppIcon.icon", name), data)
	}
	msg, err := exec.Command("xcrun", "actool", filepath.Join(tmp, "AppIcon.icon"), "--compile", tmp, "--output-format", "human-readable-text",
		"--platform", "macosx", "--target-device", "mac", "--minimum-deployment-target", "12.0",
		"--app-icon", "AppIcon", "--output-partial-info-plist", filepath.Join(tmp, "partial.plist")).CombinedOutput()
	compiled, carErr := os.ReadFile(filepath.Join(tmp, "Assets.car"))
	if err != nil || carErr != nil {
		log.Printf("AppIcon.icon and Assets.car are not made anew (it needs Xcode 26 or later): %v\n%s", err, msg)
		return
	}
	for name, data := range doc {
		write(filepath.Join(icon, name), data)
	}
	write(car, compiled)
}
