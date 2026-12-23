package rules

import (
	"strings"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
)

// TestTestResultEnglish: in the result of a test 命中 is a verb, not the title
// of the column of hits.
func TestTestResultEnglish(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	for lang, verb := range map[string]string{i18n.ZH: "命中", i18n.EN: "hit"} {
		i18n.SetLang(lang)
		e, _ := testEnv(fake.NewInstant())
		p := New(e)
		tt := newTester(p, 1000, 800)
		p.testOpen, p.testHost = true, "www.google.com"
		p.runTest()
		tt.Frame()
		tt.Frame()
		line := strings.Join(tt.Texts(), " ")
		if !strings.Contains(line, "www.google.com "+verb+" ") {
			t.Errorf("%s: %q", lang, tt.Texts())
		}
	}
}
