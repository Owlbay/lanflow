package settings

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// TestOverridePlaceholder: the editor shows the first line alone of its
// placeholder, so that has to say it all.
func TestOverridePlaceholder(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		for _, typ := range []string{model.OverrideYAML, model.OverrideJS} {
			d := overrideDialog{state: &editor.State{Buffer: editor.NewBuffer("")}}
			d.setOverrideType(typ)
			if s := d.state.Placeholder; s == "" || strings.Contains(s, "\n") {
				t.Errorf("%v, %v: %q", lang, typ, s)
			}
		}
	}
}
