//go:build linux

package service

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

func systemProcs() procs {
	return procs{
		exePath: exePath,
		alive:   pidAlive,
		signal:  syscall.Kill,
		grace:   StopGrace,
		poll:    100 * time.Millisecond,
	}
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// exePath returns the executable path of process pid from /proc/<pid>/exe.
// Linux appends " (deleted)" when the binary on disk has been replaced
// during an upgrade; stripping it lets callers still recognize our process.
func exePath(pid int) (string, error) {
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(target, " (deleted)"), nil
}
