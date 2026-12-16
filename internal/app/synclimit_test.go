package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lanflow/internal/syncfile"
)

// sparse makes a file of size bytes without writing them.
func sparse(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
}

// TestSyncFileSizeLimit: a lanflow.yaml larger than maxSyncFile, which
// anyone who can write the sync folder may put there, is not read into
// memory.
func TestSyncFileSizeLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	big := filepath.Join(dir, syncfile.FileName)
	sparse(t, big, maxSyncFile+1)
	if _, err := readSyncFile(big); !errors.Is(err, errSyncFileTooLarge) {
		t.Fatalf("a file over the limit: %v", err)
	}
	ok := filepath.Join(dir, "ok.yaml")
	if err := os.WriteFile(ok, []byte("format: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := readSyncFile(ok); err != nil || string(b) != "format: 1\n" {
		t.Fatalf("a small file: %q, %v", b, err)
	}
	if _, err := readSyncFile(filepath.Join(dir, "missing.yaml")); !os.IsNotExist(err) {
		t.Fatalf("a missing file: %v", err)
	}
}

// TestDataFileSizeLimit: a file of data/ larger than maxDataFile is not
// read.
func TestDataFileSizeLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	big := filepath.Join(dir, "item.bin")
	sparse(t, big, maxDataFile+1)
	if _, err := (&Service{}).dataReadFile(big); err == nil {
		t.Fatal("a data file over the limit was read")
	}
}
