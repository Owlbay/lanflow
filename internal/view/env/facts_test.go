package env_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestFacts: facts share a line where they fit, and go to the next one whole
// where they do not; an empty one is left out.
func TestFacts(t *testing.T) {
	for _, tc := range []struct {
		room float32
		want []string
	}{
		{400, []string{"6 个节点 · 14 个代理组 · 已用 12.0 / 100.0 GB"}},
		{180, []string{"6 个节点 · 14 个代理组", "已用 12.0 / 100.0 GB"}},
		{120, []string{"6 个节点", "14 个代理组", "已用 12.0 / 100.0 GB"}},
	} {
		tt := ui.NewTester(envtest.Themed(env.FormTablet, func(c *ui.Context) {
			ui.Column(c).Width(tc.room).Children(func() { env.Facts(c, "6 个节点", "", "14 个代理组", "已用 12.0 / 100.0 GB") })
		}), 500, 200)
		tt.Frame()
		if got := tt.Texts(); !slices.Equal(got, tc.want) {
			t.Errorf("%v wide: %q, want %q", tc.room, got, tc.want)
		}
	}
}
