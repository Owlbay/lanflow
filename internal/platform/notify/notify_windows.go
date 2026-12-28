package notify

import (
	"context"
	"errors"
	"log"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/winrt"
)

const (
	classManager  = "Windows.UI.Notifications.ToastNotificationManager"
	classToast    = "Windows.UI.Notifications.ToastNotification"
	classDocument = "Windows.Data.Xml.Dom.XmlDocument"
)

// From windows.ui.notifications.idl and windows.data.xml.dom.idl.
var (
	iidManagerStatics  = windows.GUID{Data1: 0x50ac103f, Data2: 0xd235, Data3: 0x4598, Data4: [8]byte{0xbb, 0xef, 0x98, 0xfe, 0x4d, 0x1a, 0x3a, 0xd4}}
	iidManagerStatics2 = windows.GUID{Data1: 0x7ab93c52, Data2: 0x0e48, Data3: 0x4750, Data4: [8]byte{0xba, 0x9d, 0x1a, 0x41, 0x13, 0x98, 0x18, 0x47}}
	iidToastFactory    = windows.GUID{Data1: 0x04124b20, Data2: 0x82c6, Data3: 0x4229, Data4: [8]byte{0xb1, 0x09, 0xfd, 0x9e, 0xd4, 0x66, 0x2b, 0x53}}
	iidToast2          = windows.GUID{Data1: 0x9dfb9fd1, Data2: 0x143a, Data3: 0x490e, Data4: [8]byte{0x90, 0xbf, 0xb9, 0xfb, 0xa7, 0x13, 0x2d, 0xe7}}
	iidDocument        = windows.GUID{Data1: 0xf7f3a506, Data2: 0x1e87, Data3: 0x42d6, Data4: [8]byte{0xbc, 0xfb, 0xb8, 0xc8, 0x09, 0xfa, 0x54, 0x94}}
	iidDocumentIO      = windows.GUID{Data1: 0x6cd0e74e, Data2: 0xee65, Data3: 0x4489, Data4: [8]byte{0x9e, 0xbf, 0xca, 0x43, 0xe8, 0x7b, 0xa6, 0x37}}
)

// Methods by their place in the interface (IInspectable takes the first six).
const (
	managerNotifierWithID = 7 // IToastNotificationManagerStatics
	managerHistory        = 6 // IToastNotificationManagerStatics2
	toastCreate           = 6 // IToastNotificationFactory
	toastSetTag           = 6 // IToastNotification2
	toastTag              = 7
	toastSetGroup         = 8
	toastGroup            = 9
	notifierShow          = 6 // IToastNotifier
	notifierSetting       = 8
	historyRemove         = 8 // IToastNotificationHistory.RemoveGroupedTagWithId
	documentLoad          = 6 // IXmlDocumentIO
)

// appID is the application ID, nil until the shortcut has it (Use).
var appID atomic.Pointer[string]

// group is what the notifications are filed under, beside their tag.
const group = "lanflow"

const notFound = windows.Errno(0x80070490) // ERROR_NOT_FOUND as an HRESULT

// errOff is the error of one the user or the administrator does not want.
var errOff = errors.New("turned off in the settings of Windows")

// inUse is the application ID to send under. Windows does not reliably take
// notifications from a program that runs as administrator.
func inUse() (id string, ok bool) {
	if p := appID.Load(); p != nil && !windows.GetCurrentProcessToken().IsElevated() {
		return *p, true
	}
	return "", false
}

