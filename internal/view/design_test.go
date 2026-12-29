package view

import (
	"testing"

	"lanflow/internal/view/env/envtest"
)

// TestDesign holds the shell, the packages the pages share, env's own controls
// and the program around them to env's tokens (DESIGN.md §8). A package of
// pages has a test of its own.
func TestDesign(t *testing.T) {
	for _, dir := range []string{".", "colwidth", "hotkey", "procicon", "rules/ruleform", "trayart", "../../cmd/lanflow"} {
		envtest.CheckDesign(t, dir)
	}
	envtest.CheckDesign(t, "env", "tokens.go") // but for the numbers themselves
}
