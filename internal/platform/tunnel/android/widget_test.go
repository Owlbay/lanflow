package android_test

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

const (
	resDir    = "kotlin/src/main/res"
	kotlinDir = "kotlin/src/main/kotlin/lanflow/internal/platform/tunnel/android"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// colors reads a colors.xml: values (light) or values-night (dark).
func colors(t *testing.T, dir string) map[string]string {
	t.Helper()
	var doc struct {
		Colors []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:",chardata"`
		} `xml:"color"`
	}
	if err := xml.Unmarshal([]byte(read(t, filepath.Join(resDir, dir, "colors.xml"))), &doc); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, c := range doc.Colors {
		m[c.Name] = c.Value
	}
	return m
}

func hex(c ui.Color) string { return fmt.Sprintf("#%02X%02X%02X%02X", c.A, c.R, c.G, c.B) }

// The widgets' colors that mean what a token means are the token's
// (specs/appearance, card A08).
func TestWidgetColorsAreTokens(t *testing.T) {
	light, dark := env.TokensFor(false, false), env.TokensFor(true, false)
	xmlLight, xmlDark := colors(t, "values"), colors(t, "values-night")
	for name, token := range map[string]func(k *env.TokenSet) ui.Color{
		"widget_accent":          func(k *env.TokenSet) ui.Color { return k.AccentText },
		"widget_speed_down":      func(k *env.TokenSet) ui.Color { return k.AccentText },
		"widget_speed_up":        func(k *env.TokenSet) ui.Color { return k.Up },
		"widget_status_starting": func(k *env.TokenSet) ui.Color { return k.AccentText },
		"widget_status_running":  func(k *env.TokenSet) ui.Color { return k.OkText },
		"widget_status_error":    func(k *env.TokenSet) ui.Color { return k.BadText },
		"widget_status_stopped":  func(k *env.TokenSet) ui.Color { return k.Muted },
		"widget_text_secondary":  func(k *env.TokenSet) ui.Color { return k.Muted },
		// The light value in both: the white icon does not show on the dark one.
		"widget_btn_running_bg":  func(*env.TokenSet) ui.Color { return light.OkText },
		"widget_btn_starting_bg": func(k *env.TokenSet) ui.Color { return k.Accent },
		"widget_btn_error_bg":    func(k *env.TokenSet) ui.Color { return k.BadFill },
	} {
		if got, want := xmlLight[name], hex(token(light)); got != want {
			t.Errorf("values/colors.xml: %s = %q, want %s", name, got, want)
		}
		if got, want := xmlDark[name], hex(token(dark)); got != want {
			t.Errorf("values-night/colors.xml: %s = %q, want %s", name, got, want)
		}
	}
}

// A drawable of one look is the one that follows the system, with the
// values of colors.xml written out: nothing else keeps the two the same.
func TestWidgetDrawablesMatchColors(t *testing.T) {
	ref := regexp.MustCompile(`@color/(\w+)`)
	for look, dir := range map[string]string{"light": "values", "dark": "values-night"} {
		values := colors(t, dir)
		files, err := filepath.Glob(filepath.Join(resDir, "drawable", "widget_*_"+look+".xml"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 7 {
			t.Errorf("%d drawables for %s, want 7: %v", len(files), look, files)
		}
		for _, f := range files {
			adaptive := read(t, strings.TrimSuffix(f, "_"+look+".xml")+".xml")
			want := ref.ReplaceAllStringFunc(adaptive, func(s string) string { return values[ref.FindStringSubmatch(s)[1]] })
			if got := read(t, f); got != want {
				t.Errorf("%s differs from its adaptive drawable in %s/colors.xml:\n%s\nwant:\n%s", f, dir, got, want)
			}
		}
	}
}

// What the widgets show in one update has one look. No Go test runs the
// Kotlin, so its source is checked: every drawable whose colors follow the
// system is chosen by look or, for the dots, tinted.
func TestWidgetUpdateHasOneLook(t *testing.T) {
	adaptive := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(resDir, "drawable", "widget_*.xml"))
	for _, f := range files {
		if strings.Contains(read(t, f), "@color/") {
			adaptive[strings.TrimSuffix(filepath.Base(f), ".xml")] = true
		}
	}
	themed := regexp.MustCompile(`selectThemedDrawable\([^)]*\)`)
	drawable := regexp.MustCompile(`R\.drawable\.(\w+)`)
	for file, dot := range map[string]string{
		"LanflowWidgetProvider.kt":        "widget_status_dot",
		"LanflowCompactWidgetProvider.kt": "widget_compact_dot",
	} {
		src := read(t, filepath.Join(kotlinDir, file))
		if !strings.Contains(src, "LanflowControls.widgetAppearance(") {
			t.Errorf("%s does not settle the look of an update", file)
		}
		if !strings.Contains(src, "palette.applyImageTint(rv, R.id."+dot+",") {
			t.Errorf("%s does not tint %s", file, dot)
		}
		for _, m := range drawable.FindAllStringSubmatch(themed.ReplaceAllString(src, ""), -1) {
			// The running button is the same in both looks.
			if adaptive[m[1]] && !strings.HasPrefix(m[1], "widget_dot_") && m[1] != "widget_btn_running" {
				t.Errorf("%s uses %s, whose colors follow the system, for every look", file, m[1])
			}
		}
	}
}

// Notifications of events take the waves alone, never the app's icon, which the
// status bar fills into a block.
func TestNoticesUseMark(t *testing.T) {
	src := read(t, filepath.Join(kotlinDir, "LanflowNotices.kt"))
	if !strings.Contains(src, ".setSmallIcon(R.drawable.ic_notif_vpn)") {
		t.Error("LanflowNotices.kt does not set the small icon")
	}
	// One white stroked path on nothing: a plate behind it would show as the block.
	icon := read(t, filepath.Join(resDir, "drawable", "ic_notif_vpn.xml"))
	if strings.Count(icon, "<path") != 1 || !strings.Contains(icon, `android:strokeColor="#FFFFFFFF"`) || strings.Contains(icon, "fillColor") {
		t.Error("ic_notif_vpn is not the white waves alone")
	}
}

// Every language of the widgets, the tile and the notification has every
// string: a missing one shows as English with no error.
func TestWidgetStringsMatch(t *testing.T) {
	names := func(dir string) []string {
		var doc struct {
			Strings []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:",chardata"`
			} `xml:"string"`
		}
		if err := xml.Unmarshal([]byte(read(t, filepath.Join(resDir, dir, "strings.xml"))), &doc); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		var out []string
		for _, s := range doc.Strings {
			if strings.TrimSpace(s.Value) == "" {
				t.Errorf("%s/strings.xml: %s is empty", dir, s.Name)
			}
			out = append(out, s.Name)
		}
		slices.Sort(out)
		return out
	}
	want := names("values")
	for _, dir := range []string{"values-zh", "values-ja", "values-ko"} {
		if got := names(dir); !slices.Equal(got, want) {
			t.Errorf("%s/strings.xml has %v, values/strings.xml has %v", dir, got, want)
		}
	}
}

