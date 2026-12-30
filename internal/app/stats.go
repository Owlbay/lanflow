package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// 流量统计 (traffic statistics): the connection stream's byte counters are
// turned into per-day aggregates by device, domain, host, process, rule,
// proxy, destination country and inbound type (stats_store.go persists
// them under <DataDir>/stats, one JSON file per day).
//
// Accounting is by deltas: every snapshot of the active connections is
// compared with the previous one and only the bytes that arrived since
// are added, so open connections count as they grow and no byte is
// counted twice. A connection that disappears from the snapshot has had
// its bytes counted up to the last sample it appeared in.

const (
	statsBucketCap        = 500 // buckets kept per dimension per day; the rest folds into StatsOtherKey
	statsRouteCap         = 32  // route breakdown entries kept per hour/bucket; the rest folds into StatsOtherKey
	statsRetentionDays    = 90
	statsRetentionMinDays = 1
	statsRetentionMaxDays = 3650
	statsSeriesDays       = 30
	statsFlushInterval    = 5 * time.Minute
	statsDirtyFlushBytes  = 50 << 20 // 50 MiB dirty byte delta triggers an early flush
	statsEmitInterval     = 2 * time.Second
	statsIPCacheMax       = 4096
	statsDayLayout        = "2006-01-02"
)

// statsSample is the last byte totals seen for one connection ID.
type statsSample struct {
	up, down int64
	seenSeq  uint64
}

// statsDay is one day of aggregates.
type statsDay struct {
	date     string // statsDayLayout, local time
	hours    [24]model.StatsPoint
	dims     map[model.StatsDimension]map[string]model.StatsBucket
	dirty    bool
	fromDisk bool   // true once disk contents for this day are represented in memory
	file     string // the day's own file on disk, "" when it lives in its month's file or nowhere yet
}

func newStatsDay(date string) *statsDay {
	return &statsDay{date: date, dims: map[model.StatsDimension]map[string]model.StatsBucket{}}
}

// statsStore accumulates and serves the statistics. Its mutex is its own:
// it is never held with Service.mu.
type statsStore struct {
	mu      sync.Mutex
	dir     string
	now     func() time.Time
	country func(ip string) string // ISO code of a destination IP, "" when unknown

	days          map[string]*statsDay
	diskFiles     map[string]diskStatsFile // indexed on-disk stats files by full path
	retentionDays int                      // configured retention window (default statsRetentionDays)
	resetGen      uint64                   // bumps on reset() to guard lazy loads against stale reads
	dirtyBytes    int64                    // byte delta accumulated since last flush trigger
	dirtyWake     chan struct{}            // arms deferred periodic flush only when data is dirty
	flushWake     chan struct{}            // non-blocking wakeup for loop() on large dirty byte delta
	lastEmit      time.Time                // last TopicStats emit from connection stream
	emitPending   bool                     // throttled record() change waiting for next TopicStats emit
	prev          map[string]statsSample   // by connection ID
	prevSeq       uint64                   // monotonic tick for in-place prev pruning
	ips           map[string]string        // destination IP → country code (current generation)
	ipsPrev       map[string]string        // destination IP → country code (previous generation)
	gen           uint64                   // bumps on every change; the snapshot cache keys on it
	cache         map[string]cachedStats
	rewrite       map[string]bool // past months whose file must be written again (days expired)
	dayStart      time.Time       // cached local midnight start for dayKey
	dayEnd        time.Time       // cached local next-midnight bound for dayKey
	dayKey        string          // cached statsDayLayout for [dayStart, dayEnd)

	// histGen bumps when a day other than today changes (load, expiry,
	// reset, a late sample for yesterday); hist caches the aggregate of a
	// range's days before today, which the per-second recording of today
	// therefore leaves valid.
	histGen uint64
	hist    map[string]*statsAgg // by rangeKey
	keyBuf  [8]statsKey          // keysOf's result, reused (mu held)

	// logf reports a failing flush (flushLogged); nil = not reported.
	// flushErr is the last flush's error text, "" when it succeeded.
	logf     func(format string, args ...any)
	flushErr string

	// flushMu serializes load, lazy historical loading, flush, reset and
	// eviction, so a reset cannot slip in between a flush's snapshot and
	// its writes (or a lazy load's read and its merge).
	flushMu sync.Mutex
}

type cachedStats struct {
	gen  uint64
	hour string // the local day-hour the snapshot was built in
	st   model.TrafficStats
}

