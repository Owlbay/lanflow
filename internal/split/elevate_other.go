//go:build !windows

package split

// IsElevated always reports false on non-Windows platforms.
func IsElevated() bool { return false }

// ProcessElevated always reports false on non-Windows platforms.
func ProcessElevated(int) (bool, error) { return false, nil }
