package locate

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
)

// Trace reports only what the response said, and touches no cache.
func TestTraceRaw(t *testing.T) {
	ts := newTraceServer(t, traceBody("203.0.113.9", "jp", "nrt"))
	ctx := context.Background()
	if tr, err := Trace(ctx, ts.Client(), ts.URL); err != nil || tr != (TraceResult{IP: "203.0.113.9", Loc: "JP", Colo: "NRT"}) {
		t.Errorf("Trace = %+v, %v", tr, err)
	}
	ts.set("ip=203.0.113.9\n")
	if tr, err := Trace(ctx, ts.Client(), ts.URL); err != nil || tr != (TraceResult{IP: "203.0.113.9"}) {
		t.Errorf("Trace without loc and colo = %+v, %v; nothing may be filled in", tr, err)
	}
}

func TestTraceErrors(t *testing.T) {
	ts := newTraceServer(t, "")
	ctx := context.Background()
	var status *TraceStatusError
	if tr, err := Trace(ctx, ts.Client(), ts.URL); !errors.As(err, &status) || status.Code != 502 || tr != (TraceResult{}) {
		t.Errorf("HTTP 502: %+v, %v", tr, err)
	}
	var body *TraceBodyError
	for name, b := range map[string]string{
		"no ip":    "<html>captive portal</html>",
		"too long": traceBody("203.0.113.9", "JP", "NRT") + strings.Repeat("x", maxTraceBody),
	} {
		ts.set(b)
		if tr, err := Trace(ctx, ts.Client(), ts.URL); !errors.As(err, &body) || tr != (TraceResult{}) {
			t.Errorf("%s: %+v, %v", name, tr, err)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Trace(ctx, ts.Client(), ts.URL); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

// Trace and Record together do what Probe does, the round trip included.
func TestRecord(t *testing.T) {
	ts := newTraceServer(t, traceBody("203.0.113.9", "JP", "NRT"))
	cache := filepath.Join(t.TempDir(), "exits.json")
	l, now, _ := newTestLocator(t, ts, cache)
	ctx := context.Background()
	probed, err := l.Probe(ctx, func(context.Context, string) error { return nil }, 1, "HK 01")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Trace(ctx, ts.Client(), ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.Record("HK 01", tr, *now, 42*time.Millisecond)
	if err != nil || !reflect.DeepEqual(got, probed) {
		t.Fatalf("Record = %+v, %v\nProbe  = %+v", got, err, probed)
	}
	if g := l.Guess("HK 01"); !reflect.DeepEqual(g, got) {
		t.Errorf("Guess = %+v", g)
	}
	if rtt := l.l.probeRTT("HK 01"); rtt != 42*time.Millisecond {
		t.Errorf("cached round trip = %v", rtt)
	}
}

// The measurement survives a cache file that cannot be written.
func TestRecordKeepsResultWhenCacheFails(t *testing.T) {
	l := New(filepath.Join("/dev/null", "exits.json"), "", "")
	info, err := l.Record("HK 01", TraceResult{IP: "203.0.113.9"}, time.Now(), time.Millisecond)
	if err == nil {
		t.Skip("the cache path is writable here")
	}
	if info.Exit.IP != "203.0.113.9" || info.Source != model.LocateProbe {
		t.Errorf("info = %+v", info)
	}
	if g := l.Guess("HK 01"); g.Exit.IP != "203.0.113.9" {
		t.Errorf("Guess = %+v", g)
	}
}
