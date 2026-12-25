package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/controller"
	"lanflow/internal/model"
)

// TestStatsLazyLoadStartupOnlyParsesToday verifies that startup load() only
// reads today's file and leaves historical day/month files unloaded until
// StatsWeek / StatsMonth / StatsAll is queried.
func TestStatsLazyLoadStartupOnlyParsesToday(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 20, 14, 0, 0, 0, time.Local) // Friday
	clock := func() time.Time { return now }

	seed := newStatsStore(dir, clock, func(string) string { return "US" })
	oldMonth := time.Date(2026, 9, 15, 10, 0, 0, 0, time.Local)   // >30 days ago (past month)
	lastMonth := time.Date(2026, 10, 28, 10, 0, 0, 0, time.Local) // within 30-day series (past month)
	thisWeek := time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local)  // Wednesday of current week
	seed.record([]model.Connection{statsConn("m9", "sept.example.com", "10.0.0.1", 10, 100)}, oldMonth)
	seed.record([]model.Connection{statsConn("m10", "oct.example.com", "10.0.0.2", 20, 200)}, lastMonth)
	seed.record([]model.Connection{statsConn("w1", "wed.example.com", "10.0.0.3", 30, 300)}, thisWeek)
	seed.record([]model.Connection{statsConn("t1", "today.example.com", "10.0.0.4", 40, 400)}, now)
	if err := seed.flush(); err != nil {
		t.Fatal(err)
	}

	// Fresh store: load() must decode ONLY today's file.
	s := newStatsStore(dir, clock, nil)
	if err := s.load(); err != nil {
		t.Fatal(err)
	}
	todayKey := now.Format(statsDayLayout)
	s.mu.Lock()
	loadedKeys := len(s.days)
	_, hasToday := s.days[todayKey]
	unloadedCount := 0
	for _, df := range s.diskFiles {
		if !df.loaded {
			unloadedCount++
		}
	}
	s.mu.Unlock()
	if loadedKeys != 1 || !hasToday {
		t.Fatalf("after load(): loaded days = %d (hasToday=%v), want only today", loadedKeys, hasToday)
	}
	if unloadedCount != 3 {
		t.Fatalf("after load(): unloaded historical files = %d, want 3 (2026-09, 2026-10, 2026-11-18)", unloadedCount)
	}

	// Querying StatsToday must NOT load any historical files.
	stToday := s.snapshot(model.StatsToday)
	if stToday.Totals.Upload != 40 || stToday.Totals.Download != 400 || stToday.Totals.Requests != 1 {
		t.Fatalf("today totals = %+v", stToday.Totals)
	}
	s.mu.Lock()
	afterTodayDays := len(s.days)
	s.mu.Unlock()
	if afterTodayDays != 1 {
		t.Fatalf("StatsToday loaded historical days: len(days)=%d, want 1", afterTodayDays)
	}

	// Querying StatsWeek loads only the 30-day window (2026-10 + 2026-11-18),
	// leaving 2026-09 unloaded!
	stWeek := s.snapshot(model.StatsWeek)
	if stWeek.Totals.Upload != 70 || stWeek.Totals.Download != 700 || stWeek.Totals.Requests != 2 {
		t.Fatalf("week totals = %+v, want up=70 down=700 req=2", stWeek.Totals)
	}
	s.mu.Lock()
	septDF := s.diskFiles[s.monthFile("2026-09")]
	s.mu.Unlock()
	if septDF.loaded {
		t.Fatal("StatsWeek unnecessarily loaded 2026-09 month file outside 30-day window")
	}

	// Querying StatsAll loads everything, including 2026-09.
	stAll := s.snapshot(model.StatsAll)
	if stAll.Totals.Upload != 100 || stAll.Totals.Download != 1000 || stAll.Totals.Requests != 4 || stAll.Days != 4 {
		t.Fatalf("all totals = %+v days=%d, want up=100 down=1000 req=4 days=4", stAll.Totals, stAll.Days)
	}
}

