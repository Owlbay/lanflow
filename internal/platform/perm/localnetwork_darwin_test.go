//go:build darwin && !ios

package perm

import "testing"

func wantsLocalNetwork() bool { return asksForLocalNetwork(macOSMajor()) }

// macOS has asked about the local network since 15; a version that cannot be
// read is taken to.
func TestAsksForLocalNetwork(t *testing.T) {
	for major, want := range map[int]bool{0: true, 12: false, 14: false, 15: true, 26: true} {
		if got := asksForLocalNetwork(major); got != want {
			t.Errorf("macOS %d: %v", major, got)
		}
	}
}
