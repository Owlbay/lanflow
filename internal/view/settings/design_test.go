package settings

import (
	"testing"

	"lanflow/internal/view/env/envtest"
)

// TestDesign: the settings take their colors, sizes and controls from env
// (specs/ui-redesign §12).
func TestDesign(t *testing.T) { envtest.CheckDesign(t, ".") }
