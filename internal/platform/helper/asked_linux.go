//go:build linux && !android

package helper

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// commandRuns reports whether the user has agreed in the prompt of the pkexec
// that runs as pid: it is root from then on, and becomes the command. When the
// caller is already root there is no prompt, so the command is running.
var commandRuns = func(pid int, _ time.Time) bool {
	if os.Geteuid() == 0 {
		return true
	}
	return errors.Is(unix.Kill(pid, 0), unix.EPERM)
}
