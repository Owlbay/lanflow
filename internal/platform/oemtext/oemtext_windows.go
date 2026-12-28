// Package oemtext reads what the console programs of Windows write into a
// pipe.
package oemtext

import (
	"runtime"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procMultiByteToWideChar = windows.NewLazySystemDLL("kernel32.dll").NewProc("MultiByteToWideChar")

// ToUTF8 converts output in the OEM code page (e.g. CP936 GBK on Simplified
// Chinese Windows) to UTF-8 when out is not already valid UTF-8.
func ToUTF8(out []byte) string {
	if len(out) == 0 || utf8.Valid(out) {
		return string(out)
	}
	const cpOEMCP = 1
	r, _, _ := procMultiByteToWideChar.Call(cpOEMCP, 0, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0, 0)
	runtime.KeepAlive(out)
	if r == 0 {
		return string(out)
	}
	wbuf := make([]uint16, r)
	r2, _, _ := procMultiByteToWideChar.Call(cpOEMCP, 0, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), uintptr(unsafe.Pointer(&wbuf[0])), r)
	runtime.KeepAlive(out)
	runtime.KeepAlive(wbuf)
	if r2 == 0 {
		return string(out)
	}
	return windows.UTF16ToString(wbuf[:r2])
}
