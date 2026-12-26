package envtest

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/view/env"
)

// Temp makes a new directory the temporary one, as a phone's app has its own,
// and returns it.
func Temp(t *testing.T) string {
	t.Helper()
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp) // Windows
	return temp
}

// WriteFile writes body to the file of these path elements, making its
// directory, and returns its path.
func WriteFile(t *testing.T, body string, elem ...string) string {
	t.Helper()
	path := filepath.Join(elem...)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Exists reports whether there is a file at path.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// ErrBad is what an import in a test answers for a file that holds Bad.
var ErrBad = errors.New("not a file to import")

// Bad is what a file holds that cannot be imported.
const Bad = "bad"

// Read is how the API of a test imports a file: it must be there, and must not
// hold Bad.
func Read(path string) error {
	b, err := os.ReadFile(path)
	if err == nil && string(b) == Bad {
		err = ErrBad
	}
	return err
}

// Pick is a file chosen in the system's dialog, for CheckImports.
type Pick struct {
	Where string // the device
	Path  string
	Gone  bool // the import must remove it
	Bad   bool // it holds Bad
}

// CheckImports runs an import of a page, with e's OpenDialog answering with
// files as phones, tablets and computers give them: the copies the system made
// for the app must be gone after it, whether it went well or not, and nothing
// else. run imports on the calling goroutine. e is a computer's afterwards.
func CheckImports(t *testing.T, e *env.Env, name string, run func(Pick)) {
	t.Helper()
	temp := Temp(t)
	users := t.TempDir()
	for _, body := range []string{"good", Bad} {
		for _, x := range []struct {
			form env.Form
			gone bool
			Pick
		}{
			{env.FormPhone, true, Pick{Where: "iPhone", Path: filepath.Join(temp, "com.lanflow.app-Inbox", name)}},
			{env.FormTablet, true, Pick{Where: "iPad", Path: filepath.Join(temp, "com.lanflow.app-Inbox", name)}},
			{env.FormPhone, true, Pick{Where: "Android", Path: filepath.Join(temp, "picked", "123", name)}},
			{env.FormPhone, false, Pick{Where: "phone, outside", Path: filepath.Join(users, name)}},
			{env.FormDesktop, false, Pick{Where: "computer", Path: filepath.Join(users, name)}},
			{env.FormDesktop, false, Pick{Where: "computer, in its temporary directory", Path: filepath.Join(temp, "com.lanflow.app-Inbox", name)}},
		} {
			pick := x.Pick
			pick.Gone, pick.Bad = x.gone, body == Bad
			WriteFile(t, body, pick.Path)
			beside := WriteFile(t, "another", temp, "com.lanflow.app-Inbox", "beside")
			e.SetForm(x.form)
			asked := 0
			e.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) { asked++; return []string{pick.Path}, nil }
			run(pick)
			if asked == 0 {
				t.Errorf("%s: did not ask for a file", pick.Where)
			}
			if Exists(pick.Path) == pick.Gone {
				t.Errorf("%s, a %s file: still there %v, want %v", pick.Where, body, !pick.Gone, !pick.Gone)
			}
			if !Exists(beside) {
				t.Errorf("%s, a %s file: took another one with it", pick.Where, body)
			}
			if pick.Gone && Exists(filepath.Join(temp, "picked", "123")) {
				t.Errorf("%s, a %s file: left its directory", pick.Where, body)
			}
		}
	}
	e.SetForm(env.FormDesktop)
}

// ShareCheck is a file of a page that phones and tablets share, for
// CheckShared.
type ShareCheck struct {
	Name string          // the file name suggested, a pattern of filepath.Match
	Run  func(fail bool) // makes it, on the calling goroutine, or fails to write it
}

// CheckShared runs x on a phone, a tablet and a computer. On the first two the
// file must stay while another app may read it, until the next one is made,
// and one that could not be written not at all. A computer's files stay, and do
// not come up by themselves: a button of the capsule shows them (CheckExport).
func CheckShared(t *testing.T, e *env.Env, x ShareCheck) {
	t.Helper()
	temp := Temp(t)
	socket := WriteFile(t, "", temp, "lanflow-501.sock")
	left := func() (dirs []string) {
		all, _ := filepath.Glob(filepath.Join(temp, "save*"))
		return all
	}
	for form, device := range map[env.Form]string{env.FormPhone: "phone", env.FormTablet: "tablet", env.FormDesktop: "computer"} {
		var made, shown []string
		e.SetForm(form)
		e.SaveDialog = func(o mygo.SaveDialogOptions) (string, error) { // as MyGo does on phones
			if ok, _ := filepath.Match(x.Name, o.DefaultPath); !ok {
				t.Errorf("%s: suggested %q", device, o.DefaultPath)
			}
			dir, err := os.MkdirTemp("", "save")
			if err != nil {
				return "", err
			}
			made = append(made, filepath.Join(dir, o.DefaultPath))
			return made[len(made)-1], nil
		}
		e.ShowFile = func(path string) {
			if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
				t.Errorf("%s: shows %s: %v", device, path, err)
			}
			shown = append(shown, path)
		}
		x.Run(false)
		x.Run(false)
		want := made
		if form == env.FormDesktop {
			want = nil
		}
		if len(made) != 2 || !slices.Equal(shown, want) {
			t.Fatalf("%s: made %q, shows %q", device, made, shown)
		}
		if !Exists(made[1]) {
			t.Errorf("%s: the file is gone before anyone can have read it", device)
		}
		if gone := !Exists(made[0]); gone != (form != env.FormDesktop) {
			t.Errorf("%s: the file before it is gone: %v", device, gone)
		}
		x.Run(true)
		if len(made) != 3 || len(shown) != len(want) {
			t.Errorf("%s: failed, but made %q and shows %q", device, made, shown)
		}
		if dirs := left(); form != env.FormDesktop && len(dirs) != 0 {
			t.Errorf("%s: left behind %q", device, dirs)
		}
		for _, d := range left() {
			os.RemoveAll(d)
		}
	}
	if !Exists(socket) {
		t.Error("the core's socket is gone")
	}
	e.SetForm(env.FormDesktop)
}
