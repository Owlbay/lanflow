//go:build darwin

package app

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// platformICloudPending reports whether fi is a file iCloud Drive has
// evicted on macOS and iOS: it keeps its name but holds no data (APFS
// dataless), and reading it would wait for the download.
func platformICloudPending(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Flags&unix.SF_DATALESS != 0
}
