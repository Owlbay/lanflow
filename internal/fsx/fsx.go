// Package fsx holds the file-system helpers shared by the stores: an atomic
// file write that survives a crash at any point (the old content or the new
// one, never a mix or an empty file).
package fsx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

// WriteFile atomically replaces path with data: the data goes to a uniquely
// named temp file in the same directory, which is synced, given perm and
// renamed over path; the directory is synced afterwards so the rename
// itself is durable. Concurrent writers never share a temp file: the last
// rename wins and every reader sees one complete version.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return Write(path, perm, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Write is WriteFile with the content produced by fill, which writes into
// the temp file (stream large content without building it in memory).
func Write(path string, perm os.FileMode, fill func(io.Writer) error) error {
	tmp, err := CreateTemp(path, perm)
	if err != nil {
		return err
	}
	name := tmp.Name()
	if err := fill(tmp); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	return Commit(tmp, path)
}

// CreateTemp creates an empty temp file next to path (making the directory
// when missing) with mode perm. Hand it to Commit to move it into place, or
// close and remove it to give up.
func CreateTemp(path string, perm os.FileMode) (*os.File, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	hideTempFile(f.Name())
	return f, nil
}

// Commit syncs and closes f (from CreateTemp) and renames it over path. On
// any error the temp file is removed and path is left as it was.
func Commit(f *os.File, path string) error {
	name := f.Name()
	if err := Sync(f); err != nil {
		f.Close()
		os.Remove(name)
		return fmt.Errorf("sync %s: %w", filepath.Base(path), err)
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return fmt.Errorf("close %s: %w", filepath.Base(path), err)
	}
	if err := Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	unhideFile(path)
	return nil
}

// Rename renames oldpath over newpath (replacing it) and syncs the
// directory of newpath so the rename survives a crash.
func Rename(oldpath, newpath string) error {
	err := retryBusy(func() error {
		err := os.Rename(oldpath, newpath)
		if err != nil && isReadOnlyDest(newpath) && isAccessDenied(err) {
			return nonRetryable{err}
		}
		return err
	})
	if err != nil {
		var nr nonRetryable
		if errors.As(err, &nr) {
			return nr.err
		}
		return err
	}
	SyncDir(filepath.Dir(newpath))
	return nil
}

type nonRetryable struct{ err error }

func (e nonRetryable) Error() string { return e.err.Error() }

func isAccessDenied(err error) bool {
	var e syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &e) && e == 5
}

// noFlush leaves the flushes to disk out (SkipFlush).
var noFlush bool

// SkipFlush leaves out the flushes to disk from now on. For a TestMain alone:
// only a power cut tells a file that was flushed from one that was not, and
// tests that write many small files spend most of their time waiting for it.
func SkipFlush() { noFlush = true }

// Sync flushes f to disk.
func Sync(f *os.File) error {
	if noFlush {
		return nil
	}
	return f.Sync()
}

// SyncDir flushes a directory's entries to disk. Best effort: not every
// platform supports it (Windows cannot open a directory for sync), and the
// data itself is already synced.
func SyncDir(dir string) {
	if runtime.GOOS == "windows" || noFlush {
		return
	}
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	d.Close()
}

// busyWait is how long retryBusy keeps trying, and busyStep the longest
// pause between tries. Under contention (several writers and readers of
// one file on a loaded machine) half a second was not always enough.
const (
	busyWait = 3 * time.Second
	busyStep = 50 * time.Millisecond
)

// retryBusy runs op again for a while when Windows reports the file busy:
// a rename over a file fails while a reader has it open, and opening fails
// while it is being replaced. It backs off from 1 ms to busyStep and gives
// up after busyWait. Elsewhere op runs once.
func retryBusy(op func() error) error {
	err := op()
	if err == nil || !busy(err) {
		return err
	}
	deadline := time.Now().Add(busyWait)
	for d := time.Millisecond; err != nil && busy(err) && time.Now().Before(deadline); d = min(d*2, busyStep) {
		time.Sleep(d)
		err = op()
	}
	return err
}

// busy: ERROR_ACCESS_DENIED (5) or ERROR_SHARING_VIOLATION (32) on Windows.
func busy(err error) bool {
	var e syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &e) && (e == 5 || e == 32)
}
