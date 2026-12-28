package perm

import "testing"

// TestAccessState: Windows prompts once, so a refusal is for good.
func TestAccessState(t *testing.T) {
	for status, want := range map[int32]State{
		accessDeniedBySystem: Blocked, accessDeniedByUser: Blocked, accessPromptRequired: NotAsked,
		accessAllowed: Allowed, accessNotDeclared: NotNeeded, 9: Unknown,
	} {
		if got := accessState(status); got != want {
			t.Errorf("%d: %s, want %s", status, got, want)
		}
	}
}