// TestStatsTrimCachesEvictsAndReloads verifies that trimCaches() evicts clean
// historical days from memory (leaving only today), and a subsequent StatsAll
// transparently reloads them with identical totals.
func TestStatsTrimCachesEvictsAndReloads(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }

	s := newStatsStore(dir, clock, func(string) string { return "JP" })
	for i := 1; i <= 5; i++ {
		d := now.AddDate(0, 0, -i)
		s.record([]model.Connection{statsConn(fmt.Sprintf("c%d", i), fmt.Sprintf("h%d.example.com", i), "192.168.1.2", int64(i*10), int64(i*100))}, d)
	}
	s.record([]model.Connection{statsConn("pastM", "oct.example.com", "192.168.1.3", 500, 5000)}, time.Date(2026, 10, 10, 9, 0, 0, 0, time.Local))
	s.record([]model.Connection{statsConn("today", "now.example.com", "192.168.1.4", 77, 770)}, now)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}

	before := s.snapshot(model.StatsAll)
	if before.Days != 7 {
		t.Fatalf("before trimCaches: days=%d, want 7", before.Days)
	}

	// Hide window -> trimCaches must evict all 6 clean historical days, keeping today.
	s.trimCaches()

	s.mu.Lock()
	remaining := len(s.days)
	_, hasToday := s.days[now.Format(statsDayLayout)]
	cacheLen := len(s.cache)
	histLen := len(s.hist)
	s.mu.Unlock()
	if remaining != 1 || !hasToday {
		t.Fatalf("after trimCaches: remaining days=%d (hasToday=%v), want 1 (today only)", remaining, hasToday)
	}
	if cacheLen != 0 || histLen != 0 {
		t.Fatalf("after trimCaches: cache=%d hist=%d, want 0", cacheLen, histLen)
	}

	// Reopening StatsAll reloads evicted days transparently with identical totals.
	after := s.snapshot(model.StatsAll)
	if after.Totals != before.Totals || after.Days != before.Days || !after.Since.Equal(before.Since) {
		t.Fatalf("after reload: totals=%+v days=%d since=%v, want totals=%+v days=%d since=%v",
			after.Totals, after.Days, after.Since, before.Totals, before.Days, before.Since)
	}

	// Verify late dirty sample on an evicted historical day merges without data loss on flush.
	s.trimCaches()
	d1 := now.AddDate(0, 0, -1)
	s.record([]model.Connection{statsConn("late", "late.example.com", "192.168.1.5", 11, 22)}, d1)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	merged := s.snapshot(model.StatsAll)
	if merged.Totals.Upload != before.Totals.Upload+11 || merged.Totals.Download != before.Totals.Download+22 {
		t.Fatalf("late sample lost earlier disk data: got %+v, want up=%d down=%d",
			merged.Totals, before.Totals.Upload+11, before.Totals.Download+22)
	}
}

// TestStatsResetClearsDiskIndexAndNeverResurrects verifies reset() clears both
// in-memory days and the unloaded disk index, and concurrent snapshot/reset
// never resurrects deleted historical files.
func TestStatsResetClearsDiskIndexAndNeverResurrects(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }

	for round := 0; round < 15; round++ {
		seed := newStatsStore(dir, clock, nil)
		seed.record([]model.Connection{statsConn("p1", "past.example.com", "10.0.0.1", 100, 200)}, now.AddDate(0, 0, -2))
		seed.record([]model.Connection{statsConn("m1", "oldm.example.com", "10.0.0.2", 300, 400)}, time.Date(2026, 10, 5, 8, 0, 0, 0, time.Local))
		seed.record([]model.Connection{statsConn("t1", "today.example.com", "10.0.0.3", 50, 60)}, now)
		if err := seed.flush(); err != nil {
			t.Fatal(err)
		}

		s := newStatsStore(dir, clock, nil)
		if err := s.load(); err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = s.snapshot(model.StatsAll)
		}()
		go func() {
			defer wg.Done()
			_ = s.reset()
		}()
		wg.Wait()

		// After both complete, a clean reset must leave memory, diskFiles, and disk empty.
		if err := s.reset(); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		nDays := len(s.days)
		nDisk := len(s.diskFiles)
		s.mu.Unlock()
		if nDays != 0 || nDisk != 0 {
			t.Fatalf("round %d: after reset days=%d diskFiles=%d, want 0", round, nDays, nDisk)
		}
		if files := statsFilesIn(t, dir); len(files) != 0 {
			t.Fatalf("round %d: files remained on disk after reset: %v", round, files)
		}
		st := s.snapshot(model.StatsAll)
		if st.Totals.Requests != 0 || st.Totals.Upload != 0 || st.Totals.Download != 0 || st.Days != 0 {
			t.Fatalf("round %d: historical data resurrected after reset: %+v days=%d", round, st.Totals, st.Days)
		}
	}
}

