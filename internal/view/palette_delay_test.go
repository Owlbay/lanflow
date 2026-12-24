package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
)

// TestPaletteDelayTestStopped: a test of all nodes started from the search
// tells that it is over, and nothing when it was stopped on a page.
func TestPaletteDelayTestStopped(t *testing.T) {
	for _, stop := range []bool{false, true} {
		api, s, tt := newSketch(t)
		s.OpenSearch()
		tt.Frame()
		tt.Type("测试全部节点延迟")
		stopped := make(chan error, 1)
		if stop {
			api.Delay = 30 * time.Second
			go func() { // the jobs of this Shell run in the key press below
				for end := time.Now().Add(10 * time.Second); api.Proxies().TestTotal == 0 && time.Now().Before(end); {
					time.Sleep(time.Millisecond)
				}
				stopped <- api.CancelDelayTests()
			}()
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if stop {
			if err := <-stopped; err != nil {
				t.Fatal(err)
			}
		}
		if tt.HasText("测速完成") == stop || tt.HasText(app.ErrDelayTestsCancelled.Error()) {
			t.Errorf("stopped %v: %q", stop, tt.Texts())
		}
	}
}
