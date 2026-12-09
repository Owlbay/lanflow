//go:build windows

package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPortableDataDirSkipsDevelopmentBuilds checks the guard that keeps the
// portable data directory to real installs: a test binary has no mihomo.exe
// beside it, so the conventional folder stays in use.
func TestPortableDataDirSkipsDevelopmentBuilds(t *testing.T) {
	fallback := filepath.Join(t.TempDir(), "Roaming", "Lanflow")
	if got := portableDataDir(fallback); got != "" {
		t.Fatalf("portableDataDir = %q, want \"\" for a build without the core beside it", got)
	}
}

// TestWritableDirLeavesNothingBehind is the regression test for the write probe:
// it used to create the data folder, which the migration then read as "already
// migrated" and never moved the old settings into.
func TestWritableDirLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	if !writableDir(dir) {
		t.Fatal("a fresh temporary directory should be writable")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the write probe left %d entries behind", len(entries))
	}
	if writableDir(filepath.Join(dir, "missing")) {
		t.Fatal("a missing directory is not writable")
	}
}
