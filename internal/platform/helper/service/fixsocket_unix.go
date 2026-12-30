//go:build !windows && !linux

package service

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// fixSocket gives the socket base in dir to uid with mode 0600.
//
// dir (resolved at validation time) is walked without following symlinks
// and the entry is checked with fstatat(AT_SYMLINK_NOFOLLOW) to be a
// socket with a single link owned by root or uid; it is then changed with
// fchownat/fchmodat(AT_SYMLINK_NOFOLLOW), so a symlink is never followed.
//
// Residual risk: a socket cannot be opened on macOS (open(2) fails and
// there is no O_PATH), so unlike regular files there is no descriptor to
// check and modify atomically. Between the fstatat and the fchownat the
// user owning dir could swap the name for a hard link to a socket of
// another root service. The window is a few syscalls wide, the attacker
// must already be the installing user, and the post-check below detects a
// swap and reports it; it cannot undo it.
func fixSocket(dir, base string, uid int) error {
	dirfd, err := openDirNoFollow(dir)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	var before unix.Stat_t
	if err := unix.Fstatat(dirfd, base, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if err := checkSocket(&before, uid); err != nil {
		return err
	}
	if err := unix.Fchownat(dirfd, base, uid, -1, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if err := unix.Fchmodat(dirfd, base, 0o600, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	var after unix.Stat_t
	if err := unix.Fstatat(dirfd, base, &after, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Nlink != 1 {
		return fmt.Errorf("%w: 控制器套接字在修改期间被替换", errUnsafeFile)
	}
	return nil
}
