package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"lanflow/internal/i18n"
)

// Why Lanflow reaches the local network is said by the system in one language:
// Info.plist has the English, the .lproj of each language its own.
func TestLocalNetworkUsageByLanguage(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var cfg struct {
		MacOS, IOS struct{ InfoPlist map[string]any }
	}
	if err := json.Unmarshal([]byte(read("mygo.json")), &cfg); err != nil {
		t.Fatal(err)
	}
	const key = "NSLocalNetworkUsageDescription"
	english, _ := cfg.MacOS.InfoPlist[key].(string)
	if english == "" || cfg.IOS.InfoPlist[key] != english || strings.IndexFunc(english, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
		t.Errorf("mygo.json: macOS %q, iOS %q", english, cfg.IOS.InfoPlist[key])
	}
	entry := regexp.MustCompile(`(?m)^"` + key + `" = "(.+)";$`)
	for lang, dir := range map[string]string{i18n.ZH: "zh-Hans", i18n.EN: "en", i18n.JA: "ja", i18n.KO: "ko"} {
		m := entry.FindStringSubmatch(read("resources/darwin/" + dir + ".lproj/InfoPlist.strings"))
		if m == nil {
			t.Errorf("%s: no %s", lang, key)
		} else if lang == i18n.EN && m[1] != english {
			t.Errorf("mygo.json has %q, and %s %q", english, dir, m[1])
		}
	}
	// MyGo takes no .lproj for iOS: the build copies the lines into the app.
	if !strings.Contains(read("scripts/build-ios.sh"), key) {
		t.Error("scripts/build-ios.sh does not put the .lproj into the iOS app")
	}
}