// newStatsStore returns an empty store over dir; call load to read what a
// previous run wrote.
func newStatsStore(dir string, now func() time.Time, country func(ip string) string) *statsStore {
	if now == nil {
		now = time.Now
	}
	if country == nil {
		country = func(string) string { return "" }
	}
	return &statsStore{
		dir:           dir,
		now:           now,
		country:       country,
		days:          map[string]*statsDay{},
		diskFiles:     map[string]diskStatsFile{},
		retentionDays: statsRetentionDays,
		dirtyWake:     make(chan struct{}, 1),
		flushWake:     make(chan struct{}, 1),
		prev:          map[string]statsSample{},
		ips:           map[string]string{},
		cache:         map[string]cachedStats{},
		rewrite:       map[string]bool{},
		hist:          map[string]*statsAgg{},
	}
}

// setRetentionDays updates the stats retention window, clamped to
// [statsRetentionMinDays, statsRetentionMaxDays].
func (s *statsStore) setRetentionDays(days int) {
	if days < statsRetentionMinDays {
		days = statsRetentionMinDays
	} else if days > statsRetentionMaxDays {
		days = statsRetentionMaxDays
	}
	s.mu.Lock()
	s.retentionDays = days
	s.mu.Unlock()
}

// shouldEmit reports whether the connection stream should emit TopicStats now,
// throttling steady-state updates to statsEmitInterval while emitting the
// leading edge immediately and flushing any trailing throttled change.
func (s *statsStore) shouldEmit(changed bool, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if changed {
		s.emitPending = true
	}
	if !s.emitPending {
		return false
	}
	if !s.lastEmit.IsZero() && !now.Before(s.lastEmit) && now.Sub(s.lastEmit) < statsEmitInterval {
		return false
	}
	s.emitPending = false
	s.lastEmit = now
	return true
}

// record accounts one snapshot of the active connections taken at now and
// reports whether anything changed.
func (s *statsStore) record(conns []model.Connection, now time.Time) bool {
	return s.recordWithDeltas(conns, nil, false, now)
}

// recordDeltas accounts one snapshot using byte deltas precomputed by
// connTracker, avoiding a duplicate previous-bytes map lookup per connection.
func (s *statsStore) recordDeltas(conns []model.Connection, deltas []connByteDelta, now time.Time) bool {
	return s.recordWithDeltas(conns, deltas, true, now)
}

