package logs

import (
	"os"
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// diagAPI writes the diagnostics the fake does not; failing, half of them.
type diagAPI struct {
	*fake.Fake
	fail bool
}

func (a *diagAPI) ExportDiagnostics(path string) error {
	if err := os.WriteFile(path, []byte("zip"), 0o600); err != nil {
		return err
	}
	if a.fail {
		return envtest.ErrBad
	}
	return nil
}

func TestSharedFilesDropped(t *testing.T) {
	api := &diagAPI{Fake: fake.NewInstant()}
	e := &env.Env{API: api, Toast: func(string, bool) {}, Run: func(job func() error, _ string) { _ = job() }}
	t.Run("diagnostics", func(t *testing.T) {
		envtest.CheckShared(t, e, envtest.ShareCheck{Name: "lanflow-diagnostics-*.zip", Run: func(fail bool) {
			api.fail = fail
			ExportDiagnostics(e)
		}})
	})
	for source, name := range []string{"lanflow-core-logs-*.log", "lanflow-app-logs-*.log"} {
		t.Run(name, func(t *testing.T) {
			envtest.CheckShared(t, e, envtest.ShareCheck{Name: name, Run: func(fail bool) {
				if ask := e.SaveDialog; fail {
					e.SaveDialog = func(o mygo.SaveDialogOptions) (string, error) {
						path, err := ask(o)
						if err == nil { // one there that cannot be written, on Windows neither
							err = os.WriteFile(path, nil, 0o400)
						}
						return path, err
					}
				}
				exportFilteredLogs(e, "line", source)
			}})
		})
	}
}
