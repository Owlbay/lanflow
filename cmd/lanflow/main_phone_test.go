package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// TestLaunchBackground: what shows before the first frame has the color of
// the page under it, the token Bg: the launch screens of iOS
// (scripts/build-ios.sh) and Android (the native module's resources, with
// mygo.json's splash as the light one), the iOS window
// (LanflowAppearance.swift) and MyGo's window (phoneBackground).
func TestLaunchBackground(t *testing.T) {
	bg := func(dark bool) string {
		var c ui.Color
		ui.NewTesterWith(func(ctx *ui.Context) {
			env.ApplyTheme(ctx, env.FormPhone)
			c = env.Tokens(ctx).Bg
		}, 100, 100, ui.TesterOptions{Dark: dark})
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	light, dark := bg(false), bg(true)

	if want := "light-dark(" + light + ", " + dark + ")"; phoneBackground != want {
		t.Errorf("phoneBackground is %s, want %s", phoneBackground, want)
	}

	read := func(path string) string {
		b, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const (
		script = "scripts/build-ios.sh"
		swift  = "internal/platform/tunnel/iosvpn/ios/LanflowAppearance.swift"
		res    = "internal/platform/tunnel/android/kotlin/src/main/res/"
	)
	for _, f := range []struct{ path, find, want string }{
		{script, `(?m)^LAUNCH_LIGHT=(\w+)$`, light},
		{script, `(?m)^LAUNCH_DARK=(\w+)$`, dark},
		{swift, `\? UIColor\(rgba: 0x(\w{6})FF\)`, dark},
		{swift, `: UIColor\(rgba: 0x(\w{6})FF\)`, light},
		{res + "values/launch.xml", `<color name="mygo_splash">#(\w+)</color>`, light},
		{res + "values-night/launch.xml", `<color name="mygo_splash">#(\w+)</color>`, dark},
	} {
		m := regexp.MustCompile(f.find).FindAllStringSubmatch(read(f.path), -1)
		if len(m) != 1 {
			t.Errorf("%s: %d matches of %s, want 1", f.path, len(m), f.find)
			continue
		}
		if got := "#" + strings.ToUpper(m[0][1]); got != f.want {
			t.Errorf("%s: %s is %s, want %s", f.path, f.find, got, f.want)
		}
	}

	var cfg struct {
		IOS struct {
			InfoPlist struct {
				UILaunchScreen map[string]string
			}
		}
		Android struct{ Splash string }
	}
	if err := json.Unmarshal([]byte(read("mygo.json")), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Android.Splash != light {
		t.Errorf("mygo.json android.splash is %q, want %s", cfg.Android.Splash, light)
	}
	name := cfg.IOS.InfoPlist.UILaunchScreen["UIColorName"]
	if name == "" || !strings.Contains(read(script), "$CATALOG/"+name+".colorset/Contents.json") {
		t.Errorf("mygo.json's launch screen names the color %q, which %s does not make", name, script)
	}
}

// TestAndroidShown: on Android alone the shell waits for the Activity (view's
// TestHeadlessPhone), and hears of it from what every one of them says as it shows.
func TestAndroidShown(t *testing.T) {
	src, err := os.ReadFile("main_phone.go")
	if err != nil {
		t.Fatal(err)
	}
	_, android, _ := strings.Cut(string(src), "\tif runtime.GOOS == \"android\" {\n")
	android, _, _ = strings.Cut(android, "\n\t} else")
	if !strings.Contains(string(src), `Headless: runtime.GOOS == "android"}`) || !strings.Contains(android, "mygo.App.OnDidBecomeActive(shell.Shown)") {
		t.Error("the shell does not know when the app is on the screen")
	}
}
