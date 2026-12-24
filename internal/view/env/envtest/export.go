package envtest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// ExportCheck is an export of a page, for CheckExport.
type ExportCheck struct {
	Name string   // the file name suggested, a pattern of filepath.Match
	Has  []string // what the file holds
	Run  func()   // exports, on the calling goroutine
	// Note is what a computer says of the file at path; nil is 「已导出到」
	// and its name.
	Note func(path string) string
}

// CheckExport runs an export of e's page on a phone, a tablet and a computer.
// On the first two the system must be handed the whole file, the user told
// its name or why it failed, or nothing when they cancel, and no copy be left
// in the temporary directory. A computer asks for the place first and writes
// the file there. e is a computer's afterwards, its toasts and dialogs the
// check's.
func CheckExport(t *testing.T, e *env.Env, x ExportCheck) {
	t.Helper()
	var toasts []string
	e.Toast = func(msg string, bad bool) {
		if bad {
			msg = "error: " + msg
		}
		toasts = append(toasts, msg)
	}
	e.Run = func(job func() error, ok string) {
		if err := job(); err != nil {
			e.Toast(err.Error(), true)
		} else if ok != "" {
			e.Toast(ok, false)
		}
	}
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp) // Windows
	holds := func(where, path string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v", where, err)
		}
		for _, s := range x.Has {
			if !strings.Contains(string(b), s) {
				t.Errorf("%s: the file lacks %q: %q", where, s, b)
			}
		}
	}
	says := func(where string, want ...string) {
		t.Helper()
		if strings.Join(toasts, "|") != strings.Join(want, "|") {
			t.Errorf("%s: toasts %q, want %q", where, toasts, want)
		}
	}

	for form, device := range map[env.Form]string{env.FormPhone: "phone", env.FormTablet: "tablet"} {
		e.SetForm(form)
		e.SaveDialog = func(mygo.SaveDialogOptions) (string, error) {
			t.Errorf("%s: asked for a path, of which it has none", device)
			return "", nil
		}
		for _, o := range []struct {
			name, saved string
			says        string // "" is the name suggested
			err         error
		}{
			{"saved on Android", "content://documents/document/41", "", nil},
			{"saved on iOS", "/private/var/Files/renamed.x", "renamed.x", nil},
			{"canceled", "", "", nil},
			{"failed", "", "", errors.New("no room")},
		} {
			where := device + ", " + o.name
			name := ""
			toasts = nil
			e.SaveCopy = func(path, suggested string) (string, error) {
				name = suggested
				if ok, _ := filepath.Match(x.Name, name); !ok || filepath.Dir(filepath.Dir(path)) != temp {
					t.Errorf("%s: handed over %s as %q", where, path, name)
				}
				holds(where, path)
				copyAside(t, path) // as MyGo does on iOS
				return o.saved, o.err
			}
			x.Run()
			switch {
			case name == "":
				t.Errorf("%s: nothing was handed to the system", where)
			case o.err != nil:
				says(where, "error: no room")
			case o.saved == "":
				says(where)
			case o.says != "":
				says(where, exportedTo(o.says))
			default:
				says(where, exportedTo(name))
			}
			if left, err := os.ReadDir(temp); err != nil || len(left) > 0 {
				t.Errorf("%s: left behind %v, %v", where, left, err)
			}
		}
	}

	e.SetForm(env.FormDesktop)
	e.SaveCopy = func(path, _ string) (string, error) {
		t.Errorf("computer: a copy of %s was handed over", path)
		return "", nil
	}
	picked := ""
	e.SaveDialog = func(o mygo.SaveDialogOptions) (string, error) {
		if ok, _ := filepath.Match(x.Name, o.DefaultPath); !ok || o.Title == "" {
			t.Errorf("computer: asked with %+v", o)
		}
		return picked, nil
	}
	toasts = nil
	x.Run()
	says("computer, canceled")
	dir, ext := t.TempDir(), filepath.Ext(x.Name)
	for _, typed := range []string{"typed", "whole" + ext} { // without the extension, and with it
		toasts = nil
		picked = filepath.Join(dir, typed)
		x.Run()
		path := filepath.Join(dir, strings.TrimSuffix(typed, ext)+ext)
		holds("computer", path)
		if x.Note != nil {
			says("computer", x.Note(path))
		} else {
			says("computer", exportedTo(filepath.Base(path)))
		}
	}
}

func exportedTo(name string) string { return i18n.Tf("已导出到 %s", name) }

// copyAside copies the file at path, its time too, into a new directory next
// to its own.
func copyAside(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return // said already
	}
	dir, err := os.MkdirTemp("", "copy")
	if err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, filepath.Base(path))
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(to, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
}
