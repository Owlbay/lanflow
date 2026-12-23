package app

import (
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
)

// A source limited once is left alone just as one that failed repeatedly.
// When nothing else answers either, the report says until when, without a
// reason that may not be true.
func TestPausedWithoutReason(t *testing.T) {
	st := newSites()
	st.fail[hostQuery] = 429
	h := probeHarness(t, st)
	startCore(t, h)
	run := func() model.IPReport {
		t.Helper()
		if err := h.s.ProbeIP(node, true); err != nil {
			t.Fatal(err)
		}
		return waitRuns(t, h).IP[node]
	}
	limited := factOf(run(), model.SourceIPQuery)
	if limited.Status != model.SourceLimited || limited.RecentTotal != 1 {
		t.Fatalf("429: %+v", limited)
	}
	st.set(func(st *sites) {
		for _, host := range addressHosts {
			st.fail[host] = 403
		}
	})
	rep := run()
	if f := factOf(rep, model.SourceIPQuery); f.Status != model.SourcePaused || !f.RetryAt.Equal(limited.RetryAt) {
		t.Fatalf("paused: %+v", f)
	}
	at := limited.RetryAt.In(time.Local).Format("15:04")
	if want := "IPQuery: 暂停中（" + at + " 后再试）"; !strings.Contains(rep.Error, want) || strings.Contains(rep.Error, "多次失败") {
		t.Errorf("error %q, want %q in it", rep.Error, want)
	}
}
