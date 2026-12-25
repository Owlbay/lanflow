//go:build !windows

// Package oemtext reads what the console programs of Windows write into a
// pipe.
package oemtext

// ToUTF8 leaves out as it is: other systems have no OEM code page.
func ToUTF8(out []byte) string { return string(out) }
