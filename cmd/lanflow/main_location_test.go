package main

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"lanflow/internal/i18n"
)

// macOS asks for the location without a word, or not at all, when the bundle
// does not say what it is for and, signed for the notary, does not claim it.
func TestLocationDeclared(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var cfg struct {
		MacOS struct {
			Entitlements string
			InfoPlist    map[string]any
		}
	}
	if err := json.Unmarshal([]byte(read("mygo.json")), &cfg); err != nil {
		t.Fatal(err)
	}
	if ent := read(cfg.MacOS.Entitlements); !regexp.MustCompile(`<key>com\.apple\.security\.personal-information\.location</key>\s*<true/>`).MatchString(ent) {
		t.Errorf("%s does not claim the location", cfg.MacOS.Entitlements)
	}
	entry := regexp.MustCompile(`(?m)^"(\w+)" = "(.+)";$`)
	for lang, dir := range map[string]string{i18n.ZH: "zh-Hans", i18n.EN: "en", i18n.JA: "ja", i18n.KO: "ko"} {
		says := map[string]string{}
		for _, m := range entry.FindAllStringSubmatch(read("resources/darwin/"+dir+".lproj/InfoPlist.strings"), -1) {
			says[m[1]] = m[2]
		}
		for _, key := range []string{"NSLocationUsageDescription", "NSLocationWhenInUseUsageDescription"} {
			if !strings.Contains(says[key], "Wi-Fi") {
				t.Errorf("%s: %s is %q", lang, key, says[key])
			}
			if lang == i18n.EN && says[key] != cfg.MacOS.InfoPlist[key] {
				t.Errorf("mygo.json has %q for %s, and %s %q", cfg.MacOS.InfoPlist[key], key, dir, says[key])
			}
		}
	}
	if !strings.Contains(read("internal/platform/tunnel/iosvpn/mygo-plugin.json"), `"com.apple.developer.networking.wifi-info": true`) {
		t.Error("iOS does not claim the name of the Wi-Fi network")
	}
}