func (s *statsStore) recordWithDeltas(conns []model.Connection, deltas []connByteDelta, usePrecomputed bool, now time.Time) bool {
	usePrecomputed = usePrecomputed && len(deltas) == len(conns)
	// Resolve any uncached destination IPs outside s.mu so MMDB lookups never
	// stall TrafficStats() UI reads.
	var needIPs []string
	s.mu.Lock()
	for _, c := range conns {
		if c.DstIP == "" || c.IsInner() || c.CaptureReturn {
			continue
		}
		if _, ok := s.ips[c.DstIP]; !ok {
			if _, okPrev := s.ipsPrev[c.DstIP]; !okPrev {
				needIPs = append(needIPs, c.DstIP)
			}
		}
	}
	s.mu.Unlock()
	var resolved map[string]string
	if len(needIPs) > 0 {
		resolved = make(map[string]string, len(needIPs))
		for _, ip := range needIPs {
			if _, dup := resolved[ip]; dup {
				continue
			}
			resolved[ip] = s.lookupCountry(ip)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(resolved) > 0 {
		for ip, code := range resolved {
			s.putIPLocked(ip, code)
		}
	}
	if !usePrecomputed {
		s.prevSeq++
	}
	seq := s.prevSeq
	changed := false
	var addedBytes int64
	var day *statsDay
	hour := now.Hour()
	for i, c := range conns {
		if c.IsInner() || c.CaptureReturn {
			continue // chain front hop or capture return leg: counted once on the outer/client connection
		}
		var du, dd, n int64
		if usePrecomputed {
			du, dd = deltas[i].du, deltas[i].dd
			if deltas[i].isNew {
				n = 1
			}
		} else {
			p, seen := s.prev[c.ID]
			s.prev[c.ID] = statsSample{up: c.Upload, down: c.Download, seenSeq: seq}
			du, dd = c.Upload-p.up, c.Download-p.down
			if du < 0 {
				du = 0
			}
			if dd < 0 {
				dd = 0
			}
			if !seen {
				n = 1
			}
		}
		if n == 0 && du == 0 && dd == 0 {
			continue
		}
		if day == nil {
			day = s.dayLocked(now)
		}
		changed = true
		addedBytes += du + dd
		route := statsRouteOf(c)
		pt := &day.hours[hour]
		pt.Upload += du
		pt.Download += dd
		pt.Requests += n
		pt.Routes = addRoute(pt.Routes, route, n, du, dd)
		for _, k := range s.keysOf(c) {
			s.addLocked(day, k.dim, k.key, k.detail, route, n, du, dd, now)
		}
	}
	if !usePrecomputed {
		for id, p := range s.prev {
			if p.seenSeq != seq {
				delete(s.prev, id)
			}
		}
	}
	if changed {
		day.dirty = true
		s.dirtyBytes += addedBytes
		if s.dirtyBytes >= statsDirtyFlushBytes {
			s.dirtyBytes = 0
			select {
			case s.flushWake <- struct{}{}:
			default:
			}
		} else if s.dirtyWake != nil {
			select {
			case s.dirtyWake <- struct{}{}:
			default:
			}
		}
		s.gen++
		if day.date != s.dateKeyLocked(s.now()) {
			s.histGen++ // a late sample for a day already in the history
		}
	}
	return changed
}

// statsKey is one bucket a connection belongs to.
type statsKey struct {
	dim         model.StatsDimension
	key, detail string
}

// statsRouteOf extracts the final outbound name (node, DIRECT, REJECT, …)
// for traffic attribution, using the outer return chain for MITM capture legs.
func statsRouteOf(c model.Connection) string {
	chains := c.Chains
	if c.CaptureLeg && len(c.CaptureReturnChains) > 0 {
		chains = c.CaptureReturnChains
	}
	if len(chains) == 0 {
		return ""
	}
	return chains[len(chains)-1]
}

// addRoute accumulates delta bytes and requests for route, capping the slice
// at twice statsRouteCap before folding the tail into StatsOtherKey.
func addRoute(routes []model.StatsRouteTraffic, route string, n, up, down int64) []model.StatsRouteTraffic {
	for i := range routes {
		if routes[i].Route == route {
			routes[i].Requests += n
			routes[i].Upload += up
			routes[i].Download += down
			return routes
		}
	}
	if len(routes) >= 2*statsRouteCap {
		routes = foldRoutes(routes, statsRouteCap)
		for i := range routes {
			if routes[i].Route == route {
				routes[i].Requests += n
				routes[i].Upload += up
				routes[i].Download += down
				return routes
			}
		}
	}
	return append(routes, model.StatsRouteTraffic{
		Route:    route,
		Requests: n,
		Upload:   up,
		Download: down,
	})
}

// sortRoutes orders route entries biggest total first, then most requests, then route name.
func sortRoutes(rs []model.StatsRouteTraffic) {
	sort.Slice(rs, func(i, j int) bool {
		a, b := &rs[i], &rs[j]
		if a.Total() != b.Total() {
			return a.Total() > b.Total()
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Route < b.Route
	})
}

// foldRoutes keeps the keep biggest non-StatsOtherKey routes and folds the rest into StatsOtherKey.
func foldRoutes(rs []model.StatsRouteTraffic, keep int) []model.StatsRouteTraffic {
	if len(rs) == 0 {
		return nil
	}
	rest := make([]model.StatsRouteTraffic, 0, len(rs))
	var other model.StatsRouteTraffic
	hasOther := false
	for _, r := range rs {
		if r.Route == model.StatsOtherKey {
			other.Requests += r.Requests
			other.Upload += r.Upload
			other.Download += r.Download
			hasOther = true
			continue
		}
		rest = append(rest, r)
	}
	if len(rest) <= keep {
		return rs
	}
	sortRoutes(rest)
	other.Route = model.StatsOtherKey
	for _, r := range rest[keep:] {
		other.Requests += r.Requests
		other.Upload += r.Upload
		other.Download += r.Download
	}
	out := make([]model.StatsRouteTraffic, 0, keep+1)
	out = append(out, rest[:keep]...)
	if hasOther || other.Requests > 0 || other.Upload > 0 || other.Download > 0 {
		out = append(out, other)
	}
	sortRoutes(out)
	return out
}

// cloneSortedRoutes returns a fresh sorted copy of rs (or nil when empty) so
// returned snapshots never share mutable backing arrays with store state.
func cloneSortedRoutes(rs []model.StatsRouteTraffic) []model.StatsRouteTraffic {
	if len(rs) == 0 {
		return nil
	}
	out := slices.Clone(rs)
	sortRoutes(out)
	return out
}

// mergeRoutesInPlace folds add into an owned dst slice without mutating add.
func mergeRoutesInPlace(dst, add []model.StatsRouteTraffic) []model.StatsRouteTraffic {
	for _, r := range add {
		dst = addRoute(dst, r.Route, r.Requests, r.Upload, r.Download)
	}
	return dst
}

// mergeRoutesNew returns a newly allocated, sorted slice combining a and b
// without mutating either input slice.
func mergeRoutesNew(a, b []model.StatsRouteTraffic) []model.StatsRouteTraffic {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	out := make([]model.StatsRouteTraffic, 0, len(a)+len(b))
	out = append(out, a...)
	out = mergeRoutesInPlace(out, b)
	out = foldRoutes(out, statsRouteCap)
	sortRoutes(out)
	return out
}

// keysOf maps a connection to its bucket in every dimension. The result
// lives in s.keyBuf (mu held) and is valid until the next call.
func (s *statsStore) keysOf(c model.Connection) []statsKey {
	host := statsHost(c.Host)
	domain := registrableDomain(host)
	chains := c.Chains
	if c.CaptureLeg && len(c.CaptureReturnChains) > 0 {
		chains = c.CaptureReturnChains
	}
	group, node := "", ""
	if len(chains) > 0 {
		group, node = chains[0], chains[len(chains)-1]
	}
	proxyKey := group
	if node != group {
		proxyKey = group + "/" + node
	}
	s.keyBuf = [8]statsKey{
		{model.StatsDevice, c.SourceIP, ""},
		{model.StatsDomain, domain, ""},
		{model.StatsHost, host, domain},
		{model.StatsProcess, c.Process, c.ProcessPath},
		{model.StatsRule, c.Rule + "," + c.RulePayload, c.RulePayload},
		{model.StatsProxy, proxyKey, node},
		{model.StatsCountry, s.countryLocked(c.DstIP), ""},
		{model.StatsInbound, c.Type, ""},
	}
	return s.keyBuf[:]
}

func (s *statsStore) lookupCountry(ip string) string {
	p := net.ParseIP(ip)
	if p == nil {
		return ""
	}
	switch {
	case p.IsLoopback(), p.IsPrivate(), p.IsLinkLocalUnicast(), p.IsUnspecified(), isFakeIP(p):
		return ""
	default:
		return strings.ToUpper(s.country(ip))
	}
}

// putIPLocked stores ip->code using two-generation rotation so the cache
// never suffers a sudden cold-start flush.
func (s *statsStore) putIPLocked(ip, code string) {
	const genCap = statsIPCacheMax / 2
	if len(s.ips) >= genCap {
		s.ipsPrev = s.ips
		s.ips = make(map[string]string, genCap)
	}
	s.ips[ip] = code
}

// countryLocked resolves a destination IP's country through a bounded cache.
func (s *statsStore) countryLocked(ip string) string {
	if ip == "" {
		return ""
	}
	if code, ok := s.ips[ip]; ok {
		return code
	}
	if code, ok := s.ipsPrev[ip]; ok {
		s.putIPLocked(ip, code)
		return code
	}
	code := s.lookupCountry(ip)
	s.putIPLocked(ip, code)
	return code
}

// isFakeIP reports the core's fake-ip range (198.18.0.0/15), whose
// addresses say nothing about the destination.
func isFakeIP(p net.IP) bool {
	v4 := p.To4()
	return v4 != nil && v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

// dateKeyLocked formats t as statsDayLayout, reusing the cached local day string
// within the same calendar day.
func (s *statsStore) dateKeyLocked(t time.Time) string {
	if s.dayKey != "" && !t.Before(s.dayStart) && t.Before(s.dayEnd) && t.Location() == s.dayStart.Location() {
		return s.dayKey
	}
	start := startOfDay(t)
	s.dayStart = start
	s.dayEnd = start.AddDate(0, 0, 1)
	s.dayKey = start.Format(statsDayLayout)
	return s.dayKey
}

// dayLocked returns (creating it) the day holding now.
func (s *statsStore) dayLocked(now time.Time) *statsDay {
	k := s.dateKeyLocked(now)
	d, ok := s.days[k]
	if !ok {
		d = newStatsDay(k)
		s.days[k] = d
	}
	return d
}

// addLocked adds to one bucket, folding the dimension down when it holds
// twice the cap (flush folds it to the cap itself).
func (s *statsStore) addLocked(day *statsDay, dim model.StatsDimension, key, detail, route string, n, up, down int64, now time.Time) {
	m := day.dims[dim]
	if m == nil {
		m = map[string]model.StatsBucket{}
		day.dims[dim] = m
	}
	b, ok := m[key]
	if !ok {
		if len(m) >= 2*statsBucketCap {
			foldBuckets(m, statsBucketCap)
		}
		b = model.StatsBucket{Key: key}
	}
	if detail != "" {
		b.Detail = detail
	}
	b.Requests += n
	b.Upload += up
	b.Download += down
	b.Routes = addRoute(b.Routes, route, n, up, down)
	if now.After(b.LastSeen) {
		b.LastSeen = now
	}
	m[key] = b
}

// foldBuckets keeps the keep biggest buckets of m (by total bytes, then
// requests) and adds the rest to the StatsOtherKey bucket.
func foldBuckets(m map[string]model.StatsBucket, keep int) {
	rest := make([]model.StatsBucket, 0, len(m))
	for k, b := range m {
		if k != model.StatsOtherKey {
			rest = append(rest, b)
		}
	}
	if len(rest) <= keep {
		return
	}
	sortBuckets(rest)
	other, ok := m[model.StatsOtherKey]
	if !ok {
		other = model.StatsBucket{Key: model.StatsOtherKey}
	} else {
		other.Routes = slices.Clone(other.Routes)
	}
	for _, b := range rest[keep:] {
		other.Requests += b.Requests
		other.Upload += b.Upload
		other.Download += b.Download
		other.Routes = mergeRoutesInPlace(other.Routes, b.Routes)
		if b.LastSeen.After(other.LastSeen) {
			other.LastSeen = b.LastSeen
		}
		delete(m, b.Key)
	}
	other.Routes = foldRoutes(other.Routes, statsRouteCap)
	m[model.StatsOtherKey] = other
}

// sortBuckets orders biggest total first, then most requests, then key.
func sortBuckets(bs []model.StatsBucket) {
	sort.Slice(bs, func(i, j int) bool {
		a, b := &bs[i], &bs[j]
		if a.Total() != b.Total() {
			return a.Total() > b.Total()
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Key < b.Key
	})
}

// ---- ranges and snapshots ----

// startOfDay is midnight before t, local time.
func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// rangeStart is the first instant of rangeKey as of now; zero for StatsAll.
func rangeStart(rangeKey string, now time.Time) time.Time {
	day := startOfDay(now)
	switch rangeKey {
	case model.StatsWeek:
		wd := int(day.Weekday()+6) % 7 // Monday = 0
		return day.AddDate(0, 0, -wd)
	case model.StatsMonth:
		return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, day.Location())
	case model.StatsAll:
		return time.Time{}
	default:
		return day
	}
}

// statsNeedSince returns the earliest day key required to serve rangeKey
// (including the 30-day chart series for non-Today ranges), or "" for StatsAll.
func statsNeedSince(rangeKey string, now time.Time) string {
	switch rangeKey {
	case model.StatsAll:
		return ""
	case model.StatsWeek, model.StatsMonth:
		since := rangeStart(rangeKey, now)
		seriesStart := startOfDay(now).AddDate(0, 0, 1-statsSeriesDays)
		if seriesStart.Before(since) {
			since = seriesStart
		}
		return since.Format(statsDayLayout)
	default:
		return startOfDay(now).Format(statsDayLayout)
	}
}

// snapshot builds (or serves from the cache) the statistics of rangeKey,
// lazily loading any historical files covering the requested range.
// Returned TrafficStats slices and maps are immutable snapshots and must not
// be mutated by callers.
func (s *statsStore) snapshot(rangeKey string) model.TrafficStats {
	switch rangeKey {
	case model.StatsWeek, model.StatsMonth, model.StatsAll:
	default:
		rangeKey = model.StatsToday
	}
	now := s.now()
	needSince := statsNeedSince(rangeKey, now)
	hour := now.Format("2006-01-02T15")

	s.mu.Lock()
	if !s.hasUnloadedLocked(needSince) {
		if c, ok := s.cache[rangeKey]; ok && c.gen == s.gen && c.hour == hour {
			st := c.st
			s.mu.Unlock()
			return st
		}
		st := s.buildLocked(rangeKey, now)
		s.cache[rangeKey] = cachedStats{gen: s.gen, hour: hour, st: st}
		s.mu.Unlock()
		return st
	}
	s.mu.Unlock()

	s.ensureLoaded(needSince, now)

	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.cache[rangeKey]; ok && c.gen == s.gen && c.hour == hour {
		return c.st
	}
	st := s.buildLocked(rangeKey, now)
	s.cache[rangeKey] = cachedStats{gen: s.gen, hour: hour, st: st}
	return st
}

// statsAgg is the running sum of some days: totals, the earliest day and
// the buckets merged per dimension.
type statsAgg struct {
	key    string // the day range it covers: sinceKey + ".." + before
	gen    uint64 // histGen it was built at
	totals model.StatsTotals
	first  string
	merged map[model.StatsDimension]map[string]model.StatsBucket
}

func newStatsAgg() *statsAgg {
	return &statsAgg{merged: map[model.StatsDimension]map[string]model.StatsBucket{}}
}

// add sums one day in.
func (a *statsAgg) add(d *statsDay) {
	if a.first == "" || d.date < a.first {
		a.first = d.date
	}
	for _, h := range d.hours {
		a.totals.Upload += h.Upload
		a.totals.Download += h.Download
		a.totals.Requests += h.Requests
	}
	for dim, m := range d.dims {
		a.addBuckets(dim, m)
	}
}

func (a *statsAgg) addBuckets(dim model.StatsDimension, m map[string]model.StatsBucket) {
	out := a.merged[dim]
	if out == nil {
		out = make(map[string]model.StatsBucket, len(m))
		a.merged[dim] = out
	}
	for key, b := range m {
		o, ok := out[key]
		if !ok {
			b.Routes = slices.Clone(b.Routes)
			out[key] = b
			continue
		}
		o.Requests += b.Requests
		o.Upload += b.Upload
		o.Download += b.Download
		o.Routes = mergeRoutesInPlace(o.Routes, b.Routes)
		if b.LastSeen.After(o.LastSeen) {
			o.LastSeen = b.LastSeen
			if b.Detail != "" {
				o.Detail = b.Detail
			}
		}
		out[key] = o
	}
}

// histLocked returns the aggregate of the days in [sinceKey, todayKey),
// built once per range and day and kept until a past day changes.
func (s *statsStore) histLocked(rangeKey, sinceKey, todayKey string) *statsAgg {
	key := sinceKey + ".." + todayKey
	if h := s.hist[rangeKey]; h != nil && h.key == key && h.gen == s.histGen {
		return h
	}
	h := newStatsAgg()
	h.key, h.gen = key, s.histGen
	for k, d := range s.days {
		if k >= sinceKey && k < todayKey {
			h.add(d)
		}
	}
	s.hist[rangeKey] = h
	return h
}

// mergeStatsBucket folds add into base without mutating either input's Routes.
func mergeStatsBucket(base, add model.StatsBucket) model.StatsBucket {
	base.Requests += add.Requests
	base.Upload += add.Upload
	base.Download += add.Download
	base.Routes = mergeRoutesNew(base.Routes, add.Routes)
	if add.LastSeen.After(base.LastSeen) {
		base.LastSeen = add.LastSeen
		if add.Detail != "" {
			base.Detail = add.Detail
		}
	}
	return base
}

// buildLocked computes the statistics of rangeKey as of now: the cached
// history of the range merged directly with today without cloning historical maps.
func (s *statsStore) buildLocked(rangeKey string, now time.Time) model.TrafficStats {
	since := rangeStart(rangeKey, now)
	st := model.TrafficStats{Range: rangeKey, Since: since, Buckets: map[model.StatsDimension][]model.StatsBucket{}, Days: len(s.days)}
	sinceKey := ""
	if !since.IsZero() {
		sinceKey = since.Format(statsDayLayout)
	}
	today := startOfDay(now)
	todayKey := today.Format(statsDayLayout)

	var recent []*statsDay
	for k, d := range s.days {
		// today, and any day after it (a clock that went back)
		if k >= todayKey && k >= sinceKey {
			recent = append(recent, d)
		}
	}

	var hist *statsAgg
	if sinceKey < todayKey {
		hist = s.histLocked(rangeKey, sinceKey, todayKey)
	}

	var first string
	if hist != nil {
		st.Totals.Upload = hist.totals.Upload
		st.Totals.Download = hist.totals.Download
		st.Totals.Requests = hist.totals.Requests
		first = hist.first
	}

	var recentDims map[model.StatsDimension]map[string]model.StatsBucket
	if len(recent) == 1 {
		d := recent[0]
		if first == "" || d.date < first {
			first = d.date
		}
		for _, h := range d.hours {
			st.Totals.Upload += h.Upload
			st.Totals.Download += h.Download
			st.Totals.Requests += h.Requests
		}
		recentDims = d.dims
	} else if len(recent) > 1 {
		ra := newStatsAgg()
		for _, d := range recent {
			ra.add(d)
		}
		st.Totals.Upload += ra.totals.Upload
		st.Totals.Download += ra.totals.Download
		st.Totals.Requests += ra.totals.Requests
		if ra.first != "" && (first == "" || ra.first < first) {
			first = ra.first
		}
		recentDims = ra.merged
	}

	if since.IsZero() && first != "" {
		if t, err := time.ParseInLocation(statsDayLayout, first, now.Location()); err == nil {
			st.Since = t
		}
	}

	var histDims map[model.StatsDimension]map[string]model.StatsBucket
	if hist != nil {
		histDims = hist.merged
	}
	for _, dim := range model.StatsDimensions {
		hm := histDims[dim]
		rm := recentDims[dim]
		if len(hm) == 0 && len(rm) == 0 {
			continue
		}
		var out []model.StatsBucket
		switch {
		case len(hm) == 0:
			out = make([]model.StatsBucket, 0, len(rm))
			for _, b := range rm {
				b.Routes = cloneSortedRoutes(b.Routes)
				out = append(out, b)
				if dim == model.StatsDevice && b.Key != model.StatsOtherKey {
					st.Totals.Devices++
				}
			}
		case len(rm) == 0:
			out = make([]model.StatsBucket, 0, len(hm))
			for _, b := range hm {
				b.Routes = cloneSortedRoutes(b.Routes)
				out = append(out, b)
				if dim == model.StatsDevice && b.Key != model.StatsOtherKey {
					st.Totals.Devices++
				}
			}
		default:
			out = make([]model.StatsBucket, 0, len(hm)+len(rm))
			for key, b := range hm {
				if rb, ok := rm[key]; ok {
					b = mergeStatsBucket(b, rb)
				} else {
					b.Routes = cloneSortedRoutes(b.Routes)
				}
				out = append(out, b)
				if dim == model.StatsDevice && b.Key != model.StatsOtherKey {
					st.Totals.Devices++
				}
			}
			for key, rb := range rm {
				if _, ok := hm[key]; ok {
					continue
				}
				rb.Routes = cloneSortedRoutes(rb.Routes)
				out = append(out, rb)
				if dim == model.StatsDevice && rb.Key != model.StatsOtherKey {
					st.Totals.Devices++
				}
			}
		}
		sortBuckets(out)
		st.Buckets[dim] = out
	}
	// Series: the day's hours, or the last 30 days.
	if rangeKey == model.StatsToday {
		st.Hourly = true
		st.Series = make([]model.StatsPoint, 24)
		d := s.days[todayKey]
		for h := range st.Series {
			st.Series[h].Time = today.Add(time.Duration(h) * time.Hour)
			if d != nil {
				st.Series[h].Upload, st.Series[h].Download, st.Series[h].Requests = d.hours[h].Upload, d.hours[h].Download, d.hours[h].Requests
				st.Series[h].Routes = cloneSortedRoutes(d.hours[h].Routes)
			}
		}
	} else {
		st.Series = make([]model.StatsPoint, statsSeriesDays)
		for i := range st.Series {
			day := today.AddDate(0, 0, i+1-statsSeriesDays)
			st.Series[i].Time = day
			if d := s.days[day.Format(statsDayLayout)]; d != nil {
				var dayRoutes []model.StatsRouteTraffic
				for _, h := range d.hours {
					st.Series[i].Upload += h.Upload
					st.Series[i].Download += h.Download
					st.Series[i].Requests += h.Requests
					dayRoutes = mergeRoutesInPlace(dayRoutes, h.Routes)
				}
				if len(dayRoutes) > 0 {
					dayRoutes = foldRoutes(dayRoutes, statsRouteCap)
					sortRoutes(dayRoutes)
					st.Series[i].Routes = dayRoutes
				}
			}
		}
	}
	return st
}

// loop flushes dirty days statsFlushInterval after the first dirty write
// (or earlier when dirtyBytes crosses statsDirtyFlushBytes) and once more
// when ctx ends. When nothing is dirty, it waits without arming any timer.
func (s *statsStore) loop(ctx context.Context) {
	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer = nil
			timerC = nil
		}
	}
	defer stopTimer()
	for {
		select {
		case <-ctx.Done():
			_ = s.flushLogged()
			return
		case <-s.dirtyWake:
			if timer == nil {
				timer = time.NewTimer(statsFlushInterval)
				timerC = timer.C
			}
		case <-timerC:
			timer = nil
			timerC = nil
			_ = s.flushLogged()
		case <-s.flushWake:
			stopTimer()
			_ = s.flushLogged()
		}
	}
}

// flushLogged is flush whose failure is reported through logf: the data
// stays in memory and is retried at the next flush, but a full disk or a
// permission problem must not go unnoticed. The same error repeating every
// minute is reported once, and so is the flush that works again.
func (s *statsStore) flushLogged() error {
	err := s.flush()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	changed := msg != s.flushErr
	s.flushErr = msg
	logf := s.logf
	s.mu.Unlock()
	if changed && logf != nil {
		if err != nil {
			logf("traffic statistics: writing to disk failed, the data is kept in memory and retried: %v", err)
		} else {
			logf("traffic statistics: writing to disk works again")
		}
	}
	return err
}

// ---- Service ----

// TrafficStats is the 流量统计 of rangeKey (model.StatsToday, StatsWeek,
// StatsMonth or StatsAll); a cheap read served from a cache.
func (s *Service) TrafficStats(rangeKey string) model.TrafficStats {
	return s.stats.snapshot(rangeKey)
}

// ResetTrafficStats forgets every statistic, on disk too. Connections
// still open count again only from their bytes after the reset.
func (s *Service) ResetTrafficStats() error {
	if err := s.stats.reset(); err != nil {
		return fmt.Errorf(i18n.T("重置统计失败：%v"), err)
	}
	s.alog.Infof("traffic statistics reset")
	s.em.emit(TopicStats)
	return nil
}

// statsCountry resolves a destination IP's country offline for the 地区
// dimension; "" without the locator or a match. Uses LookupCountry when
// available so GeoLite2-ASN.mmdb is never loaded for routine traffic accounting.
func (s *Service) statsCountry(ip string) string {
	if s.d.loc == nil {
		return ""
	}
	if lc, ok := s.d.loc.(interface{ LookupCountry(string) string }); ok {
		return lc.LookupCountry(ip)
	}
	if ep := s.d.loc.Lookup(ip); ep.Place != nil {
		return ep.Place.Country
	}
	return ""
}

// ExportTrafficStats encodes traffic statistics for rangeKey in the requested
// format ("csv" or "json", case-insensitive).
func (s *Service) ExportTrafficStats(rangeKey, format string) ([]byte, error) {
	return s.stats.export(rangeKey, format)
}

// SetStatsRetentionDays updates the traffic statistics retention window in days
// (clamped to [1, 3650]). Expired files are pruned on the next load or flush.
func (s *Service) SetStatsRetentionDays(days int) {
	if s.stats != nil {
		s.stats.setRetentionDays(days)
	}
}

// export renders rangeKey statistics as pretty-printed JSON or UTF-8 CSV.
func (s *statsStore) export(rangeKey, format string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		st := s.snapshot(rangeKey)
		data, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return nil, err
		}
		return append(data, '\n'), nil
	case "csv":
		st := s.snapshot(rangeKey)
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		if err := w.Write([]string{
			"dimension", "key", "detail",
			"upload_bytes", "download_bytes", "total_bytes", "requests",
		}); err != nil {
			return nil, err
		}
		sinceStr := ""
		if !st.Since.IsZero() {
			sinceStr = st.Since.Format(statsDayLayout)
		}
		if err := w.Write([]string{
			"summary",
			st.Range,
			sinceStr,
			strconv.FormatInt(st.Totals.Upload, 10),
			strconv.FormatInt(st.Totals.Download, 10),
			strconv.FormatInt(st.Totals.Upload+st.Totals.Download, 10),
			strconv.FormatInt(st.Totals.Requests, 10),
		}); err != nil {
			return nil, err
		}
		for _, dim := range model.StatsDimensions {
			for _, b := range st.Buckets[dim] {
				key := b.Key
				if key == model.StatsOtherKey {
					key = "other"
				}
				if err := w.Write([]string{
					string(dim),
					csvSafeCell(key),
					csvSafeCell(b.Detail),
					strconv.FormatInt(b.Upload, 10),
					strconv.FormatInt(b.Download, 10),
					strconv.FormatInt(b.Total(), 10),
					strconv.FormatInt(b.Requests, 10),
				}); err != nil {
					return nil, err
				}
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf(i18n.T("不支持的导出格式：%q"), format)
	}
}

// csvSafeCell neutralizes spreadsheet formula prefixes (=, +, -, @, tab, CR)
// to prevent CSV injection when the exported file is opened in Excel/Sheets.
func csvSafeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// trimCaches drops rebuildable aggregate/snapshot caches and evicts clean
// historical days backed by disk files when the window hides, keeping
// background memory proportional to today's traffic.
func (s *statsStore) trimCaches() {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) > 0 {
		clear(s.cache)
	}
	if len(s.hist) > 0 {
		clear(s.hist)
	}
	todayKey := s.dateKeyLocked(s.now())

	// Identify months whose in-memory days have any dirty/today entries or
	// pending rewrite; month-backed days are only evicted when the whole
	// month in memory is clean so reloading never races dirty edits.
	dirtyMonths := map[string]bool{}
	for k, d := range s.days {
		if d.dirty || k >= todayKey {
			dirtyMonths[monthOf(k)] = true
		}
	}
	for m := range s.rewrite {
		dirtyMonths[m] = true
	}

	evicted := false
	for k, d := range s.days {
		if k >= todayKey || d.dirty {
			continue
		}
		if d.file != "" {
			if df, ok := s.diskFiles[d.file]; ok {
				df.loaded = false
				s.diskFiles[d.file] = df
				delete(s.days, k)
				evicted = true
			}
			continue
		}
		m := monthOf(k)
		if dirtyMonths[m] {
			continue
		}
		mPath := s.monthFile(m)
		if df, ok := s.diskFiles[mPath]; ok {
			df.loaded = false
			s.diskFiles[mPath] = df
			delete(s.days, k)
			evicted = true
		}
	}
	if evicted {
		s.histGen++
		s.gen++
	}
}
