package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/remote"
	"lanflow/internal/capture/agent"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// recordAgent is the capture agent's record API (/flows and /clear) over
// records the test makes.
type recordAgent struct {
	mu      sync.Mutex
	flows   []model.CaptureFlow
	updated map[int64]int64 // the seq of each record's last change
	seq     int64
	epoch   int64
	next    int64
	cleared []int64 // what /clear was asked

	// answering runs once with an answer to /flows made and not yet sent.
	answering func()
}

func (a *recordAgent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if r.URL.Path == "/clear" {
		var q agent.Clear
		_ = json.NewDecoder(r.Body).Decode(&q)
		a.cleared = append(a.cleared, q.Through)
		a.flows = slices.DeleteFunc(a.flows, func(f model.CaptureFlow) bool { return q.Through == 0 || f.ID <= q.Through })
		a.epoch++
		a.seq++
		a.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		return
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if r.URL.Query().Get("epoch") != strconv.FormatInt(a.epoch, 10) {
		since = 0
	}
	resp := agent.FlowsResp{Seq: a.seq, Epoch: a.epoch, MinID: a.next + 1}
	var changed []model.CaptureFlow
	for _, f := range a.flows {
		if a.updated[f.ID] > since {
			changed = append(changed, f)
		}
	}
	if resp.Flows = changed; len(a.flows) > 0 {
		resp.MinID = a.flows[0].ID
	}
	answering := a.answering
	a.answering = nil
	a.mu.Unlock()
	if answering != nil {
		answering()
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// comes makes n new records.
func (a *recordAgent) comes(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for range n {
		a.next++
		a.seq++
		a.flows = append(a.flows, model.CaptureFlow{ID: a.next, Host: "a.test"})
		a.updated[a.next] = a.seq
	}
}

// goesOn changes a record; one that was cleared is not touched, as in the
// agent (its TestClearThrough).
func (a *recordAgent) goesOn(id int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.flows {
		if a.flows[i].ID == id {
			a.seq++
			a.flows[i].DurationMs++
			a.updated[id] = a.seq
		}
	}
}

// TestClearCaptureThrough: ClearCaptureFlows drops the records up to the one
// it is given, for good, and leaves those that came later; the window, a
// process of its own with a copy of the list, sees the same.
func TestClearCaptureThrough(t *testing.T) {
	a := &recordAgent{updated: map[int64]int64{}, epoch: 100}
	web := httptest.NewServer(a)
	t.Cleanup(web.Close)
	s, poll := app.NewServiceWithAgent(t, strings.TrimPrefix(web.URL, "http://"))
	window := dialWindow(t, s)

	ids := func(fs []model.CaptureFlow) []int64 {
		out := []int64{}
		for _, f := range fs {
			out = append(out, f.ID)
		}
		return out
	}
	want := func(when string, want ...int64) {
		t.Helper()
		if got := ids(s.CaptureFlows()); !slices.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", when, got, want)
		}
		var got []int64
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if got = ids(window.CaptureFlows()); slices.Equal(got, want) {
				return
			}
		}
		t.Fatalf("%s: the window has %v, want %v", when, got, want)
	}

	a.comes(3)
	poll()
	want("first", 1, 2, 3)

	// 4 comes while 清空 of 1–3 can still be taken back.
	a.comes(1)
	poll()
	if err := window.ClearCaptureFlows(3); err != nil {
		t.Fatal(err)
	}
	if got := ids(window.CaptureFlows()); !slices.Equal(got, []int64{4}) {
		t.Fatalf("the window right after its call: %v", got)
	}
	want("cleared up to 3", 4)

	// The connection of a cleared record goes on, and that of one left.
	a.goesOn(2)
	a.goesOn(4)
	a.comes(1)
	poll()
	want("after more traffic", 4, 5)

	// A poll whose answer was made before the clear.
	a.goesOn(5)
	a.comes(1)
	a.mu.Lock()
	a.answering = func() {
		if err := s.ClearCaptureFlows(5); err != nil {
			t.Error(err)
		}
	}
	a.mu.Unlock()
	poll()
	want("cleared during a poll", 6)
	poll()
	want("the next poll", 6)

	// Nothing up to there is left: nothing happens.
	if err := s.ClearCaptureFlows(5); err != nil {
		t.Fatal(err)
	}
	poll()
	want("cleared again", 6)

	// An ID that is not there yet does not reach the records to come.
	if err := s.ClearCaptureFlows(1 << 40); err != nil {
		t.Fatal(err)
	}
	want("cleared far")
	a.comes(2)
	poll()
	want("later records", 7, 8)

	if err := window.ClearCaptureFlows(0); err != nil {
		t.Fatal(err)
	}
	want("all cleared")
	a.comes(1)
	poll()
	want("after all were cleared", 9)
	if id := app.LastCaptureID(s); id != 9 {
		t.Errorf("the next agent goes on after %d, want 9", id)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if want := []int64{3, 5, 5, 1 << 40, 0}; !slices.Equal(a.cleared, want) {
		t.Errorf("the agent was asked to clear %v, want %v", a.cleared, want)
	}
}

// dialWindow serves s on the local interface and connects as the window's
// process does, with its copies of the large lists.
func dialWindow(t *testing.T, s *app.Service) *remote.Client {
	t.Helper()
	base := "/tmp" // a unix socket path is limited to 104 bytes
	if runtime.GOOS == "windows" {
		base = ""
	}
	dir, err := os.MkdirTemp(base, "lf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-test-`+filepath.Base(dir))
	}
	srv, err := rpc.Start(dir, rpc.Options{API: wrapped{s}, Version: "test", AuditDir: filepath.Join(dir, "logs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	c, err := remote.Dial(context.Background(), remote.Options{DataDir: dir, Client: rpc.KindUI, Version: "test", Cache: true, Incremental: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.OnChange(func(app.Topic) {})
	return c
}
