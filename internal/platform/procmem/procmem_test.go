package procmem

import (
	"runtime"
	"testing"
)

// TestSelf: on the desktop systems the memory is known, and grows by what the
// process takes.
func TestSelf(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
	default:
		t.Skip("not told on " + runtime.GOOS)
	}
	before := Self()
	if before < 1<<17 || before > 4<<30 {
		t.Fatalf("this process takes %d bytes", before)
	}
	const size = 64 << 20
	b := make([]byte, size)
	for i := range b {
		b[i] = 1 // the system gives a page once it is written
	}
	if after := Self(); after < before+size/2 {
		t.Errorf("%d bytes before, %d with 64 MiB more", before, after)
	}
	runtime.KeepAlive(b)
}
