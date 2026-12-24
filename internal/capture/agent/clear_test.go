package agent

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/model"
)

// TestClearThrough: clearing up to a record drops it and the older ones with
// their bodies, for good even when their connection goes on, and leaves the
// newer ones as they are.
func TestClearThrough(t *testing.T) {
	const body = 1000
	s := newStore(10, 1<<20, 2*body, t.TempDir(), 1<<20)
	defer s.close()
	a := &Agent{st: s}
	c := &Control{a: a}
	post := func(payload string) int {
		t.Helper()
		w := httptest.NewRecorder()
		c.clear(w, httptest.NewRequest(http.MethodPost, "/clear", strings.NewReader(payload)))
		return w.Code
	}
	ids := func(since, epoch int64) (out []int64) {
		fs, _, _, _ := a.Flows(since, epoch)
		for _, f := range fs {
			out = append(out, f.ID)
		}
		return out
	}
	add := func(done bool) *record {
		r := s.add(model.CaptureFlow{Host: "a.test"})
		s.appendBody(r, true, make([]byte, body))
		s.update(r, func(d *model.CaptureFlowDetail) { d.Flow.Done = done })
		return r
	}
	add(true)
	long := add(false) // its connection goes on
	for range 4 {
		add(true)
	}
	s.waitSpill()
	_, seq, _, epoch := a.Flows(0, 0)

	if code := post(`{"through":3}`); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	s.appendBody(long, true, make([]byte, body))
	s.waitSpill()
	// A reader from before the clear gets the whole list again.
	if got := ids(seq, epoch); !slices.Equal(got, []int64{4, 5, 6}) {
		t.Fatalf("left %v", got)
	}
	if a.Count() != 3 || long.d.RespBody != nil {
		t.Fatalf("%d records, the cleared one holds %d bytes", a.Count(), len(long.d.RespBody))
	}
	for id, there := range map[int64]bool{1: false, 2: false, 3: false, 4: true, 5: true, 6: true} {
		d, ok := a.Flow(id)
		if ok != there || there && len(d.RespBody) != body {
			t.Errorf("record %d: %v, a body of %d", id, ok, len(d.RespBody))
		}
	}
	var held int64
	for _, r := range s.recs {
		held += detailMemBytes(&r.d)
	}
	if mem, _, _ := s.stats(); mem != held {
		t.Errorf("%d bytes counted, %d held", mem, held)
	}

	_, seq, _, epoch = a.Flows(0, 0)
	if post(`{"through":3}`); len(ids(seq, epoch)) != 0 { // nothing that old is left
		t.Error("clearing nothing has the readers start over")
	}
	if code := post(`{"through":`); code != http.StatusBadRequest || a.Count() != 3 {
		t.Errorf("a broken request: status %d, %d records", code, a.Count())
	}
	add(true)
	if post(`{"through":0}`); a.Count() != 0 {
		t.Errorf("%d records after clearing all", a.Count())
	}
	add(true)
	if got := ids(0, 0); !slices.Equal(got, []int64{8}) {
		t.Errorf("after clearing all: %v", got)
	}
}
