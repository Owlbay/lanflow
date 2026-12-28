//go:build darwin && !ios

package perm

import "testing"

// TestLocationState: with Location Services off no prompt comes up, so only
// the system settings help, as after a refusal.
func TestLocationState(t *testing.T) {
	for _, c := range []struct {
		status int32
		on     bool
		want   State
	}{
		{clNotDetermined, true, NotAsked},
		{clNotDetermined, false, Blocked},
		{clDenied, true, Blocked},
		{clRestricted, true, Restricted},
		{clAlways, true, Allowed},
		{clWhenInUse, true, Allowed},
		{9, true, Unknown},
	} {
		if got := locationState(c.status, c.on); got != c.want {
			t.Errorf("%d, on %v: %s, want %s", c.status, c.on, got, c.want)
		}
	}
}
