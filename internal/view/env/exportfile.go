package env

import (
	"os"
	"path"
	"path/filepath"

	"github.com/egoist/mygo"

	"lanflow/internal/i18n"
)

// Export is a file the user saves where they choose (Env.Export).
type Export struct {
	Title   string // the title of a desktop's save dialog
	Name    string // the file name suggested, with its extension
	Filters []mygo.FileFilter
	// Write writes the file at path, off the UI thread.
	Write func(path string) error
	// Note is what a desktop says of the file saved at path; nil is
	// 「已导出到」 and its name, which a phone always says.
	Note func(path string) string
	// Done, if set, runs once the export is over, whatever came of it.
	Done func()
}

func (x Export) done() {
	if x.Done != nil {
		x.Done()
	}
}

// Export has the user save x. A desktop asks for the place, then writes the
// file there. Phones and tablets give an app no path of the user's folders:
// the file is made in the app's temporary directory, handed to the system's
// picker, and removed whatever comes of it, as it may hold credentials. The
// system's dialog blocks, so call it on its own goroutine.
func (e *Env) Export(x Export) {
	if PhoneUI && e.Mobile {
		e.exportCopy(x)
		return
	}
	save := e.SaveDialog
	if save == nil {
		save = mygo.Dialog.Save
	}
	path, err := save(mygo.SaveDialogOptions{Title: x.Title, DefaultPath: x.Name, Filters: x.Filters})
	if err != nil || path == "" {
		x.done()
		return
	}
	if filepath.Ext(path) == "" {
		path += filepath.Ext(x.Name)
	}
	note := exportedTo(filepath.Base(path))
	if x.Note != nil {
		note = x.Note(path)
	}
	e.Run(func() error {
		defer x.done()
		return x.Write(path)
	}, note)
}

func exportedTo(name string) string { return i18n.Tf("已导出到 %s", name) }

// exportCopy is Export on phones and tablets.
func (e *Env) exportCopy(x Export) {
	var saved string
	e.Then(func() (err error) {
		saved, err = e.saveCopy(x)
		return err
	}, func(err error) {
		defer x.done()
		switch {
		case err != nil:
			e.Toast(err.Error(), true)
		case path.IsAbs(saved): // iOS, a path with slashes: the user may have renamed it
			e.Toast(exportedTo(path.Base(saved)), false)
		case saved != "": // Android: a content URI; "" is a cancel
			e.Toast(exportedTo(x.Name), false)
		}
	})
}

// saveCopy makes the file, has the user choose where a copy goes and
// returns where that is, "" when they cancel.
func (e *Env) saveCopy(x Export) (string, error) {
	dir, err := os.MkdirTemp("", "lanflow-export")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, x.Name)
	if err := x.Write(tmp); err != nil {
		return "", err
	}
	defer removeCopies(tmp)
	save := e.SaveCopy
	if save == nil {
		save = mygo.Dialog.SaveCopy
	}
	return save(tmp, x.Name)
}

// removeCopies removes the copy MyGo's SaveCopy makes on iOS to hand over, and
// leaves behind: in another directory of the temporary one, with the name and
// the time of the file at path.
func removeCopies(path string) {
	made, err := os.Stat(path)
	if err != nil {
		return
	}
	same, _ := filepath.Glob(filepath.Join(os.TempDir(), "*", filepath.Base(path)))
	for _, f := range same {
		if fi, err := os.Stat(f); err == nil && fi.Size() == made.Size() && fi.ModTime().Equal(made.ModTime()) {
			os.RemoveAll(filepath.Dir(f))
		}
	}
}
