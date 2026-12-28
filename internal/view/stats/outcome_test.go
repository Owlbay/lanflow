package stats

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// An export says 「已导出」 with a button that shows the file; one that fails is
// a card.
func TestExportOutcome(t *testing.T) {
	e, r := testEnv(fake.NewInstant())
	var said []env.Note
	var shown []string
	e.Notify = func(n env.Note) { said = append(said, n) }
	e.ShowFile = func(path string) { shown = append(shown, path) }
	path := filepath.Join(t.TempDir(), "stats.csv")
	e.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return path, nil }

	exportTrafficStats(e, "today", "csv")
	if len(said) != 1 || said[0].Title != "已导出" || said[0].Action != "在访达中显示" || said[0].OnAction == nil {
		t.Fatalf("said %+v, toasts %q", said, r.toasts)
	}
	if said[0].OnAction(); len(shown) != 1 || shown[0] != path {
		t.Errorf("shown %q", shown)
	}

	said, path = nil, filepath.Join(t.TempDir(), "no", "stats.csv")
	exportTrafficStats(e, "today", "csv")
	if len(said) != 1 || said[0].Level != env.Attention || said[0].Title != "流量统计没有导出" || said[0].Raw == "" {
		t.Errorf("failed: %+v", said)
	}
}
