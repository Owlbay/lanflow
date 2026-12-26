package notify

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/winrt"
)

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procPropVariantClear = ole32.NewProc("PropVariantClear")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procSetProcessID     = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	procChangeNotify     = shell32.NewProc("SHChangeNotify")
)

// From shobjidl_core.h, objidl.h, propsys.h and propkey.h.
var (
	clsidShellLink   = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink     = windows.GUID{Data1: 0x000214f9, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile   = windows.GUID{Data1: 0x0000010b, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPropertyStore = windows.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}

	keyAppID = propertyKey{windows.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, 5}
)

// Methods by their place in the interface (IUnknown takes the first three).
const (
	linkPath   = 3 // IShellLinkW
	fileLoad   = 5 // IPersistFile
	fileSave   = 6
	storeValue = 5 // IPropertyStore
	storeSet   = 6
	storeWrite = 7

	inProcess    = 1    // CLSCTX_INPROC_SERVER
	forReading   = 0x40 // STGM_READ | STGM_SHARE_DENY_NONE
	forWriting   = 2    // STGM_READWRITE
	variantText  = 31   // VT_LPWSTR
	itemUpdated  = 0x2000
	itemPathWide = 5
)

type propertyKey struct {
	format windows.GUID
	id     uint32
}

// textVariant is a PROPVARIANT that holds a text of ours, anyVariant one that
// Windows fills in.
type textVariant struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

type anyVariant struct {
	kind  uint16
	_     [3]uint16
	value uintptr
	_     uintptr
}

// Use has this process send notifications as id, under which the installer's
// shortcut in the Start menu makes the program exe known; call it before there
// is a window. The shortcut gets the ID when it has none, as after each run of
// the installer. Without a shortcut to exe there are only the balloons: making
// one would leave it behind when Lanflow is deleted.
//
// The windows go under the ID as well, and so does exe's pin on the taskbar, or
// they would no longer share a button.
func Use(id, exe string) error {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return err
	}
	roaming, err := windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return err
	}
	return inApartment(func() error {
		ours, err := mark(startShortcut(programs), exe, id)
		if err != nil {
			return fmt.Errorf("the shortcut in the Start menu: %w", err)
		}
		if !ours {
			return errors.New("no shortcut to this program in the Start menu")
		}
		for _, path := range taskbarShortcuts(roaming) {
			if _, err := mark(path, exe, id); err != nil {
				log.Printf("lanflow: notifications: a shortcut on the taskbar: %v", err)
			}
		}
		p, err := windows.UTF16PtrFromString(id)
		if err != nil {
			return err
		}
		if r, _, _ := procSetProcessID.Call(uintptr(unsafe.Pointer(p))); int32(r) < 0 {
			return windows.Errno(uint32(r))
		}
		appID.Store(&id)
		return nil
	})
}

// inApartment calls fn on a thread of its own, as the objects of the shell want
// it.
func inApartment(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const nothingNew = windows.Errno(1) // S_FALSE
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && !errors.Is(err, nothingNew) {
			done <- err
			return
		}
		defer windows.CoUninitialize()
		done <- fn()
	}()
	return <-done
}

// mark gives the shortcut at path the application ID id if it leads to exe,
// which ours says. It writes only what changes.
func mark(path, exe, id string) (ours bool, err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var link *winrt.Object
	r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link)))
	if int32(r) < 0 {
		return false, windows.Errno(uint32(r))
	}
	defer link.Release()
	file, err := link.Query(&iidPersistFile)
	if err != nil {
		return false, err
	}
	defer file.Release()
	if err := file.Call(fileLoad, uintptr(unsafe.Pointer(name)), forReading); err != nil {
		return false, err
	}
	target := make([]uint16, windows.MAX_LONG_PATH)
	if err := link.Call(linkPath, uintptr(unsafe.Pointer(&target[0])), uintptr(len(target)), 0, 0); err != nil {
		return false, err
	}
	if !sameFile(windows.UTF16ToString(target), exe) {
		return false, nil
	}
	store, err := link.Query(&iidPropertyStore)
	if err != nil {
		return true, err
	}
	defer store.Release()
	if was, err := storedID(store); err != nil || was == id {
		return true, err
	}
	if err := file.Call(fileLoad, uintptr(unsafe.Pointer(name)), forWriting); err != nil {
		return true, err
	}
	text, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return true, err
	}
	v := &textVariant{kind: variantText, text: text}
	if err := store.Call(storeSet, uintptr(unsafe.Pointer(&keyAppID)), uintptr(unsafe.Pointer(v))); err != nil {
		return true, err
	}
	if err := store.Call(storeWrite); err != nil {
		return true, err
	}
	if err := file.Call(fileSave, uintptr(unsafe.Pointer(name)), 1); err != nil {
		return true, err
	}
	procChangeNotify.Call(itemUpdated, itemPathWide, uintptr(unsafe.Pointer(name)), 0)
	return true, nil
}

// storedID is the application ID of a shortcut, "" for none.
func storedID(store *winrt.Object) (string, error) {
	v := new(anyVariant)
	if err := store.Call(storeValue, uintptr(unsafe.Pointer(&keyAppID)), uintptr(unsafe.Pointer(v))); err != nil {
		return "", err
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(v)))
	if v.kind != variantText || v.value == 0 {
		return "", nil
	}
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.value))), nil
}
