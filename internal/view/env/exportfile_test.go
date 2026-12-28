package env_test

import (
	"errors"
	"os"
	"testing"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func TestExport(t *testing.T) {
	e := &env.Env{}
	envtest.CheckExport(t, e, envtest.ExportCheck{Name: "a.yaml", Has: []string{"whole"}, Run: func() {
		e.Export(env.Export{Title: "A", Name: "a.yaml", Write: func(path string) error { return os.WriteFile(path, []byte("the whole"), 0o600) }})
	}})
}

// TestExportWriteFails: what was not written is not handed over, the reason
// is said, and what there was of the file is gone.
func TestExportWriteFails(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	said := ""
	e := &env.Env{
		Notify:   func(n env.Note) { said = n.Title + ": " + n.Raw },
		SaveCopy: func(path, _ string) (string, error) { t.Errorf("handed over %s", path); return path, nil },
	}
	e.SetForm(env.FormPhone)
	e.Export(env.Export{Name: "a.yaml", Write: func(path string) error {
		_ = os.WriteFile(path, []byte("half"), 0o600)
		return errors.New("disk full")
	}})
	if said != "文件没有导出: disk full" {
		t.Errorf("toast %q", said)
	}
	if left, err := os.ReadDir(temp); err != nil || len(left) > 0 {
		t.Errorf("left behind %v, %v", left, err)
	}
}
