//go:build linux && !android

package helper

import (
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// commandRuns reports whether the user has agreed in the prompt of the pkexec
// that runs as pid: it is root from then on, and becomes the command.
var commandRuns = func(pid int, _ time.Time) bool { return errors.Is(unix.Kill(pid, 0), unix.EPERM) }