// TestStatsConfigurableRetentionDays verifies retentionDays clamping and that
// lowering retentionDays prunes expired files on load() and on flush().
func TestStatsConfigurableRetentionDays(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }

	s := newStatsStore(dir, clock, nil)
	// Clamping checks.
	s.setRetentionDays(0)
	if s.retentionDays != statsRetentionMinDays {
		t.Fatalf("clamped min retentionDays = %d, want %d", s.retentionDays, statsRetentionMinDays)
	}
	s.setRetentionDays(99999)
	if s.retentionDays != statsRetentionMaxDays {
		t.Fatalf("clamped max retentionDays = %d, want %d", s.retentionDays, statsRetentionMaxDays)
	}
	s.setRetentionDays(90)

	// Record days at -40, -10, -5, and today.
	s.record([]model.Connection{statsConn("d40", "d40.com", "10.0.0.1", 1, 10)}, now.AddDate(0, 0, -40))
	s.record([]model.Connection{statsConn("d10", "d10.com", "10.0.0.2", 2, 20)}, now.AddDate(0, 0, -10))
	s.record([]model.Connection{statsConn("d5", "d5.com", "10.0.0.3", 3, 30)}, now.AddDate(0, 0, -5))
	s.record([]model.Connection{statsConn("d0", "d0.com", "10.0.0.4", 4, 40)}, now)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}

	// Lower retention to 7 days on a fresh store -> load() prunes d40 (2026-10) and d10 (2026-11-10).
	fresh := newStatsStore(dir, clock, nil)
	fresh.setRetentionDays(7)
	if err := fresh.load(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-10"+statsFileExt)); !os.IsNotExist(err) {
		t.Error("2026-10 month file not pruned on load with 7-day retention")
	}
	if _, err := os.Stat(filepath.Join(dir, now.AddDate(0, 0, -10).Format(statsDayLayout)+statsFileExt)); !os.IsNotExist(err) {
		t.Error("10-day-old file not pruned on load with 7-day retention")
	}
	st := fresh.snapshot(model.StatsAll)
	if st.Days != 2 || st.Totals.Upload != 7 || st.Totals.Download != 70 {
		t.Fatalf("after 7-day retention load: days=%d totals=%+v, want days=2 up=7 down=70", st.Days, st.Totals)
	}

	// Lower retention further to 3 days and call flush() -> prunes d5 on flush.
	fresh.setRetentionDays(3)
	if err := fresh.flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, now.AddDate(0, 0, -5).Format(statsDayLayout)+statsFileExt)); !os.IsNotExist(err) {
		t.Error("5-day-old file not pruned on flush with 3-day retention")
	}
	st = fresh.snapshot(model.StatsAll)
	if st.Days != 1 || st.Totals.Upload != 4 || st.Totals.Download != 40 {
		t.Fatalf("after 3-day retention flush: days=%d totals=%+v, want days=1 up=4 down=40", st.Days, st.Totals)
	}
}

