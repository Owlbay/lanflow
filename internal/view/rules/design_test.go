package rules

import (
	"testing"

	"lanflow/internal/view/env/envtest"
)

func TestDesign(t *testing.T) {
	envtest.CheckDesign(t, ".")
	envtest.CheckDesign(t, "ruleform")
}
