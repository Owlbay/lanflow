package rpc

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func sockPeerUID(fd int) (int, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return int(cred.Uid), nil
}

// sockPeerPID is the process that connected (SO_PEERCRED).
func sockPeerPID(fd int) (int, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return int(cred.Pid), nil
}

// pidExe is the executable of pid (/proc/<pid>/exe). A binary replaced
// on disk while it runs (an update) reads as "<path> (deleted)".
func pidExe(pid int) (string, error) {
	p, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(p, " (deleted)"), nil
}

// startedExe is the path pid was started from (argv[0]; Lanflow starts its
// processes by absolute path), known also when that file was moved away
// and deleted. The process chooses it, so it does not identify a peer.
func startedExe(pid int) (string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return "", err
	}
	arg0, _, _ := strings.Cut(string(b), "\x00")
	return arg0, nil
}
