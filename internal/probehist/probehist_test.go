package probehist

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

var testKey = bytes.Repeat([]byte{7}, keySize)

// newStore opens an enabled store in a new directory.
func newStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	return reopen(t, filepath.Join(t.TempDir(), "probe-history.json"), c), c
}

func reopen(t *testing.T, path string, c *clock) *Store {
	t.Helper()
	s, err := Open(Options{Path: path, Key: testKey, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	s.SetEnabled(true)
	return s
}

func record1(t *testing.T, s *Store, sm Sample) {
	t.Helper()
	if err := s.Record(s.Begin(), sm); err != nil {
		t.Fatal(err)
	}
}

func intp(n int) *int { return &n }

func dirNames(t *testing.T, s *Store) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Dir(s.path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestProbeHistorySummary(t *testing.T) {
	s, c := newStore(t)
	first := c.now()
	for _, sm := range []Sample{
		{IP: "203.0.113.10", ASN: "AS64500", Country: "JP", Kind: model.IPKindDatacenter, IPPure: intp(18), IPQuery: intp(0)},
		{}, // failed: neither a change nor an address
		{IP: "::ffff:203.0.113.10", Kind: model.IPKindUnknown},
		{IP: "203.0.113.12", ASN: "AS64501", Country: "JP", Kind: model.IPKindISP},
		{IP: "203.0.113.10", ASN: "AS64501", Country: "JP", Kind: model.IPKindISP},
	} {
		sm.Exit = "东京 03"
		record1(t, s, sm)
		c.add(time.Hour)
	}
	record1(t, s, Sample{Exit: "other", IP: "198.51.100.1"})

	h := s.Summary("东京 03")
	if h.Samples != 5 || h.Valid != 4 || h.DistinctIPv4 != 2 || h.DistinctIPv6 != 0 || h.IPChanges != 2 || h.ASNChanges != 1 || h.KindChanges != 1 {
		t.Errorf("summary = %+v", h)
	}
	if !h.Enabled || !h.First.Equal(first) || !h.Last.Equal(first.Add(4*time.Hour)) {
		t.Errorf("enabled %v, first %v, last %v", h.Enabled, h.First, h.Last)
	}
	var addrs []int
	for _, p := range h.Recent {
		addrs = append(addrs, p.Addr)
	}
	if fmt.Sprint(addrs) != "[1 2 1 0 1]" {
		t.Errorf("addresses, newest first = %v", addrs)
	}
	if p := h.Recent[4]; !p.OK || p.ASN != "AS64500" || p.Country != "JP" || p.Kind != model.IPKindDatacenter ||
		p.IPPure == nil || *p.IPPure != 18 || p.IPQuery == nil || *p.IPQuery != 0 {
		t.Errorf("oldest = %+v", p)
	}
	if p := h.Recent[2]; p.IPPure != nil || p.IPQuery != nil || p.Kind != "" {
		t.Errorf("values that were not obtained = %+v", p)
	}
	if h.Recent[3].OK {
		t.Error("the failed check is OK")
	}
	if h := s.Summary("never checked"); h.Samples != 0 || !h.First.IsZero() || h.Recent != nil {
		t.Errorf("no records = %+v", h)
	}

	// The same after a restart.
	want, _ := json.Marshal(h)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(reopen(t, s.path, c).Summary("东京 03"))
	if string(got) != string(want) {
		t.Errorf("after reopening:\n%s\nwant\n%s", got, want)
	}
}

func TestProbeHistoryRecentLimit(t *testing.T) {
	s, c := newStore(t)
	for i := range recentCount + 5 {
		record1(t, s, Sample{Exit: "n", IP: "203.0.113.1", IPPure: intp(i)})
		c.add(time.Minute)
	}
	h := s.Summary("n")
	if h.Samples != recentCount+5 || len(h.Recent) != recentCount || *h.Recent[0].IPPure != recentCount+4 {
		t.Errorf("samples %d, recent %d, newest %d", h.Samples, len(h.Recent), *h.Recent[0].IPPure)
	}
}

func TestProbeHistoryDirectNetwork(t *testing.T) {
	s, _ := newStore(t)
	for _, v := range [][2]string{ // network, address
		{"en0|192.0.2.1", "203.0.113.1"},
		{"en0|192.0.2.254", "198.51.100.1"}, // another network: not a change
		{"", "198.51.100.77"},               // unknown network: compared with nothing
		{"en0|192.0.2.1", "203.0.113.1"},
		{"", "198.51.100.78"},
		{"en0|192.0.2.1", "203.0.113.2"}, // the only change
	} {
		record1(t, s, Sample{Exit: model.ProbeDirect, Network: v[0], IP: v[1]})
	}
	record1(t, s, Sample{Exit: model.ProbeDirect, Network: "en0|192.0.2.99"}) // failed: does not count
	if h := s.Summary(model.ProbeDirect); h.Valid != 6 || h.IPChanges != 1 || h.Networks != 3 {
		t.Errorf("direct = %+v", h)
	}

	// A node does not depend on the network, and it is not stored.
	record1(t, s, Sample{Exit: "n", Network: "a", IP: "203.0.113.1"})
	record1(t, s, Sample{Exit: "n", Network: "b", IP: "203.0.113.2"})
	if h := s.Summary("n"); h.IPChanges != 1 || h.Networks != 0 {
		t.Errorf("node = %+v", h)
	}
	if n := s.records[len(s.records)-1].Network; n != "" {
		t.Errorf("a node's record has the network %q", n)
	}
}

// An address, its ASN and its type are compared within one family.
func TestProbeHistoryFamily(t *testing.T) {
	const a4, b4, a6, b6 = "203.0.113.1", "203.0.113.2", "2001:db8::1", "2001:db8::2"
	for _, exit := range []string{"n", model.ProbeDirect} {
		s, c := newStore(t)
		add := func(network, ip, asn, kind string) {
			record1(t, s, Sample{Exit: exit, Network: network, IP: ip, ASN: asn, Kind: kind})
		}
		add("home", a6, "AS64500", model.IPKindISP)
		add("home", a4, "AS64501", model.IPKindDatacenter)
		add("home", a6, "AS64500", model.IPKindISP)
		add("home", "::ffff:"+a4, "AS64501", model.IPKindDatacenter)
		h := s.Summary(exit)
		if h.Valid != 4 || h.DistinctIPv4 != 1 || h.DistinctIPv6 != 1 || h.IPChanges != 0 || h.ASNChanges != 0 || h.KindChanges != 0 {
			t.Errorf("%s: one address of each family: %+v", exit, h)
		}
		if p := h.Recent; p[0].Family != 4 || p[1].Family != 6 || p[0].Addr != 2 || p[1].Addr != 1 {
			t.Errorf("%s: recent = %+v", exit, p)
		}
		add("home", b6, "AS64502", model.IPKindMobile)
		add("home", a4, "AS64501", model.IPKindDatacenter)
		record1(t, s, Sample{Exit: exit, Network: "home"}) // failed: of no family
		h = reopen(t, s.path, c).Summary(exit)
		if h.DistinctIPv4 != 1 || h.DistinctIPv6 != 2 || h.IPChanges != 1 || h.ASNChanges != 1 || h.KindChanges != 1 || h.Recent[0].Family != 0 {
			t.Errorf("%s: another IPv6 address: %+v", exit, h)
		}
		add("office", b6, "AS64500", "")
		add("office", b4, "AS64500", "")
		want := 2
		if exit == model.ProbeDirect {
			want = 1 // nothing to compare the new network with
		}
		if h := s.Summary(exit); h.IPChanges != want || h.DistinctIPv4 != 2 || h.DistinctIPv6 != 2 {
			t.Errorf("%s: another network: %+v", exit, h)
		}
	}
}

// Types are compared when the same sources had a say in them, and one change
// is counted once however many sets of sources saw it.
func TestProbeHistoryKindSources(t *testing.T) {
	const m, r, d = model.IPKindMobile, model.IPKindResidential, model.IPKindDatacenter
	var (
		both  = []string{model.SourceIPQuery, model.SourceIPPure}
		pure  = []string{model.SourceIPPure}
		query = []string{model.SourceIPQuery}
		lists = []string{model.SourceIPQuery, model.SourceIPPure, "aws", "google", "oracle", "cloudflare"}
		asn   = []string{model.SourceIPQuery, model.SourceIPPure, ipquality.FromASN}
	)
	type check struct {
		kind string
		from []string
	}
	for name, c := range map[string]struct {
		in   []check
		want int
	}{
		"one missing for a while":       {[]check{{m, both}, {r, pure}, {r, pure}, {m, both}, {"", nil}, {m, both}}, 0},
		"order of the names":            {[]check{{m, both}, {m, []string{model.SourceIPPure, model.SourceIPQuery}}, {r, both}}, 1},
		"changed":                       {[]check{{m, both}, {r, both}}, 1},
		"changed while one was missing": {[]check{{m, both}, {r, pure}, {d, both}}, 1},
		"changed among the fewer":       {[]check{{m, both}, {r, pure}, {d, pure}, {m, query}}, 1},
		"one change seen by both sets":  {[]check{{r, both}, {r, pure}, {d, pure}, {d, both}}, 1},
		"and the other way round":       {[]check{{r, pure}, {r, both}, {d, both}, {d, pure}}, 1},
		"back again":                    {[]check{{r, both}, {r, pure}, {d, pure}, {d, both}, {r, both}, {r, pure}}, 2},
		"no risk source":                {[]check{{d, nil}, {m, both}, {d, nil}, {r, nil}}, 1},
		"lists on for a while":          {[]check{{r, both}, {model.IPKindConflict, lists}, {r, both}, {model.IPKindConflict, lists}}, 0},
		"one list expired":              {[]check{{model.IPKindConflict, lists}, {r, lists[:5]}, {model.IPKindConflict, lists}}, 0},
		"changed with the lists on":     {[]check{{r, both}, {model.IPKindConflict, lists}, {d, lists}, {d, both}}, 1},
		"known to the ASN database":     {[]check{{r, both}, {model.IPKindConflict, asn}, {r, both}}, 0},
		"unknown between":               {[]check{{r, both}, {model.IPKindUnknown, both}, {r, both}}, 0},
	} {
		s, clk := newStore(t)
		for _, v := range c.in {
			record1(t, s, Sample{Exit: "n", IP: "203.0.113.1", Kind: v.kind, KindSources: v.from})
		}
		for _, s := range []*Store{s, reopen(t, s.path, clk)} {
			if h := s.Summary("n"); h.KindChanges != c.want {
				t.Errorf("%s: %d changes, want %d", name, h.KindChanges, c.want)
			}
		}
	}
}

func TestProbeHistoryNoPlainText(t *testing.T) {
	s, _ := newStore(t)
	record1(t, s, Sample{
		Exit: "机场 Tokyo-03", IP: "203.0.113.10", ASN: "AS64500 Example Cloud",
		Country: "<html>", Kind: "whatever", KindSources: []string{model.SourceIPQuery}, IPPure: intp(101), IPQuery: intp(-1),
	})
	record1(t, s, Sample{Exit: model.ProbeDirect, Network: "en0|192.0.2.1", IP: "2001:db8::1234", Kind: model.IPKindISP, KindSources: []string{"somebody", "tor", "203.0.113.10", model.SourceIPPure, "aws"}})
	b, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(`"ks":["IPPure","aws"]`)) {
		t.Errorf("the known names are not kept: %s", b)
	}
	for _, plain := range []string{
		"203.0.113.10", "2001:db8", "机场", "Tokyo", "DIRECT", "en0", "192.0.2.1", "Example", "html", "whatever", "101", "-1", "IPQuery", "somebody", "tor",
	} {
		if bytes.Contains(b, []byte(plain)) {
			t.Errorf("the file contains %q: %s", plain, b)
		}
	}
	// The key handed in is not the one the digests use.
	raw := &Store{key: testKey}
	if bytes.Contains(b, []byte(raw.digest("addr", "203.0.113.10"))) {
		t.Error("the digests use the key as handed in")
	}
	if !bytes.Contains(b, []byte(s.digest("addr", "203.0.113.10"))) {
		t.Error("the address's digest is missing")
	}
	if d, err := base64.RawStdEncoding.DecodeString(s.digest("addr", "x")); err != nil || len(d) != 32 {
		t.Errorf("digest of %d bytes, %v", len(d), err)
	}
	if fi, err := os.Stat(s.path); err != nil {
		t.Error(err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestProbeHistoryDisabled(t *testing.T) {
	s, _ := newStore(t)
	s.SetEnabled(false)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if n := dirNames(t, s); len(n) != 0 {
		t.Errorf("files while disabled: %v", n)
	}

	s, _ = newStore(t)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	tok := s.Begin()
	s.SetEnabled(false)
	if err := s.Record(tok, Sample{Exit: "n", IP: "203.0.113.2"}); err != nil {
		t.Fatal(err)
	}
	if h := s.Summary("n"); h.Enabled || h.Samples != 1 {
		t.Errorf("after turning it off = %+v", h)
	}
}

func TestProbeHistoryClear(t *testing.T) {
	s, c := newStore(t)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	for _, n := range []string{"probe-history.json.bad", ".probe-history.json.tmp-1", "other.json"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(s.path), n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	late := s.Begin()
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if n := dirNames(t, s); len(n) != 1 || n[0] != "other.json" {
		t.Errorf("files after Clear: %v", n)
	}
	for _, tok := range []Token{late, {}} {
		if err := s.Record(tok, Sample{Exit: "n", IP: "203.0.113.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if h := s.Summary("n"); h.Samples != 0 {
		t.Errorf("a check from before Clear was recorded: %+v", h)
	}
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.2"})
	if h := reopen(t, s.path, c).Summary("n"); h.Samples != 1 {
		t.Errorf("a check from after Clear = %+v", h)
	}
}

// Checks finishing while the history is cleared: none of them may be left,
// in memory or in the file.
func TestProbeHistoryClearConcurrent(t *testing.T) {
	s, c := newStore(t)
	var wg sync.WaitGroup
	for range 20 {
		tok := s.Begin()
		wg.Go(func() {
			if err := s.Record(tok, Sample{Exit: "n", IP: "203.0.113.1"}); err != nil {
				t.Error(err)
			}
			s.Summary("n")
		})
	}
	if err := s.Clear(); err != nil {
		t.Error(err)
	}
	wg.Wait()
	if h := s.Summary("n"); h.Samples != 0 {
		t.Errorf("in memory: %+v", h)
	}
	if h := reopen(t, s.path, c).Summary("n"); h.Samples != 0 {
		t.Errorf("in the file: %+v", h)
	}
}

func TestProbeHistoryRetention(t *testing.T) {
	s, c := newStore(t)
	record1(t, s, Sample{Exit: "old", IP: "203.0.113.1"})
	c.add(20 * 24 * time.Hour)
	record1(t, s, Sample{Exit: "new", IP: "203.0.113.2"})
	old := s.digest("exit", "old")
	c.add(11 * 24 * time.Hour)

	if s.Summary("old").Samples != 0 || s.Summary("new").Samples != 1 {
		t.Error("a record past 30 days is still summed up, or a newer one is gone")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(s.path)
	if err != nil || bytes.Contains(b, []byte(old)) {
		t.Errorf("Close kept the expired record in the file (%v)", err)
	}

	// Opening is enough, without recording or closing; the last record
	// takes the file with it.
	c.add(20 * 24 * time.Hour)
	reopen(t, s.path, c)
	if n := dirNames(t, s); len(n) != 0 {
		t.Errorf("files when everything has expired: %v", n)
	}
}

// The clock is set back between checks: they stay in the order they ran in,
// and none is later than now.
func TestProbeHistoryClockSetBack(t *testing.T) {
	s, c := newStore(t)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1", IPPure: intp(1)})
	c.add(time.Hour)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1", IPPure: intp(2)})
	c.add(-30 * time.Minute)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.2", IPPure: intp(3)})
	for _, s := range []*Store{s, reopen(t, s.path, c)} {
		h := s.Summary("n")
		if h.IPChanges != 1 || !h.Last.Equal(c.now()) || h.First.After(h.Last) {
			t.Errorf("changes %d, first %v, last %v, now %v", h.IPChanges, h.First, h.Last, c.now())
		}
		var order []int
		for _, p := range h.Recent {
			order = append(order, *p.IPPure)
			if p.At.After(c.now()) {
				t.Errorf("a check in the future: %v", p.At)
			}
		}
		if fmt.Sprint(order) != "[3 2 1]" {
			t.Errorf("newest first = %v", order)
		}
	}
}

// Checks and leftover files dated by a clock that was a year ahead expire
// 30 days after it was put right.
func TestProbeHistoryClockWasAhead(t *testing.T) {
	s, c := newStore(t)
	const ahead = 365 * 24 * time.Hour
	c.add(ahead)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	bad := s.path + badSuffix
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(bad, c.now(), c.now()); err != nil {
		t.Fatal(err)
	}
	c.add(-ahead)
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if h := s.Summary("n"); h.Samples != 1 || !h.Last.Equal(c.now()) {
		t.Errorf("once the clock is right: %+v", h)
	}
	c.add(retention + time.Hour)
	reopen(t, s.path, c)
	if n := dirNames(t, s); len(n) != 0 {
		t.Errorf("files past 30 days: %v", n)
	}
}

// Some machines start with the clock years back, until it is synchronized.
// That must not make the history look expired afterwards.
func TestProbeHistoryClockReset(t *testing.T) {
	s, c := newStore(t)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	at := c.now()
	c.add(-at.Sub(time.Unix(0, 0)))
	s = reopen(t, s.path, c)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	c.add(at.Sub(c.now()) + time.Hour)
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	if h := reopen(t, s.path, c).Summary("n"); h.Samples != 1 || !h.Last.Equal(at) {
		t.Errorf("after the clock was synchronized: %+v", h)
	}
}

// Expired records leave the disk while the program keeps running, whether
// recording is on or off.
func TestProbeHistoryPrune(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%v", on), func(t *testing.T) {
			s, c := newStore(t)
			record1(t, s, Sample{Exit: "old", IP: "203.0.113.1"})
			c.add(20 * 24 * time.Hour)
			record1(t, s, Sample{Exit: "new", IP: "203.0.113.2"})
			for _, n := range []string{s.path + badSuffix, filepath.Join(filepath.Dir(s.path), ".probe-history.json.tmp-1")} {
				if err := os.WriteFile(n, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(n, c.now(), c.now()); err != nil {
					t.Fatal(err)
				}
			}
			s.SetEnabled(on)

			c.add(11 * 24 * time.Hour)
			s.Summary("old") // drops it in memory only
			if err := s.Prune(); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(s.path)
			if err != nil || bytes.Contains(b, []byte(s.digest("exit", "old"))) || !bytes.Contains(b, []byte(s.digest("exit", "new"))) {
				t.Errorf("the file after 31 days: %s, %v", b, err)
			}
			if n := dirNames(t, s); len(n) != 3 {
				t.Errorf("files not expired yet: %v", n)
			}

			c.add(20 * 24 * time.Hour)
			if err := s.Prune(); err != nil {
				t.Fatal(err)
			}
			if n := dirNames(t, s); len(n) != 0 {
				t.Errorf("files when everything has expired: %v", n)
			}
		})
	}
}

func TestProbeHistoryCap(t *testing.T) {
	s, c := newStore(t)
	f := file{Version: fileVersion}
	for i := range maxRecords + 10 {
		f.Records = append(f.Records, record{At: c.now().Unix() + int64(i), Exit: s.digest("exit", "n"), IPPure: intp(1)})
	}
	b, _ := json.Marshal(f)
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	first := c.now()
	c.add(3 * time.Hour)
	s = reopen(t, s.path, c)
	if h := s.Summary("n"); h.Samples != maxRecords || !h.First.Equal(first.Add(10*time.Second)) {
		t.Errorf("samples %d, first %v", h.Samples, h.First)
	}
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	if h := s.Summary("n"); h.Samples != maxRecords || h.Valid != 1 {
		t.Errorf("after one more: samples %d, valid %d", h.Samples, h.Valid)
	}

	// Not even records from the future push out a new one.
	c.add(-4 * time.Hour)
	s = reopen(t, s.path, c)
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.2"})
	if h := s.Summary("n"); h.Samples != maxRecords || h.Valid != 2 || !h.Recent[0].OK {
		t.Errorf("after the clock was set back: samples %d, valid %d, newest %+v", h.Samples, h.Valid, h.Recent[0])
	}
}

func TestProbeHistoryDamagedFile(t *testing.T) {
	for name, content := range map[string]string{
		"truncated": `{"version":1,"records":[{"t":17`,
		"empty":     "",
		"null":      "null",
		"version":   `{"version":99,"records":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, c := newStore(t)
			if err := os.WriteFile(s.path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(s.path, c.now(), c.now()); err != nil {
				t.Fatal(err)
			}
			s = reopen(t, s.path, c)
			if b, err := os.ReadFile(s.path + badSuffix); err != nil || string(b) != content {
				t.Errorf("set aside: %q, %v", b, err)
			}
			record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
			if h := reopen(t, s.path, c).Summary("n"); h.Samples != 1 {
				t.Errorf("new history = %+v", h)
			}
			// It expires like the records in it.
			c.add(31 * 24 * time.Hour)
			reopen(t, s.path, c)
			if n := dirNames(t, s); len(n) != 0 {
				t.Errorf("files past 30 days: %v", n)
			}
		})
	}
}

// A file that cannot be read is neither replaced nor given up.
func TestProbeHistoryUnreadableFile(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "probe-history.json")
	if err := os.Mkdir(path, 0o700); err != nil { // reading a directory fails everywhere
		t.Fatal(err)
	}
	s := reopen(t, path, c)
	if h := s.Summary("n"); h.Samples != 0 {
		t.Errorf("summary = %+v", h)
	}
	err := s.Record(s.Begin(), Sample{Exit: "node-a", IP: "203.0.113.1"})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "node-a") || strings.Contains(err.Error(), "203.0.113.1") {
		t.Errorf("the error tells the node or the address: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Error("the unreadable file was replaced")
	}

	s = reopen(t, path, c)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	if h := s.Summary("n"); h.Samples != 1 {
		t.Errorf("once readable again = %+v", h)
	}
}

// A record that could not be saved is saved by Close; nothing is recorded
// after it.
func TestProbeHistoryClose(t *testing.T) {
	s, c := newStore(t)
	if err := os.Mkdir(s.path, 0o700); err != nil { // the rename over it fails
		t.Fatal(err)
	}
	if err := s.Record(s.Begin(), Sample{Exit: "n", IP: "203.0.113.1"}); err == nil {
		t.Fatal("saving over a directory succeeded")
	}
	if h := s.Summary("n"); h.Samples != 1 {
		t.Errorf("not saved = %+v", h)
	}
	if err := os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	record1(t, s, Sample{Exit: "n", IP: "203.0.113.1"})
	if h := reopen(t, s.path, c).Summary("n"); h.Samples != 1 {
		t.Errorf("after Close = %+v", h)
	}
}

func TestProbeHistoryOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.json")
	if _, err := Open(Options{Path: path, Key: testKey[:16]}); err == nil {
		t.Error("a short key was accepted")
	}
	if _, err := Open(Options{Key: testKey}); err == nil {
		t.Error("an empty path was accepted")
	}
}

// Compared and UnknownNetwork tell whether "no change" says anything: one
// check in each network, or checks of unknown networks, compare nothing.
func TestProbeHistoryCompared(t *testing.T) {
	const a4, b4, a6 = "203.0.113.1", "203.0.113.2", "2001:db8::1"
	type check struct{ network, ip string }
	type sum struct{ valid, compared, unknown, networks, changes int }
	for _, c := range []struct {
		what         string
		in           []check
		direct, node sum
	}{
		{"once", []check{{"home", a4}}, sum{1, 0, 0, 1, 0}, sum{valid: 1}},
		{"twice", []check{{"home", a4}, {"home", a4}}, sum{2, 1, 0, 1, 0}, sum{valid: 2, compared: 1}},
		{"failed between", []check{{"home", a4}, {"home", ""}, {"home", a4}}, sum{2, 1, 0, 1, 0}, sum{valid: 2, compared: 1}},
		{"one of each family", []check{{"home", a4}, {"home", a6}}, sum{2, 0, 0, 1, 0}, sum{valid: 2}},
		{"two networks", []check{{"home", a4}, {"office", b4}}, sum{2, 0, 0, 2, 0}, sum{valid: 2, compared: 1, changes: 1}},
		{"two networks twice", []check{{"home", a4}, {"office", b4}, {"home", a4}, {"office", b4}}, sum{4, 2, 0, 2, 0}, sum{valid: 4, compared: 3, changes: 3}},
		{"unknown", []check{{"", a4}, {"", b4}, {"", a4}}, sum{3, 0, 3, 1, 0}, sum{valid: 3, compared: 2, changes: 2}},
		{"one known", []check{{"home", a4}, {"", b4}, {"", a4}, {"", b4}}, sum{4, 0, 3, 2, 0}, sum{valid: 4, compared: 3, changes: 3}},
		{"changed", []check{{"home", a4}, {"", a4}, {"home", b4}}, sum{3, 1, 1, 2, 1}, sum{valid: 3, compared: 2, changes: 1}},
	} {
		s, clk := newStore(t)
		for _, v := range c.in {
			for _, exit := range []string{model.ProbeDirect, "n"} {
				record1(t, s, Sample{Exit: exit, Network: v.network, IP: v.ip})
			}
		}
		for _, s := range []*Store{s, reopen(t, s.path, clk)} {
			for exit, want := range map[string]sum{model.ProbeDirect: c.direct, "n": c.node} {
				h := s.Summary(exit)
				if got := (sum{h.Valid, h.Compared, h.UnknownNetwork, h.Networks, h.IPChanges}); got != want {
					t.Errorf("%s, %s: %+v, want %+v", c.what, exit, got, want)
				}
			}
		}
	}
}
