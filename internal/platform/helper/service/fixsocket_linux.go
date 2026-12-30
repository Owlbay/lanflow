//go:build linux

package service

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// fixSocket gives the socket base in dir to uid with mode 0600.
//
// On Linux, opening the socket with O_PATH|O_NOFOLLOW pins its inode in fd so
// fstat, fchownat(AT_EMPTY_PATH), and chmod(/proc/self/fd/<fd>) all operate on
// the exact same object without a TOCTOU window and without requiring
// fchmodat2(2) (which is Linux 6.6+ only).
func fixSocket(dir, base string, uid int) error {
	dirfd, err := openDirNoFollow(dir)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	fd, err := unix.Openat(dirfd, base, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if err := checkSocket(&st, uid); err != nil {
		return err
	}
	if err := unix.Fchownat(fd, "", uid, -1, unix.AT_EMPTY_PATH); err != nil {
		return err
	}
	return os.Chmod(fmt.Sprintf("/proc/self/fd/%d", fd), 0o600)
}
