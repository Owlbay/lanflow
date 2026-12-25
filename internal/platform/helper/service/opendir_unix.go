//go:build !windows

package service

import "os"

// openDir lets every user into dir, which keeps its other bits. The app runs
// the installer with umask 077, so a helperDir it is the first to create
// comes out as root's alone, and the app could not compare its core with the
// helper's copy (helper.CheckCore). Nothing in there is secret.
func openDir(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode()&0o055 == 0o055 {
		return err
	}
	return os.Chmod(dir, fi.Mode()|0o055)
}
