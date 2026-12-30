package applogo

import "testing"

// TestSetUnknown: a stored look there no longer is, a colored one, shows as
// the default.
func TestSetUnknown(t *testing.T) {
	t.Cleanup(func() { Set(Auto) })
	Set("orange")
	if got := Chosen(); got != Auto {
		t.Errorf("chosen %q, want the default", got)
	}
}
