package helper

import (
	"os"
	"testing"
)

// The helper of this machine serves the user's own Lanflow: no test reaches
// it. A test that needs one starts its own (startFakeHelper).
func TestMain(m *testing.M) {
	Disable()
	os.Exit(m.Run())
}
