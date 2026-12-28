package winrt

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// TestResultsOutliveTheStack: a method that Windows runs may take long enough
// for the goroutine's stack to move, as this one makes it do; what it writes
// has to get to the caller all the same.
func TestResultsOutliveTheStack(t *testing.T) {
	given := &Object{vtbl: new([64]uintptr)}
	o := &Object{vtbl: new([64]uintptr)}
	o.vtbl[8] = syscall.NewCallback(func(_, arg uintptr, out **Object) uintptr {
		deep(200)
		if arg == 7 {
			*out = given
		}
		return 0
	})
	for depth := range 200 {
		done := make(chan struct{})
		go func() { // a small stack of its own
			defer close(done)
			at(depth, func() {
				if got, err := o.Object(8, 7); got != given || err != nil {
					t.Errorf("at depth %d: %p, %v", depth, got, err)
				}
			})
		}()
		<-done
	}
	if err := o.Call(8, 7, uintptr(unsafe.Pointer(&o))); err != nil || o != given {
		t.Errorf("Call: %p, %v", o, err)
	}
	runtime.KeepAlive(given)
}

//go:noinline
func deep(n int) byte {
	var pad [512]byte
	pad[n] = byte(n)
	if n > 0 {
		return deep(n-1) + pad[n]
	}
	return pad[0]
}

//go:noinline
func at(depth int, fn func()) {
	var pad [16]byte
	if depth > 0 {
		at(depth-1, fn)
	} else {
		fn()
	}
	runtime.KeepAlive(&pad)
}
