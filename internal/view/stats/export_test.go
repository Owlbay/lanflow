package stats

import (
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

type statsAPI struct {
	*fake.Fake
	fail bool
}

func (a *statsAPI) ExportTrafficStats(string, string) ([]byte, error) {
	if a.fail {
		return nil, envtest.ErrBad
	}
	return []byte("rows"), nil
}

func TestSharedStatsDropped(t *testing.T) {
	api := &statsAPI{Fake: fake.NewInstant()}
	e := &env.Env{API: api, Run: func(job func() error, _ string) { _ = job() }}
	for _, format := range []string{"csv", "json"} {
		envtest.CheckShared(t, e, envtest.ShareCheck{Name: "lanflow-stats-day-*." + format, Run: func(fail bool) {
			api.fail = fail
			exportTrafficStats(e, "day", format)
		}})
	}
}
