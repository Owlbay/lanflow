//go:build !windows

package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenDir(t *testing.T) {
	for mode, want := range map[os.FileMode]os.FileMode{
		0o700:                 0o755,
		0o700 | os.ModeSticky: 0o755 | os.ModeSticky,
		0o755:                 0o755,
		0o1777 & os.ModePerm:  0o777,
	} {
		dir := filepath.Join(t.TempDir(), "d")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if err := openDir(dir); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode() &^ os.ModeDir; got != want {
			t.Errorf("%v became %v, want %v", mode, got, want)
		}
	}
	if err := openDir(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("no error for a directory that is not there")
	}
}
