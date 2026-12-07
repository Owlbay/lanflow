package app

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

func TestDelayHistoryTrackedAndCapped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	// Seed a node in rawProxy and record 10 delay results (including a timeout).
	h.s.mu.Lock()
	h.s.state.rawProxy["hk-1"] = controller.Proxy{Name: "hk-1", Type: "Shadowsocks"}
	h.s.mu.Unlock()

	samples := []int{50, 60, 0, 45, 55, 70, 65, 80, 90, 42}
	for _, d := range samples {
		h.s.finishDelay("hk-1", d)
	}
	h.s.flushSnapshot()

	px := h.s.Proxies().Proxies["hk-1"]
	want := []int{-1, 45, 55, 70, 65, 80, 90, 42}
	if !slices.Equal(px.DelayHistory, want) {
		t.Fatalf("DelayHistory = %v, want %v", px.DelayHistory, want)
	}
	if px.Delay != 42 {
		t.Fatalf("Delay = %d, want 42", px.Delay)
	}
}

func TestFakeIPReverseLookupAndDNSLatency(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	_, fakeNet, _ := net.ParseCIDR("198.18.0.1/16")
	h.s.mu.Lock()
	h.s.state.runtimeDNS.FakeRange = fakeNet
	h.s.state.conns = []model.Connection{
		{ID: "c1", Host: "api.example.com", DstIP: "198.18.0.42"},
		{ID: "c2", Host: "api.example.com", DstIP: "198.18.0.42"}, // duplicate
		{ID: "c3", Host: "198.18.0.42", DstIP: "198.18.0.42"},     // raw IP ignored
	}
	h.s.state.closed.Push(model.Connection{ID: "c4", Host: "cdn.example.com", DstIP: "198.18.0.42"})
	h.s.mu.Unlock()

	res, err := h.s.DNSQuery("198.18.0.42", "A")
	if err != nil {
		t.Fatalf("DNSQuery Fake-IP: %v", err)
	}
	if res.Type != "FAKE-IP" || !res.FakeIP || res.Status != "NOERROR" || res.Millis < 1 {
		t.Fatalf("unexpected Fake-IP result: %+v", res)
	}
	wantHosts := []string{"api.example.com", "cdn.example.com"}
	if !slices.Equal(res.ReverseHosts, wantHosts) {
		t.Fatalf("ReverseHosts = %v, want %v", res.ReverseHosts, wantHosts)
	}

	miss, err := h.s.DNSQuery("198.18.0.99", "A")
	if err != nil {
		t.Fatalf("DNSQuery Fake-IP miss: %v", err)
	}
	if miss.Status != "NOTFOUND" || len(miss.ReverseHosts) != 0 {
		t.Fatalf("expected NOTFOUND, got %+v", miss)
	}
}

func TestPruneSyncBackups(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	names := []string{"b1.yaml", "b2.yaml", "b3.yaml", "b4.yaml", "b5.yaml"}
	for i, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("format: 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	pruneSyncBackups(dir, 3)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(got)
	want := []string{"b3.yaml", "b4.yaml", "b5.yaml"}
	if !slices.Equal(got, want) {
		t.Fatalf("remaining backups = %v, want %v", got, want)
	}
}