// The system is asked for the VPN on the app's request alone, and a widget or
// a tile that lacks it opens the app rather than start (specs/permission-on-use
// §3.2). VpnService.prepare also ends another app's VPN.
func TestVPNAskedInOnePlace(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(kotlinDir, "*.kt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Kotlin: %v", err)
	}
	for _, f := range files {
		want := 0
		if filepath.Base(f) == "VpnPermission.kt" {
			want = 1
		}
		if got := strings.Count(read(t, f), "VpnService.prepare("); got != want {
			t.Errorf("%s: VpnService.prepare %d times, want %d", filepath.Base(f), got, want)
		}
	}
	state := regexp.MustCompile(`(?s)fun state\(.*?\n    }\n`).FindString(read(t, filepath.Join(kotlinDir, "VpnPermission.kt")))
	if state == "" || strings.Contains(state, "question(") || strings.Contains(state, "ready(") {
		t.Errorf("looking at how the permission stands is not only that:\n%s", state)
	}
	// What the administrator set up connects though the user may change nothing.
	at := -1
	for _, step := range []string{"isRunning()", "told ?: noted(context)", "restricted(context)", `"missing"`} {
		i := strings.Index(state, step)
		if i <= at {
			t.Errorf("%s comes too early, or is not there:\n%s", step, state)
		}
		at = i
	}
	for name, cond := range map[string]string{
		"LanflowControls.kt":    `if (resolved == "start" && needsVpnPermission(appCtx)) {`,
		"LanflowTileService.kt": `if (LanflowControls.needsVpnPermission(this) &&`,
	} {
		_, body, ok := strings.Cut(read(t, filepath.Join(kotlinDir, name)), cond)
		body, _, _ = strings.Cut(body, "return")
		if !ok || !strings.Contains(body, "connectOnceOpen(") || strings.Contains(body, `"start"`) {
			t.Errorf("%s without the permission:\n%s", name, body)
		}
	}
}
