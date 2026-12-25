package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/i18n"
)

// TestStartLanguage: a store that cannot be opened is reported in the
// language of the settings, which load only after it.
func TestStartLanguage(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, c := range []struct{ settings, system, want string }{
		{"", "en", "en"},
		{"", "zh", "zh"},
		{`{"Language":"en"}`, "zh", "en"},
		{`{"Language":"zh"}`, "en", "zh"},
		{`{}`, "en", "zh"},
		{`{broken`, "en", "zh"},
	} {
		dir := t.TempDir()
		if c.settings != "" {
			if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(c.settings), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := startLanguage(Options{DataDir: dir, Language: c.system}); got != c.want {
			t.Errorf("settings %q, system %s: %s, want %s", c.settings, c.system, got, c.want)
		}
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewService(Options{DataDir: dir, LogDir: dir, CacheDir: dir, Language: "en"})
	if err == nil || !strings.Contains(err.Error(), "The subscription index") {
		t.Errorf("broken index: %v", err)
	}
}
