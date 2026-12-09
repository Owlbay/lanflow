//go:build windows

package app

import (
	"os"
	"path/filepath"
)

// portableDataSubdir is the folder beside the executable that holds the data
// of a portable copy: <exe dir>\data.
const portableDataSubdir = "data"

// portableDataDir returns the portable data directory on Windows — <exe
// dir>\data — and "" when the app must keep using fallback instead.
//
// A folder counts as a portable copy only when both hold:
//   - it is an installed copy, not a development or test build: the Mihomo
//     core (mihomo.exe) ships beside the executable;
//   - the app's own folder is writable: an install in Program Files or on a
//     read-only medium keeps its data in fallback (%APPDATA%\Lanflow).
//
// It makes nothing: the data folder is created by the migration (MoveDataDir),
// which would treat an existing folder as already migrated.
func portableDataDir(fallback string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	if !installedCopy(dir) {
		return ""
	}
	data := filepath.Join(dir, portableDataSubdir)
	if data == filepath.Clean(fallback) {
		return "" // never the same folder twice: no migration to do
	}
	if !writableDir(dir) {
		return ""
	}
	return data
}

// installedCopy reports whether dir is an installed copy of the app: the core
// binary ships there, while a development build or a test binary has none.
func installedCopy(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "mihomo.exe"))
	return err == nil && !st.IsDir()
}

// writableDir reports whether a file can be created in dir, leaving nothing
// behind. It is asked about the app's own folder — where the data folder is
// made — and must not make anything itself: a data folder that already exists
// is a data folder MoveDataDir would not migrate into.
func writableDir(dir string) bool {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}
