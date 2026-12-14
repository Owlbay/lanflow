//go:build !darwin && !windows

package app

// platformCoordinatedRead reads a file of the sync folder's data/.
func platformCoordinatedRead(path string) ([]byte, error) { return defaultCoordinatedRead(path) }

// platformCoordinatedWrite writes a file of the sync folder's data/
// atomically.
func platformCoordinatedWrite(path string, b []byte) error { return defaultCoordinatedWrite(path, b) }
