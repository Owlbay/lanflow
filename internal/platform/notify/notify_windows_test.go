package notify

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/winrt"
)

// None of these shows a notification or touches the user's own shortcuts.

// TestToast: Windows takes the content, and gives the toast its names.
func TestToast(t *testing.T) {
	n := Note{Key: "sub-config:1", Title: `"</text>` + "\x00&", Body: "一\n二", Silent: true}
	type names struct{ tag, group string }
	got, err := ask(t.Context(), func() (names, error) {
		toast, err := newToast(n)
		if err != nil {
			return names{}, err
		}
		defer toast.Release()
		t2, err := toast.Query(&iidToast2)
		if err != nil {
			return names{}, err
		}
		defer t2.Release()
		tag, err1 := t2.String(toastTag)
		group, err2 := t2.String(toastGroup)
		return names{tag, group}, errors.Join(err1, err2)
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := (names{tag(n.Key), group}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// TestNotInUse: without the shortcut everything is left to the balloons.
func TestNotInUse(t *testing.T) {
	if done, err := Show(t.Context(), Note{Key: "conn", Title: "x"}); done || err != nil {
		t.Errorf("Show: %v, %v", done, err)
	}
	if err := Remove(t.Context(), "conn"); err != nil {
		t.Errorf("Remove: %v", err)
	}
	if set, ok := Setting(t.Context()); ok {
		t.Errorf("Setting: %v", set)
	}
}

// TestMark: the ID goes into a shortcut to this program only, once, and none
// is made: what the uninstaller does not know of would stay.
func TestMark(t *testing.T) {
	const id = "com.lanflow.test"
	dir := t.TempDir()
	exe, other := filepath.Join(dir, "Lanflow.exe"), filepath.Join(dir, "other.exe")
	for _, name := range []string{exe, other} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, ShortcutName)
	try := func(exe string) (ours bool, err error) {
		err = inApartment(func() (err error) {
			ours, err = mark(path, exe, id)
			return err
		})
		return ours, err
	}
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	if ours, err := try(exe); ours || err == nil {
		t.Errorf("no shortcut: %v, %v", ours, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a shortcut was made: %v", err)
	}

	makeShortcut(t, path, exe)
	fresh := read()
	if ours, err := try(other); ours || err != nil {
		t.Errorf("another program's: %v, %v", ours, err)
	}
	if !bytes.Equal(read(), fresh) {
		t.Error("another program's shortcut was changed")
	}
	if ours, err := try(exe); !ours || err != nil {
		t.Fatalf("ours: %v, %v", ours, err)
	}
	if got, target := readShortcut(t, path); got != id || !sameFile(target, exe) {
		t.Errorf("the shortcut has the ID %q and leads to %q", got, target)
	}

	marked := read()
	was := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, was, was); err != nil {
		t.Fatal(err)
	}
	if ours, err := try(exe); !ours || err != nil {
		t.Errorf("again: %v, %v", ours, err)
	}
	if st, err := os.Stat(path); err != nil || time.Since(st.ModTime()) < 30*time.Minute || !bytes.Equal(read(), marked) {
		t.Errorf("written again: %v", err)
	}
}

func shellLink(path string, fn func(link, file *winrt.Object, name *uint16) error) error {
	return inApartment(func() error {
		var link *winrt.Object
		r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, inProcess,
			uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link)))
		if int32(r) < 0 {
			return windows.Errno(uint32(r))
		}
		defer link.Release()
		file, err := link.Query(&iidPersistFile)
		if err != nil {
			return err
		}
		defer file.Release()
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		return fn(link, file, name)
	})
}

func makeShortcut(t *testing.T, path, exe string) {
	t.Helper()
	const setPath = 20 // IShellLinkW
	if err := shellLink(path, func(link, file *winrt.Object, name *uint16) error {
		target, err := windows.UTF16PtrFromString(exe)
		if err != nil {
			return err
		}
		if err := link.Call(setPath, uintptr(unsafe.Pointer(target))); err != nil {
			return err
		}
		return file.Call(fileSave, uintptr(unsafe.Pointer(name)), 1)
	}); err != nil {
		t.Fatal(err)
	}
}

func readShortcut(t *testing.T, path string) (id, target string) {
	t.Helper()
	if err := shellLink(path, func(link, file *winrt.Object, name *uint16) error {
		if err := file.Call(fileLoad, uintptr(unsafe.Pointer(name)), forReading); err != nil {
			return err
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		if err := link.Call(linkPath, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0); err != nil {
			return err
		}
		target = windows.UTF16ToString(buf)
		store, err := link.Query(&iidPropertyStore)
		if err != nil {
			return err
		}
		defer store.Release()
		id, err = storedID(store)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id, target
}
