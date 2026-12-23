package view

import (
	"os"
	"path/filepath"
	"testing"

	"lanflow/internal/view/env/envtest"
)

// TestTrayAndDialogDesign holds the tray panel and the shell's small dialogs
// to env's tokens and controls (DESIGN.md §8). The package as a whole is not
// checked yet, so their files are checked on their own.
func TestTrayAndDialogDesign(t *testing.T) {
	files, err := filepath.Glob("tray_panel*.go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range append(files, "feedback.go", "shell_update_dialog.go", "agents.go") {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), src, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	envtest.CheckDesign(t, dir)
}
