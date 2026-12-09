package app

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFile makes dir/file with content, creating dir.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// wantFile fails unless path holds content.
func wantFile(t *testing.T, path, content string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != content {
		t.Fatalf("%s = %q, want %q", path, got, content)
	}
}

// TestMoveDataDirMovesTheTree is the same-volume path: one rename, the old
// directory gone, nested files intact.
func TestMoveDataDirMovesTheTree(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "Roaming", "Lanflow"), filepath.Join(dir, "app", "data")
	writeFile(t, filepath.Join(from, "settings.json"), `{"mixedPort":7890}`)
	writeFile(t, filepath.Join(from, "core", "runtime.yaml"), "mode: rule\n")
	if err := MoveDataDir(from, to); err != nil {
		t.Fatalf("MoveDataDir: %v", err)
	}
	wantFile(t, filepath.Join(to, "settings.json"), `{"mixedPort":7890}`)
	wantFile(t, filepath.Join(to, "core", "runtime.yaml"), "mode: rule\n")
	if exists(from) {
		t.Fatalf("%s should be gone after the move", from)
	}
}

// TestMoveDataDirKeepsAnExistingTarget: a data directory that is already there
// is never merged over — the old one stays as it is.
func TestMoveDataDirKeepsAnExistingTarget(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	writeFile(t, filepath.Join(from, "settings.json"), "old")
	writeFile(t, filepath.Join(to, "settings.json"), "new")
	if err := MoveDataDir(from, to); err != nil {
		t.Fatalf("MoveDataDir: %v", err)
	}
	wantFile(t, filepath.Join(to, "settings.json"), "new")
	wantFile(t, filepath.Join(from, "settings.json"), "old")
}

// TestMoveDataDirMakesAMissingTarget: a first run with nothing to move still
// makes the data directory, so the settings row shows a real path.
func TestMoveDataDirMakesAMissingTarget(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "app", "data")
	if err := MoveDataDir(filepath.Join(dir, "nope"), to); err != nil {
		t.Fatalf("MoveDataDir: %v", err)
	}
	if st, err := os.Stat(to); err != nil || !st.IsDir() {
		t.Fatalf("target not created: %v", err)
	}
}

// TestMoveDataDirSamePath moves nothing.
func TestMoveDataDirSamePath(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "settings.json"), "x")
	if err := MoveDataDir(dir, dir); err != nil {
		t.Fatalf("MoveDataDir: %v", err)
	}
	wantFile(t, filepath.Join(dir, "settings.json"), "x")
}

// TestCopyThenRemoveIsTheCrossVolumePath checks the copy step on its own: the
// tree arrives whole and the source is removed.
func TestCopyThenRemoveIsTheCrossVolumePath(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	writeFile(t, filepath.Join(from, "lanflow.yaml"), "format: 1\n")
	writeFile(t, filepath.Join(from, "overrides", "a.yaml"), "a: 1\n")
	if err := copyThenRemove(from, to); err != nil {
		t.Fatalf("copyThenRemove: %v", err)
	}
	wantFile(t, filepath.Join(to, "lanflow.yaml"), "format: 1\n")
	wantFile(t, filepath.Join(to, "overrides", "a.yaml"), "a: 1\n")
	if exists(from) {
		t.Fatalf("%s should be gone after the copy", from)
	}
	if exists(to + ".migrating") {
		t.Fatalf("the temporary directory should not stay behind")
	}
}
