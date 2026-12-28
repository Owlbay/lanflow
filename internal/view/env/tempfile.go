package env

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"lanflow/internal/model"
)

// On phones and tablets the system hands files to an app, and takes them from
// it, as copies in the app's temporary directory, which nothing else empties
// (MyGo's Host.swift and HostImpl.kt). They may hold links, credentials and
// logs:
//
//	save<n>/<name>         a file written to be shared (Dialog.Save)
//	<app ID>-Inbox/<name>  a file chosen to be read (Dialog.Open), on iOS
//	picked/<n>/<name>      the same on Android
//	<UUID>/<name>          the copy of a file being saved (Dialog.SaveCopy), on iOS
//	lanflow-export<n>/     that file itself (Env.Export)
//
// On Android the directory is also the app's cache, and holds the core's
// socket and the app's updates. On a computer all these paths are the user's
// own files, and nothing here removes any.

// shared holds the files handed to the share sheet since the app started.
type shared struct {
	mu    sync.Mutex
	paths []string
}

// Open is mygo.Dialog.Open. The caller gives the file to DropTemp once it has
// read it, or is not going to.
func (e *Env) Open(o mygo.OpenDialogOptions) ([]string, error) {
	if e.OpenDialog != nil {
		return e.OpenDialog(o)
	}
	return mygo.Dialog.Open(o)
}

// SaveToShow is mygo.Dialog.Save for a file that ShowSaved then shows, or that
// DropTemp gets when it could not be written. Phones and tablets answer at once
// with a temporary path. The share sheet does not say when the other app has
// read the file, so it stays until the next one is made: here, or at the next
// start (CleanTemp).
func (e *Env) SaveToShow(o mygo.SaveDialogOptions) (string, error) {
	e.shared.mu.Lock()
	last := e.shared.paths
	e.shared.paths = nil
	e.shared.mu.Unlock()
	for _, path := range last {
		e.DropTemp(path)
	}
	if e.SaveDialog != nil {
		return e.SaveDialog(o)
	}
	return mygo.Dialog.Save(o)
}

// ShowSaved shows the file at path, from SaveToShow, in the file manager; on
// phones and tablets it opens the share sheet with it.
func (e *Env) ShowSaved(path string) {
	if PhoneUI && e.Mobile {
		e.shared.mu.Lock()
		e.shared.paths = append(e.shared.paths, path)
		e.shared.mu.Unlock()
	}
	if e.ShowFile != nil {
		e.ShowFile(path)
		return
	}
	RevealInFolder(path)
}

// UsedTemp is DropTemp after a job on the file at path, which ended with err:
// where the user is asked first, the same job needs it again.
func (e *Env) UsedTemp(path string, err error) {
	if !AsksFirst(err) {
		e.DropTemp(path)
	}
}

// DropTemp removes the copy at path that the system made for the app, or the
// app for the system. It does nothing on a computer, nor to a file outside the
// temporary directory.
func (e *Env) DropTemp(path string) {
	if !PhoneUI || !e.Mobile || path == "" {
		return
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return
	}
	in, err := filepath.Rel(temp, dir)
	if err != nil || in == "." || !filepath.IsLocal(in) {
		return // the user's own, or straight in the directory, as the core's socket
	}
	file := filepath.Join(dir, filepath.Base(path))
	if fi, err := os.Lstat(file); err == nil && !fi.Mode().IsRegular() {
		return
	}
	os.Remove(file)
	if !strings.HasSuffix(dir, inboxSuffix) { // the system's own
		os.Remove(dir) // made for this file; one that holds more stays
	}
}

// CanUpdate reports whether s can be updated here. Updating a subscription that
// came from a file reads the file again; on phones and tablets that was the
// copy DropTemp has removed.
func (e *Env) CanUpdate(s model.Subscription) bool {
	return !e.Mobile || s.Source != "file"
}

const inboxSuffix = "-Inbox"

var (
	madeDir = regexp.MustCompile(`^(save|lanflow-export|lanflow-pack)[0-9]+$`) // lanflow-pack in earlier versions
	uuidDir = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)
)

// CleanTemp removes the temporary files the last run left behind on a phone or
// a tablet. Call it at the start, before anything makes new ones.
func CleanTemp() {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		cleanTemp(os.TempDir())
	}
}

func cleanTemp(temp string) {
	entries, _ := os.ReadDir(temp)
	for _, d := range entries {
		name, dir := d.Name(), filepath.Join(temp, d.Name())
		switch {
		case !d.IsDir(): // nor a link to one
		case madeDir.MatchString(name), uuidDir.MatchString(name) && holdsExport(dir):
			os.RemoveAll(dir)
		case name == "picked", strings.HasSuffix(name, inboxSuffix):
			files, _ := os.ReadDir(dir)
			for _, f := range files {
				os.RemoveAll(filepath.Join(dir, f.Name()))
			}
		}
	}
}

// holdsExport reports whether dir holds a file of the app's and nothing else:
// iOS may name directories of its own as MyGo does.
func holdsExport(dir string) bool {
	files, err := os.ReadDir(dir)
	return err == nil && len(files) == 1 && files[0].Type().IsRegular() && strings.HasPrefix(files[0].Name(), "lanflow")
}
