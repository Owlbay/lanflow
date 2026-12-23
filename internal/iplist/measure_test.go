package iplist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
)

// TestListMeasure runs the real files, downloaded by hand into
// LANFLOW_IPLIST_DIR, through an update from a local server and logs what
// each list takes. The limits are those of spec §8.
func TestListMeasure(t *testing.T) {
	dir := os.Getenv("LANFLOW_IPLIST_DIR")
	if dir == "" {
		t.Skip("LANFLOW_IPLIST_DIR is not set")
	}
	files := map[string]string{
		"tor": "tor.txt", "aws": "aws.json", "google": "google.json", "oracle": "oracle.json",
		"cloudflare-v4": "cf4.txt", "cloudflare-v6": "cf6.txt", "apple": "apple.csv",
		"drop-v4": "drop4.json", "drop-v6": "drop6.json", "drop-asn": "asndrop.json",
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(dir, files[r.URL.Path[1:]]))
	}))
	defer srv.Close()
	names := map[string]string{}
	s := New(Options{Dir: t.TempDir(), URL: func(u string) string { return srv.URL + "/" + names[u] }})
	for _, l := range s.lists {
		for _, p := range l.parts {
			names[p.url] = p.name
		}
	}
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(32 << 20)) // the background service's
	defer debug.SetGCPercent(debug.SetGCPercent(30))
	live := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	clients := []*http.Client{srv.Client()}
	var small int64
	for _, l := range s.lists {
		for round := range 2 { // the second replaces a version in memory
			s.ReleaseIdle(0)
			base := live()
			if round == 1 {
				for _, p := range l.parts {
					s.load(p, true)
					p.h.ETag, p.h.LastModified = "", "" // ask for the whole file
				}
			}
			var peak atomic.Int64
			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(stopped)
				for {
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					peak.Store(max(peak.Load(), int64(m.HeapAlloc)))
					select {
					case <-stop:
						return
					case <-time.After(time.Millisecond):
					}
				}
			}()
			start := time.Now()
			st := s.Update(context.Background(), clients, []string{l.id})[l.id]
			took := time.Since(start)
			close(stop)
			<-stopped
			if st != model.SourceOK {
				t.Fatalf("%s: %s", l.id, st)
			}
			s.ReleaseIdle(0)
			before := live()
			for _, p := range l.parts {
				s.load(p, true)
			}
			held := live() - before
			if l.id != Apple && round == 0 {
				small += held
			}
			for _, state := range s.Status() {
				if state.ID == l.id {
					t.Logf("%-10s round %d: %6d entries, %7d bytes on disk, %7d in memory, peak +%.1f MB, %v",
						l.id, round, state.Entries, state.Size, held, float64(peak.Load()-base)/(1<<20), took.Round(time.Millisecond))
				}
			}
			if l.id == Apple && held > 16<<20 {
				t.Errorf("apple takes %d bytes", held)
			}
		}
	}
	t.Logf("all but apple: %d bytes in memory", small)
	if small > 2<<20 {
		t.Errorf("all lists but apple take %d bytes", small)
	}
}