// Show gives n to Windows. done is false when Windows does not take it from
// this process: the tray's balloon is left then. It never asks the user.
func Show(ctx context.Context, n Note) (done bool, err error) {
	id, ok := inUse()
	if !ok {
		return false, nil
	}
	set, err := ask(ctx, func() (Switch, error) {
		notifier, err := notifierOf(id)
		if err != nil {
			return 0, err
		}
		defer notifier.Release()
		// Windows has no switch for a program before its first notification,
		// which is what makes one: that is no reason to hold it back.
		set, err := switchOf(notifier)
		if errors.Is(err, notFound) {
			set, err = On, nil
		}
		if err != nil || set != On {
			return set, err
		}
		toast, err := newToast(n)
		if err != nil {
			return 0, err
		}
		defer toast.Release()
		return set, notifier.Call(notifierShow, uintptr(unsafe.Pointer(toast)))
	})
	switch {
	case errors.Is(err, errLate):
		return true, err // it may show yet
	case err != nil:
		log.Printf("lanflow: notifications: Windows takes none, a balloon instead: %v", err)
		return false, nil
	case set != On:
		return true, errOff
	}
	return true, nil
}

// Remove takes the notification key away, one of an earlier run too. That there
// is none is no error.
func Remove(ctx context.Context, key string) error {
	p := appID.Load() // also as administrator: it may be from before
	if p == nil {
		return nil
	}
	_, err := ask(ctx, func() (struct{}, error) {
		manager, err := winrt.Factory(classManager, &iidManagerStatics2)
		if err != nil {
			return struct{}{}, err
		}
		defer manager.Release()
		history, err := manager.Object(managerHistory)
		if err != nil {
			return struct{}{}, err
		}
		defer history.Release()
		return struct{}{}, history.Strings(historyRemove, tag(key), group, *p)
	})
	if errors.Is(err, notFound) {
		return nil
	}
	return err
}

// Setting is how Windows stands to Lanflow's notifications; ok is false when it
// does not say, or the balloons are used.
func Setting(ctx context.Context) (set Switch, ok bool) {
	id, ok := inUse()
	if !ok {
		return 0, false
	}
	set, err := ask(ctx, func() (Switch, error) {
		notifier, err := notifierOf(id)
		if err != nil {
			return 0, err
		}
		defer notifier.Release()
		return switchOf(notifier)
	})
	return set, err == nil
}

// ask is askOn for a thread that may call the Windows Runtime.
func ask[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	return askOn(ctx, winrt.Run, fn)
}

func notifierOf(id string) (*winrt.Object, error) {
	manager, err := winrt.Factory(classManager, &iidManagerStatics)
	if err != nil {
		return nil, err
	}
	defer manager.Release()
	return manager.WithString(managerNotifierWithID, id)
}

func switchOf(notifier *winrt.Object) (Switch, error) {
	var v int32
	err := notifier.Call(notifierSetting, uintptr(unsafe.Pointer(&v)))
	return Switch(v), err
}

// newToast is n as an object of Windows, not shown yet.
func newToast(n Note) (*winrt.Object, error) {
	doc, err := winrt.Activate(classDocument)
	if err != nil {
		return nil, err
	}
	defer doc.Release()
	in, err := doc.Query(&iidDocumentIO)
	if err != nil {
		return nil, err
	}
	defer in.Release()
	if err := in.Strings(documentLoad, content(n)); err != nil {
		return nil, err
	}
	xml, err := doc.Query(&iidDocument)
	if err != nil {
		return nil, err
	}
	defer xml.Release()
	factory, err := winrt.Factory(classToast, &iidToastFactory)
	if err != nil {
		return nil, err
	}
	defer factory.Release()
	toast, err := factory.Object(toastCreate, uintptr(unsafe.Pointer(xml)))
	if err != nil {
		return nil, err
	}
	if err := file(toast, n.Key); err != nil {
		toast.Release()
		return nil, err
	}
	return toast, nil
}

// file gives toast the name by which it is replaced and removed.
func file(toast *winrt.Object, key string) error {
	t, err := toast.Query(&iidToast2)
	if err != nil {
		return err
	}
	defer t.Release()
	if err := t.Strings(toastSetTag, tag(key)); err != nil {
		return err
	}
	return t.Strings(toastSetGroup, group)
}
