//go:build !ios

package autostart

import (
	"os"
	"testing"
)

// What 登录项 of the system settings says of the agent, and nothing without
// one. The system itself is not asked.
func TestState(t *testing.T) {
	dir := t.TempDir()
	home = func() (string, error) { return dir, nil }
	status, asked := smEnabled, 0
	legacyStatus = func(string) int { asked++; return status }
	t.Cleanup(func() { home, legacyStatus = os.UserHomeDir, smLegacyStatus })

	if present, off := State(); present || off || asked != 0 {
		t.Fatalf("without an agent: %v %v, asked %d", present, off, asked)
	}
	if _, err := Apply("/Applications/Lanflow.app/Contents/MacOS/Lanflow", true); err != nil {
		t.Fatal(err)
	}
	if present, off := State(); !present || off {
		t.Fatalf("allowed: %v %v", present, off)
	}
	status = smRequiresApproval
	if present, off := State(); !present || !off {
		t.Fatalf("turned off: %v %v", present, off)
	}
}