// TestStatsCompressionLevelsAndRoundtrip verifies current-day files use
// gzip.BestSpeed while folded past-month files use gzip.DefaultCompression,
// and both roundtrip cleanly.
func TestStatsCompressionLevelsAndRoundtrip(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }

	s := newStatsStore(dir, clock, func(string) string { return "SG" })
	past := time.Date(2026, 10, 20, 10, 0, 0, 0, time.Local)
	loadedDay(s, past, 100)
	s.record(nil, past) // clear active connection prev map so today's connections count fresh
	loadedDay(s, now, 100)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}

	dayPath := s.dayFile(now.Format(statsDayLayout))
	monthPath := s.monthFile("2026-10")
	dayRaw, err := os.ReadFile(dayPath)
	if err != nil {
		t.Fatal(err)
	}
	monthRaw, err := os.ReadFile(monthPath)
	if err != nil {
		t.Fatal(err)
	}

	// Verify both are valid gzip streams and inspect gzip compression matches levels.
	for name, raw := range map[string][]byte{"day": dayRaw, "month": monthRaw} {
		if len(raw) < 10 || raw[0] != 0x1f || raw[1] != 0x8b {
			t.Fatalf("%s file is not valid gzip", name)
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s gzip.NewReader: %v", name, err)
		}
		_ = zr.Close()
	}

	// Compare against direct gzipJSON(BestSpeed) and gzipJSON(DefaultCompression)
	// on the same payload: DefaultCompression produces a strictly smaller byte
	// stream than BestSpeed on repetitive 100-bucket JSON.
	s.mu.Lock()
	dayFileObj := s.days[now.Format(statsDayLayout)].toFile(now)
	monthFileObj := monthToFile("2026-10", []*statsDay{s.days[past.Format(statsDayLayout)]}, now)
	s.mu.Unlock()
	fastBytes, err := gzipJSON(dayFileObj, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	defBytes, err := gzipJSON(dayFileObj, gzip.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if len(dayRaw) != len(fastBytes) {
		t.Errorf("day file size = %d, want BestSpeed size %d (DefaultCompression=%d)", len(dayRaw), len(fastBytes), len(defBytes))
	}
	monthDefBytes, err := gzipJSON(monthFileObj, gzip.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if len(monthRaw) != len(monthDefBytes) {
		t.Errorf("month file size = %d, want DefaultCompression size %d", len(monthRaw), len(monthDefBytes))
	}

	// Full roundtrip verification.
	want := s.snapshot(model.StatsAll)
	re := newStatsStore(dir, clock, nil)
	if err := re.load(); err != nil {
		t.Fatal(err)
	}
	got := re.snapshot(model.StatsAll)
	if got.Totals != want.Totals || got.Days != want.Days {
		t.Fatalf("roundtrip mismatch: got %+v (days=%d), want %+v (days=%d)", got.Totals, got.Days, want.Totals, want.Days)
	}
}

// TestStatsDirtyThresholdAndFlushInterval verifies statsFlushInterval is 5m
// and exceeding statsDirtyFlushBytes wakes loop() for an early flush.
func TestStatsDirtyThresholdAndFlushInterval(t *testing.T) {
	if statsFlushInterval != 5*time.Minute {
		t.Fatalf("statsFlushInterval = %v, want 5m", statsFlushInterval)
	}

	dir := t.TempDir()
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.Local)
	s := newStatsStore(dir, func() time.Time { return now }, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.loop(ctx)
	}()

	// Record > 50 MiB to trigger early flush wakeup.
	s.record([]model.Connection{statsConn("big", "cdn.example.com", "127.0.0.1", 10<<20, 45<<20)}, now)

	dayPath := s.dayFile(now.Format(statsDayLayout))
	deadline := time.Now().Add(3 * time.Second)
	flushed := false
	for time.Now().Before(deadline) {
		if _, err := os.Stat(dayPath); err == nil {
			flushed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if !flushed {
		t.Fatalf("dirty byte threshold (%d bytes) did not trigger early flush", statsDirtyFlushBytes)
	}
}

// TestStatsEmitThrottling verifies TopicStats emits immediately on the first
// change, throttles bursts within statsEmitInterval, flushes pending changes
// once statsEmitInterval elapses, and resets cleanly on ResetTrafficStats.
func TestStatsEmitThrottling(t *testing.T) {
	t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.Local)
	s := newStatsStore(t.TempDir(), func() time.Time { return t0 }, nil)

	if !s.shouldEmit(true, t0) {
		t.Fatal("first change must emit immediately")
	}
	if s.shouldEmit(true, t0.Add(time.Second)) {
		t.Fatal("change within statsEmitInterval must be throttled")
	}
	// Even with no new change at +2s, the throttled change flushes out.
	if !s.shouldEmit(false, t0.Add(statsEmitInterval)) {
		t.Fatal("pending throttled change must flush after statsEmitInterval")
	}
	// Subsequent idle tick does not emit.
	if s.shouldEmit(false, t0.Add(2*statsEmitInterval)) {
		t.Fatal("idle tick with no pending change must not emit")
	}
	// Reset clears throttle so next change emits immediately even within interval.
	if err := s.reset(); err != nil {
		t.Fatal(err)
	}
	if !s.shouldEmit(true, t0.Add(2*statsEmitInterval+500*time.Millisecond)) {
		t.Fatal("change after reset must emit immediately")
	}
}

// TestTrafficStatsExportCSVAndJSON verifies (*Service).ExportTrafficStats for
// both "json" and "csv" (case-insensitive), including CSV injection protection
// and unsupported format error handling.
func TestTrafficStatsExportCSVAndJSON(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.s.Shutdown)

	// Feed connections including a spreadsheet-formula-like process name to test CSV neutralization.
	c1 := controller.Connection{
		ID:          "e1",
		Upload:      123,
		Download:    4567,
		Chains:      []string{"东京 01", "节点选择"},
		Rule:        "DomainSuffix",
		RulePayload: "example.com",
		Metadata: controller.Metadata{
			Host:            "api.example.com",
			DestinationPort: "443",
			SourceIP:        "127.0.0.1",
			Type:            "HTTP",
			Network:         "tcp",
			Process:         "=CMD('calc')",
			ProcessPath:     "+/Applications/Calc.app",
		},
	}
	h.s.onConnections(controller.Connections{Connections: []controller.Connection{c1}})

	// JSON export (case-insensitive).
	jsonBytes, err := h.s.ExportTrafficStats(model.StatsToday, "JSON")
	if err != nil {
		t.Fatalf("ExportTrafficStats(json): %v", err)
	}
	if !bytes.Contains(jsonBytes, []byte("\n  ")) {
		t.Errorf("JSON export should be pretty-printed: %s", string(jsonBytes))
	}
	var decoded model.TrafficStats
	if err := json.Unmarshal(jsonBytes, &decoded); err != nil {
		t.Fatalf("invalid JSON export: %v", err)
	}
	if decoded.Range != model.StatsToday || decoded.Totals.Upload != 123 || decoded.Totals.Download != 4567 || decoded.Totals.Requests != 1 {
		t.Fatalf("JSON export mismatch: %+v", decoded.Totals)
	}

	// CSV export (case-insensitive).
	csvBytes, err := h.s.ExportTrafficStats(model.StatsAll, "Csv")
	if err != nil {
		t.Fatalf("ExportTrafficStats(csv): %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(csvBytes)).ReadAll()
	if err != nil {
		t.Fatalf("invalid CSV export: %v\n%s", err, string(csvBytes))
	}
	if len(rows) < 3 {
		t.Fatalf("expected header + summary + bucket rows, got %d rows", len(rows))
	}
	wantHeader := []string{"dimension", "key", "detail", "upload_bytes", "download_bytes", "total_bytes", "requests"}
	for i, col := range wantHeader {
		if rows[0][i] != col {
			t.Fatalf("header[%d] = %q, want %q (full=%v)", i, rows[0][i], col, rows[0])
		}
	}
	// Summary row.
	if rows[1][0] != "summary" || rows[1][1] != model.StatsAll || rows[1][3] != "123" || rows[1][4] != "4567" || rows[1][5] != "4690" || rows[1][6] != "1" {
		t.Fatalf("unexpected summary row: %v", rows[1])
	}
	// Verify process row had CSV injection prefixes neutralized.
	foundProcess := false
	for _, r := range rows[2:] {
		if r[0] == string(model.StatsProcess) {
			foundProcess = true
			if !strings.HasPrefix(r[1], "'=") || !strings.HasPrefix(r[2], "'+") {
				t.Errorf("CSV formula prefix not neutralized: key=%q detail=%q", r[1], r[2])
			}
		}
	}
	if !foundProcess {
		t.Fatalf("process dimension missing from CSV export:\n%s", string(csvBytes))
	}

	// Unsupported format returns an error.
	if _, err := h.s.ExportTrafficStats(model.StatsToday, "xml"); err == nil {
		t.Fatal("expected error for unsupported export format")
	}

	// SetStatsRetentionDays helper on Service works.
	h.s.SetStatsRetentionDays(30)
	h.s.stats.mu.Lock()
	gotRet := h.s.stats.retentionDays
	h.s.stats.mu.Unlock()
	if gotRet != 30 {
		t.Fatalf("SetStatsRetentionDays(30) set %d", gotRet)
	}
}
