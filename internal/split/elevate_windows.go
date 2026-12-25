//go:build windows

package split

import (
	"errors"

	"golang.org/x/sys/windows"
)

// IsElevated reports whether the current process has an elevated token.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// ProcessElevated reports whether process pid runs with an elevated token.
func ProcessElevated(pid int) (bool, error) {
	if pid <= 0 {
		return false, errors.New("invalid pid")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return false, err
	}
	defer tok.Close()
	return tok.IsElevated(), nil
}
