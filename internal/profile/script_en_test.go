package profile

import (
	"strings"
	"testing"
	"unicode"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// TestErrorsInEnglish: with English shown, what a bad subscription, override
// or script reports holds no Chinese, the texts the script guard throws from
// JavaScript included.
func TestErrorsInEnglish(t *testing.T) {
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	check := func(where string, err error, want string) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", where)
			return
		}
		if strings.ContainsFunc(err.Error(), func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("%s: Chinese in English: %q", where, err)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %q does not say %q", where, err, want)
		}
	}
	check("subscription", checkYAML([]byte("a: 1")), "proxies and proxy-providers are missing")
	check("anchors", errAliasBomb, "YAML anchors")
	for _, l := range []Layer{
		{Name: layerGlobal, Text: "- a"},
		{Name: layerSubOverride, Text: "a: ["},
		{Name: "My", Text: "- a"},
		{Name: layerGlobal, Type: model.OverrideJS, Text: "function main(c) { return 1; }"},
	} {
		want := l.Name + ": "
		switch l.Name {
		case layerGlobal:
			want = "Global Override: "
		case layerSubOverride:
			want = "Subscription Override: "
		}
		_, err := compose(Input{Subscription: []byte("proxies: []\n"), Overrides: []Layer{l}})
		check(l.Name, err, want)
	}
	for body, want := range map[string]string{
		`"a".repeat(2 ** 30)`:         "The string is too long (limit: 16777216)",
		`new ArrayBuffer(2 ** 40)`:    "ArrayBuffer is too large (limit: 67108864 bytes)",
		`"a".padEnd(Symbol("x"))`:     "",
		`"a".replaceAll(/a/, "b")`:    "replaceAll needs a global regular expression",
		`Array.from({length: 2**30})`: "The array is too large",
	} {
		_, err := applyScript("function main(c) { "+body+"; return c; }", "p", mapNode("a", strNode("1")), func(string) {})
		check(body, err, want)
	}
}
