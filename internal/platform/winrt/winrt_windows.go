package winrt

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	combase                      = windows.NewLazySystemDLL("combase.dll")
	procRoInitialize             = combase.NewProc("RoInitialize")
	procRoUninitialize           = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory   = combase.NewProc("RoGetActivationFactory")
	procRoActivateInstance       = combase.NewProc("RoActivateInstance")
	procWindowsCreateString      = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString      = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuffe = combase.NewProc("WindowsGetStringRawBuffer")
)

const (
	roInitMultithreaded = 1
	rpcEChangedMode     = 0x80010106 // the thread has an apartment of another kind, which does as well
)

// Run calls fn on a thread that may call the Windows Runtime. What fn gets
// from it, fn also releases.
func Run(fn func() error) error {
	if err := procRoInitialize.Find(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch r, _, _ := procRoInitialize.Call(roInitMultithreaded); {
	case uint32(r) == rpcEChangedMode:
	case int32(r) < 0:
		return hresult(r)
	default:
		defer procRoUninitialize.Call()
	}
	return fn()
}

// hresult is the error of r, nil when it says success.
func hresult(r uintptr) error {
	if int32(r) >= 0 {
		return nil
	}
	return fmt.Errorf("0x%08x: %w", uint32(r), windows.Errno(uint32(r)))
}

// Object is an interface of an object of the Windows Runtime.
type Object struct{ vtbl *[64]uintptr }

// Factory is the activation factory of class as the interface iid.
func Factory(class string, iid *windows.GUID) (*Object, error) {
	name, err := newString(class)
	if err != nil {
		return nil, err
	}
	defer procWindowsDeleteString.Call(name)
	var o *Object
	r, _, _ := procRoGetActivationFactory.Call(name, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&o)))
	return got(o, hresult(r))
}

// Activate is a new object of class, which takes nothing to make.
func Activate(class string) (*Object, error) {
	name, err := newString(class)
	if err != nil {
		return nil, err
	}
	defer procWindowsDeleteString.Call(name)
	var o *Object
	r, _, _ := procRoActivateInstance.Call(name, uintptr(unsafe.Pointer(&o)))
	return got(o, hresult(r))
}

func got(o *Object, err error) (*Object, error) {
	if err == nil && o == nil {
		err = windows.ERROR_NOT_FOUND
	}
	if err != nil {
		return nil, err
	}
	return o, nil
}

// Call calls the method at index i of the interface. An argument that points
// to something is uintptr(unsafe.Pointer(…)) in the call itself.
//
//go:uintptrescapes
func (o *Object) Call(i int, args ...uintptr) error {
	return call(o.vtbl[i], uintptr(unsafe.Pointer(o)), args)
}

// Object calls the method at index i, whose last argument takes an object.
//
//go:uintptrescapes
func (o *Object) Object(i int, args ...uintptr) (*Object, error) {
	var out *Object
	err := call(o.vtbl[i], uintptr(unsafe.Pointer(o)), args, uintptr(unsafe.Pointer(&out)))
	return got(out, err)
}

// call calls the method fn of the object this. uintptrescapes covers only what
// the call itself converts, so the address of a result is last: a goroutine's
// stack moves, and one that was put in a slice first (append(args, …)) would
// have the system write to where it was. TestAddressesStay watches this.
//
//go:uintptrescapes
func call(fn, this uintptr, args []uintptr, last ...uintptr) error {
	r, _, _ := syscall.SyscallN(fn, slices.Concat([]uintptr{this}, args, last)...)
	return hresult(r)
}

// String calls the method at index i, whose only argument takes a string.
func (o *Object) String(i int) (string, error) {
	var h uintptr
	if err := o.Call(i, uintptr(unsafe.Pointer(&h))); err != nil {
		return "", err
	}
	defer procWindowsDeleteString.Call(h)
	return text(h), nil
}

// WithString calls the method at index i, whose arguments are s and an object
// it gives.
func (o *Object) WithString(i int, s string) (*Object, error) {
	h, err := newString(s)
	if err != nil {
		return nil, err
	}
	defer procWindowsDeleteString.Call(h)
	return o.Object(i, h)
}

// Strings calls the method at index i, whose arguments are strings and which
// gives nothing.
func (o *Object) Strings(i int, args ...string) error {
	var hs []uintptr
	defer func() {
		for _, h := range hs {
			procWindowsDeleteString.Call(h)
		}
	}()
	for _, s := range args {
		h, err := newString(s)
		if err != nil {
			return err
		}
		hs = append(hs, h)
	}
	return o.Call(i, hs...)
}

// Query is the interface iid of the same object.
func (o *Object) Query(iid *windows.GUID) (*Object, error) {
	return o.Object(0, uintptr(unsafe.Pointer(iid)))
}

// Release gives the object back.
func (o *Object) Release() { _ = o.Call(2) }

func newString(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	r, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, hresult(r)
}

func text(h uintptr) string {
	if h == 0 {
		return "" // the empty string is no object
	}
	var n uint32
	var p *uint16
	// The buffer comes back as the result, a pointer; reading it in place of
	// the result keeps it one.
	r, _, _ := procWindowsGetStringRawBuffe.Call(h, uintptr(unsafe.Pointer(&n)))
	*(*uintptr)(unsafe.Pointer(&p)) = r
	if p == nil || n == 0 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice(p, n))
}

var iidAsyncInfo = windows.GUID{Data1: 0x36, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}

const (
	asyncStatus  = 7 // IAsyncInfo
	asyncError   = 8
	asyncCancel  = 9
	asyncStarted = 0
	asyncDone    = 1

	operationResults = 8 // IAsyncOperation<T>
)

// Wait waits for op, an IAsyncOperation of an enumeration, and returns its
// result. When ctx ends it calls the operation off; one that cannot be goes on
// until giveUp has passed since.
func Wait(ctx context.Context, op *Object, giveUp time.Duration) (int32, error) {
	info, err := op.Query(&iidAsyncInfo)
	if err != nil {
		return 0, err
	}
	defer info.Release()
	over := ctx.Done()
	var gone <-chan time.Time
	for {
		var status int32
		if err := info.Call(asyncStatus, uintptr(unsafe.Pointer(&status))); err != nil {
			return 0, err
		}
		switch status {
		case asyncStarted:
		case asyncDone:
			var result int32
			err := op.Call(operationResults, uintptr(unsafe.Pointer(&result)))
			return result, err
		default: // canceled, or failed
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			var hr int32
			if err := info.Call(asyncError, uintptr(unsafe.Pointer(&hr))); err != nil {
				return 0, err
			}
			if err := hresult(uintptr(uint32(hr))); err != nil {
				return 0, err
			}
			return 0, windows.ERROR_CANCELLED
		}
		select {
		case <-over:
			over = nil
			_ = info.Call(asyncCancel)
			t := time.NewTimer(giveUp)
			defer t.Stop()
			gone = t.C
		case <-gone:
			return 0, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
