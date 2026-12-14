package app

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"lanflow/internal/model"
)

// Persistence of the 流量统计 under <DataDir>/stats:
//
//   - <YYYY-MM-DD>.json.gz holds one day of the current month, written
//     atomically when the day is dirty (about once a minute while traffic
//     flows); gzip over short-keyed JSON with Unix-second times is 6–10×
//     smaller than the plain JSON of the first version.
//   - <YYYY-MM>.json.gz holds every day of a past month in one file: a
//     flush folds the day files of a month that ended into it (the
//     strings the days share compress together), so the directory stays
//     at a handful of files rather than one per day.
//   - <YYYY-MM-DD>.json is the first version's plain file; it is read as
//     before and rewritten in the new form on the next flush, which then
//     removes it.
//
// Days older than statsRetentionDays are deleted when the store loads
// and when it flushes; a month file whose days expire is rewritten
// without them, and removed when none is left.

const (
	statsFileExt     = ".json.gz"
	statsLegacyExt   = ".json"
	statsTmpExt      = ".tmp"
	statsMonthLayout = "2006-01"
)

// statsTime marshals as Unix seconds (the first version wrote RFC 3339
// strings, which decode too). Zero marshals as 0.
type statsTime time.Time

func (t statsTime) MarshalJSON() ([]byte, error) {
	tt := time.Time(t)
	if tt.IsZero() {
		return []byte("0"), nil
	}
	return strconv.AppendInt(nil, tt.Unix(), 10), nil
}

func (t *statsTime) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*t = statsTime{}
		return nil
	}
	if b[0] == '"' {
		var tt time.Time
		if err := json.Unmarshal(b, &tt); err != nil {
			return err
		}
		*t = statsTime(tt)
		return nil
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return err
	}
	if n == 0 {
		*t = statsTime{}
		return nil
	}
	*t = statsTime(time.Unix(n, 0))
	return nil
}

// statsDayFile is the on-disk form of a statsDay.
type statsDayFile struct {
	Date  string                       `json:"date"`
	Hours [24]statsPointFile           `json:"hours"`
	Dims  map[string][]statsBucketFile `json:"dims"`
	Saved statsTime                    `json:"saved"`
}

// statsMonthFile is the on-disk form of a past month: its days.
type statsMonthFile struct {
	Month string         `json:"month"`
	Days  []statsDayFile `json:"days"`
	Saved statsTime      `json:"saved"`
}

// statsAnyFile reads either form.
type statsAnyFile struct {
	statsDayFile
	Month string         `json:"month"`
	Days  []statsDayFile `json:"days"`
}

type statsRouteFile struct {
	Key  string `json:"k"`
	Up   int64  `json:"u,omitempty"`
	Down int64  `json:"d,omitempty"`
	Req  int64  `json:"n,omitempty"`
}

type statsPointFile struct {
	Up     int64            `json:"u,omitempty"`
	Down   int64            `json:"d,omitempty"`
	Req    int64            `json:"n,omitempty"`
	Routes []statsRouteFile `json:"r,omitempty"`
}

type statsBucketFile struct {
	Key    string           `json:"k"`
	Detail string           `json:"dt,omitempty"`
	Req    int64            `json:"n"`
	Up     int64            `json:"u"`
	Down   int64            `json:"d"`
	Last   statsTime        `json:"t"`
	Routes []statsRouteFile `json:"r,omitempty"`
}

func routesToFile(rs []model.StatsRouteTraffic) []statsRouteFile {
	if len(rs) == 0 {
		return nil
	}
	norm := foldRoutes(slices.Clone(rs), statsRouteCap)
	sortRoutes(norm)
	out := make([]statsRouteFile, len(norm))
	for i, r := range norm {
		out[i] = statsRouteFile{Key: r.Route, Up: r.Upload, Down: r.Download, Req: r.Requests}
	}
	return out
}

func routesFromFile(rs []statsRouteFile) []model.StatsRouteTraffic {
	if len(rs) == 0 {
		return nil
	}
	out := make([]model.StatsRouteTraffic, len(rs))
	for i, r := range rs {
		out[i] = model.StatsRouteTraffic{Route: r.Key, Upload: r.Up, Download: r.Down, Requests: r.Req}
	}
	return out
}

// toFile folds the day to the cap and converts it to its file form.
func (d *statsDay) toFile(now time.Time) statsDayFile {
	f := statsDayFile{Date: d.date, Dims: make(map[string][]statsBucketFile, len(d.dims)), Saved: statsTime(now)}
	for i, h := range d.hours {
		f.Hours[i] = statsPointFile{Up: h.Upload, Down: h.Download, Req: h.Requests, Routes: routesToFile(h.Routes)}
	}
	for dim, m := range d.dims {
		foldBuckets(m, statsBucketCap)
		bs := make([]model.StatsBucket, 0, len(m))
		for _, b := range m {
			bs = append(bs, b)
		}
		sortBuckets(bs)
		out := make([]statsBucketFile, len(bs))
		for i, b := range bs {
			out[i] = statsBucketFile{Key: b.Key, Detail: b.Detail, Req: b.Requests, Up: b.Upload, Down: b.Download, Last: statsTime(b.LastSeen), Routes: routesToFile(b.Routes)}
		}
		f.Dims[string(dim)] = out
	}
	return f
}

// fromFile builds a day from its file form.
func (f *statsDayFile) day() *statsDay {
	d := newStatsDay(f.Date)
	for i, h := range f.Hours {
		d.hours[i] = model.StatsPoint{Upload: h.Up, Download: h.Down, Requests: h.Req, Routes: routesFromFile(h.Routes)}
	}
	for dim, bs := range f.Dims {
		m := make(map[string]model.StatsBucket, len(bs))
		for _, b := range bs {
			m[b.Key] = model.StatsBucket{Key: b.Key, Detail: b.Detail, Requests: b.Req, Upload: b.Up, Download: b.Down, LastSeen: time.Time(b.Last), Routes: routesFromFile(b.Routes)}
		}
		d.dims[model.StatsDimension(dim)] = m
	}
	return d
}

// monthToFile converts the days of one month to the month file's form
// (a copy: it can be encoded without the store's lock).
func monthToFile(month string, days []*statsDay, now time.Time) statsMonthFile {
	sort.Slice(days, func(i, j int) bool { return days[i].date < days[j].date })
	f := statsMonthFile{Month: month, Days: make([]statsDayFile, len(days)), Saved: statsTime(now)}
	for i, d := range days {
		f.Days[i] = d.toFile(now)
	}
	return f
}

// gzipJSON marshals v as JSON and compresses it at the given gzip level
// (gzip.BestSpeed for hot day files, gzip.DefaultCompression for folded months).
func gzipJSON(v any, level int) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, level)
	if err != nil {
		return nil, err
	}
	enc := json.NewEncoder(zw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodeStatsFile parses a day or a month file, plain or compressed, and
// returns its days.
func decodeStatsFile(data []byte) ([]*statsDay, error) {
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		data, err = io.ReadAll(zr)
		_ = zr.Close()
		if err != nil {
			return nil, err
		}
	}
	var f statsAnyFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if len(f.Days) > 0 {
		days := make([]*statsDay, 0, len(f.Days))
		for i := range f.Days {
			days = append(days, f.Days[i].day())
		}
		return days, nil
	}
	return []*statsDay{f.statsDayFile.day()}, nil
}

// dayFile is the path of a day's own file.
func (s *statsStore) dayFile(date string) string { return filepath.Join(s.dir, date+statsFileExt) }

// monthFile is the path of a month's file.
func (s *statsStore) monthFile(month string) string {
	return filepath.Join(s.dir, month+statsFileExt)
}

// monthOf is the month key of a day key.
func monthOf(date string) string {
	if len(date) >= len(statsMonthLayout) {
		return date[:len(statsMonthLayout)]
	}
	return date
}

// retainedSinceLocked is the oldest day key kept as of now (mu held).
func (s *statsStore) retainedSinceLocked(now time.Time) string {
	days := s.retentionDays
	if days <= 0 {
		days = statsRetentionDays
	}
	return startOfDay(now).AddDate(0, 0, 1-days).Format(statsDayLayout)
}

// retainedSince is the oldest day key kept as of now.
func (s *statsStore) retainedSince(now time.Time) string {
	s.mu.Lock()
	oldest := s.retainedSinceLocked(now)
	s.mu.Unlock()
	return oldest
}

// diskStatsFile tracks an indexed stats file on disk for lazy historical
// loading and background cache eviction.
type diskStatsFile struct {
	entry        statsEntry
	loaded       bool
	prunedOldest string // boundary month file already inspected at this oldest cutoff
}

// entryMatchesSince reports whether fe can hold any day >= needSince ("" = all).
func entryMatchesSince(fe statsEntry, needSince string) bool {
	if needSince == "" {
		return true
	}
	if fe.month {
		return fe.key >= monthOf(needSince)
	}
	return fe.key >= needSince
}

// hasUnloadedLocked reports whether any indexed file matching needSince has
// not yet been loaded into s.days (mu held).
func (s *statsStore) hasUnloadedLocked(needSince string) bool {
	for _, df := range s.diskFiles {
		if !df.loaded && entryMatchesSince(df.entry, needSince) {
			return true
		}
	}
	return false
}

// sortStatsEntries orders day files before month files, and compressed files
// before legacy plain files, so newer writes take precedence when decoding.
func sortStatsEntries(entries []statsEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.month != b.month {
			return !a.month
		}
		if a.old != b.old {
			return !a.old
		}
		return a.path < b.path
	})
}

// loadFilesWithFlushLock reads and decodes entries outside s.mu (with flushMu
// held by the caller) and merges the valid retained days into s.days under s.mu.
func (s *statsStore) loadFilesWithFlushLock(entries []statsEntry, now time.Time, oldest, curMonth string) {
	if len(entries) == 0 {
		return
	}
	sortStatsEntries(entries)

	s.mu.Lock()
	resetGen := s.resetGen
	s.mu.Unlock()

	type decodedEntry struct {
		fe      statsEntry
		days    []*statsDay
		dropped bool
		ok      bool
	}
	decoded := make([]decodedEntry, 0, len(entries))
	for _, fe := range entries {
		data, rerr := os.ReadFile(fe.path)
		if rerr != nil {
			decoded = append(decoded, decodedEntry{fe: fe})
			continue
		}
		read, derr := decodeStatsFile(data)
		if derr != nil {
			decoded = append(decoded, decodedEntry{fe: fe})
			continue
		}
		var valid []*statsDay
		dropped := false
		for _, d := range read {
			if _, perr := time.Parse(statsDayLayout, d.date); perr != nil {
				continue
			}
			if fe.month && monthOf(d.date) != fe.key || !fe.month && d.date != fe.key {
				continue // a file holding another day's data is not trusted
			}
			if d.date < oldest {
				dropped = true
				continue
			}
			d.fromDisk = true
			if !fe.month {
				d.file = fe.path
				// Migrate the first version's files; fold the days of a
				// month that ended into its month file.
				d.dirty = fe.old || monthOf(d.date) != curMonth
			}
			valid = append(valid, d)
		}
		decoded = append(decoded, decodedEntry{fe: fe, days: valid, dropped: dropped, ok: true})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resetGen != resetGen {
		return
	}
	batch := map[string]*statsDay{}
	rewrote := false
	for _, de := range decoded {
		df := s.diskFiles[de.fe.path]
		df.entry = de.fe
		df.loaded = true
		if de.fe.month && de.ok && !de.dropped {
			df.prunedOldest = oldest
		}
		s.diskFiles[de.fe.path] = df
		if !de.ok {
			continue
		}
		for _, d := range de.days {
			if _, exists := batch[d.date]; exists {
				// Sorted order ensures compressed day > legacy day > month file.
				continue
			}
			batch[d.date] = d
		}
		if de.fe.month && de.dropped {
			s.rewrite[de.fe.key] = true
			rewrote = true
			for _, d := range batch {
				if monthOf(d.date) == de.fe.key {
					d.dirty = true
				}
			}
			for _, d := range s.days {
				if monthOf(d.date) == de.fe.key {
					d.dirty = true
				}
			}
		}
	}
	changed := rewrote
	for k, d := range batch {
		if cur, ok := s.days[k]; ok {
			if !cur.fromDisk {
				// Data recorded before this file loaded stays on top of the file's.
				mergeStatsDay(cur, d)
				cur.fromDisk = true
				cur.dirty = true
				if cur.file == "" && d.file != "" {
					cur.file = d.file
				}
				changed = true
			} else if !cur.dirty && cur.file == "" && d.file != "" {
				// A newer stray day file takes precedence over an unmodified month entry.
				s.days[k] = d
				changed = true
			} else if d.dirty {
				cur.dirty = true
			}
			continue
		}
		s.days[k] = d
		changed = true
	}
	if changed {
		s.histGen++
		s.gen++
	}
}

// ensureLoaded lazily decodes any indexed historical files covering needSince.
func (s *statsStore) ensureLoaded(needSince string, now time.Time) {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	curMonth := now.Format(statsMonthLayout)
	var toLoad []statsEntry
	var remove []string

	s.mu.Lock()
	oldest := s.retainedSinceLocked(now)
	for path, df := range s.diskFiles {
		if df.loaded {
			continue
		}
		fe := df.entry
		if !fe.month && fe.key < oldest || fe.month && fe.key < monthOf(oldest) {
			delete(s.diskFiles, path)
			remove = append(remove, fe.path)
			continue
		}
		if entryMatchesSince(fe, needSince) {
			toLoad = append(toLoad, fe)
		}
	}
	s.mu.Unlock()

	for _, p := range remove {
		_ = os.Remove(p)
	}
	if len(toLoad) > 0 {
		s.loadFilesWithFlushLock(toLoad, now, oldest, curMonth)
	}
}

// statsEntry classifies a file of the stats directory.
type statsEntry struct {
	path  string
	key   string // day or month key
	month bool   // a month file
	old   bool   // the first version's plain day file
}

// classify names the stats file name, or ok false for anything else.
func classifyStatsFile(name string) (e statsEntry, ok bool) {
	switch {
	case strings.HasSuffix(name, statsFileExt):
		e.key = strings.TrimSuffix(name, statsFileExt)
	case strings.HasSuffix(name, statsLegacyExt):
		e.key = strings.TrimSuffix(name, statsLegacyExt)
		e.old = true
	default:
		return e, false
	}
	if _, err := time.Parse(statsDayLayout, e.key); err == nil {
		return e, true
	}
	if _, err := time.Parse(statsMonthLayout, e.key); err == nil && !e.old {
		e.month = true
		return e, true
	}
	return e, false
}

// load indexes retained stats files, deletes expired files by filename, and
// eagerly decodes ONLY today's file(s) so startup stays sub-millisecond while
// guaranteeing flush() never overwrites earlier-today traffic. Historical files
// are loaded lazily on demand when a wider range is queried or folded.
func (s *statsStore) load() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	now := s.now()
	oldest := s.retainedSince(now)
	todayKey := startOfDay(now).Format(statsDayLayout)
	curMonth := now.Format(statsMonthLayout)

	var eager []statsEntry
	lazy := map[string]diskStatsFile{}
	for _, e := range entries {
		fe, ok := classifyStatsFile(e.Name())
		if e.IsDir() || !ok {
			continue
		}
		fe.path = filepath.Join(s.dir, e.Name())
		if !fe.month && fe.key < oldest || fe.month && fe.key < monthOf(oldest) {
			_ = os.Remove(fe.path)
			continue
		}
		if (!fe.month && fe.key == todayKey) || (fe.month && fe.key == curMonth) {
			eager = append(eager, fe)
			continue
		}
		lazy[fe.path] = diskStatsFile{entry: fe, loaded: false}
	}

	s.mu.Lock()
	for path, df := range lazy {
		if prev, ok := s.diskFiles[path]; !ok || !prev.loaded {
			s.diskFiles[path] = df
		}
	}
	s.mu.Unlock()

	if len(eager) > 0 {
		s.loadFilesWithFlushLock(eager, now, oldest, curMonth)
	}
	return nil
}

// mergeStatsDay adds from into into.
func mergeStatsDay(into, from *statsDay) {
	for i := range into.hours {
		into.hours[i].Upload += from.hours[i].Upload
		into.hours[i].Download += from.hours[i].Download
		into.hours[i].Requests += from.hours[i].Requests
		into.hours[i].Routes = mergeRoutesInPlace(into.hours[i].Routes, from.hours[i].Routes)
	}
	for dim, m := range from.dims {
		cur := into.dims[dim]
		if cur == nil {
			cur = make(map[string]model.StatsBucket, len(m))
			into.dims[dim] = cur
		}
		for key, b := range m {
			if o, ok := cur[key]; ok {
				o.Requests += b.Requests
				o.Upload += b.Upload
				o.Download += b.Download
				o.Routes = mergeRoutesInPlace(o.Routes, b.Routes)
				if b.LastSeen.After(o.LastSeen) {
					o.LastSeen = b.LastSeen
				}
				if o.Detail == "" {
					o.Detail = b.Detail
				}
				cur[key] = o
				continue
			}
			b.Routes = slices.Clone(b.Routes)
			cur[key] = b
		}
	}
}

// flush writes what changed and drops the expired days: a dirty day of
// the current month to its own file (compressed with gzip.BestSpeed), the days
// of any other month with a dirty day to that month's file (compressed with
// gzip.DefaultCompression, removing their day files). Only the conversion to
// the file form (a copy) runs under the lock; marshalling, compression and the
// disk writes run outside it. A write that fails marks its days dirty again
// (and keeps the files it would replace), so the next flush retries instead of
// losing them. flushMu keeps reset out for the whole flush.
func (s *statsStore) flush() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	now := s.now()
	curMonth := now.Format(statsMonthLayout)
	var remove []string // expired or replaced files

	// First pass: prune completely expired unloaded files by filename and
	// identify any unloaded files that must be decoded before flushing (legacy
	// migration, past-month folding, boundary-month expiry, or dirty days with
	// unloaded disk backing).
	var toLoad []statsEntry
	s.mu.Lock()
	oldest := s.retainedSinceLocked(now)
	monthsToLoad := map[string]bool{}
	dirtyCurrentDays := map[string]bool{}
	for m := range s.rewrite {
		monthsToLoad[m] = true
	}
	for k, d := range s.days {
		if k < oldest {
			if d.file == "" {
				monthsToLoad[monthOf(k)] = true
			}
			continue
		}
		m := monthOf(k)
		if m != curMonth {
			if d.dirty || d.file != "" {
				monthsToLoad[m] = true
			}
		} else if d.dirty && !d.fromDisk {
			dirtyCurrentDays[k] = true
		}
	}
	seenLoad := map[string]bool{}
	addLoad := func(fe statsEntry) {
		if !seenLoad[fe.path] {
			seenLoad[fe.path] = true
			toLoad = append(toLoad, fe)
		}
	}
	for path, df := range s.diskFiles {
		if df.loaded {
			continue
		}
		fe := df.entry
		if !fe.month && fe.key < oldest || fe.month && fe.key < monthOf(oldest) {
			delete(s.diskFiles, path)
			remove = append(remove, fe.path)
			continue
		}
		if !fe.month && (fe.old || monthOf(fe.key) != curMonth) {
			addLoad(fe)
			if monthOf(fe.key) != curMonth {
				monthsToLoad[monthOf(fe.key)] = true
			}
			continue
		}
		if fe.month && fe.key == monthOf(oldest) && oldest > fe.key+"-01" && df.prunedOldest < oldest {
			addLoad(fe)
			continue
		}
		if !fe.month && dirtyCurrentDays[fe.key] {
			addLoad(fe)
			continue
		}
		if fe.month && fe.key == curMonth && len(dirtyCurrentDays) > 0 {
			addLoad(fe)
		}
	}
	if len(monthsToLoad) > 0 {
		for _, df := range s.diskFiles {
			if df.loaded {
				continue
			}
			fe := df.entry
			m := fe.key
			if !fe.month {
				m = monthOf(fe.key)
			}
			if monthsToLoad[m] {
				addLoad(fe)
			}
		}
	}
	s.mu.Unlock()

	if len(toLoad) > 0 {
		s.loadFilesWithFlushLock(toLoad, now, oldest, curMonth)
	}

	type pending struct {
		path   string
		key    string // day or month key for diskFiles indexing
		file   any    // statsDayFile or statsMonthFile
		level  int    // gzip compression level
		days   []*statsDay
		files  []string // each day's file before this flush (restored on failure)
		month  string   // a past month's file ("" for a day file)
		remove []string // files this write replaces, removed once it succeeded
	}
	var writes []pending
	s.mu.Lock()
	s.dirtyBytes = 0
	months := map[string]bool{} // past months to rewrite
	for m := range s.rewrite {
		months[m] = true
	}
	s.rewrite = map[string]bool{}
	byMonth := map[string][]*statsDay{}
	for k, d := range s.days {
		if k < oldest {
			delete(s.days, k)
			if d.file != "" {
				delete(s.diskFiles, d.file)
				remove = append(remove, d.file)
			} else {
				months[monthOf(k)] = true
			}
			s.gen++
			s.histGen++
			continue
		}
		m := monthOf(k)
		if m != curMonth {
			byMonth[m] = append(byMonth[m], d)
			if d.dirty || d.file != "" {
				months[m] = true
			}
			continue
		}
		if !d.dirty {
			continue
		}
		path := s.dayFile(k)
		w := pending{path: path, key: k, file: d.toFile(now), level: gzip.BestSpeed, days: []*statsDay{d}, files: []string{d.file}}
		if d.file != "" && d.file != path {
			w.remove = append(w.remove, d.file) // the first version's plain file
		}
		d.dirty = false
		d.file = path
		writes = append(writes, w)
	}
	for m := range months {
		days := byMonth[m]
		if len(days) == 0 {
			mPath := s.monthFile(m)
			delete(s.diskFiles, mPath)
			remove = append(remove, mPath)
			continue
		}
		w := pending{path: s.monthFile(m), key: m, file: monthToFile(m, days, now), level: gzip.DefaultCompression, days: days, month: m}
		for _, d := range days {
			w.files = append(w.files, d.file)
			d.dirty = false
			if d.file != "" {
				w.remove = append(w.remove, d.file)
				d.file = ""
			}
		}
		writes = append(writes, w)
	}
	if len(months) > 0 {
		s.histGen++ // past days were folded to the cap for their file
	}
	s.mu.Unlock()

	var first error
	var succeeded []pending
	var failed []pending
	for _, w := range writes {
		data, err := gzipJSON(w.file, w.level)
		if err == nil {
			err = writeFileAtomic(w.path, data, 0o600)
		}
		if err != nil {
			if first == nil {
				first = err
			}
			failed = append(failed, w)
			continue
		}
		succeeded = append(succeeded, w)
		remove = append(remove, w.remove...)
	}
	if len(succeeded) > 0 || len(failed) > 0 {
		s.mu.Lock()
		for _, w := range succeeded {
			fe := statsEntry{path: w.path, key: w.key, month: w.month != ""}
			df := diskStatsFile{entry: fe, loaded: true}
			if fe.month {
				df.prunedOldest = oldest
			}
			s.diskFiles[w.path] = df
			for _, p := range w.remove {
				delete(s.diskFiles, p)
			}
			for _, d := range w.days {
				if s.days[d.date] == d {
					d.fromDisk = true
				}
			}
		}
		for _, w := range failed {
			for i, d := range w.days {
				if s.days[d.date] != d {
					continue // expired meanwhile
				}
				d.dirty = true
				if d.file == w.path || d.file == "" {
					d.file = w.files[i]
				}
			}
			if w.month != "" {
				s.rewrite[w.month] = true
			}
		}
		s.mu.Unlock()
	}
	for _, p := range remove {
		_ = os.Remove(p)
	}
	return first
}

// reset forgets everything in memory and on disk. The last byte totals of
// the open connections are kept, so only their future bytes count. It
// waits for a running flush or lazy load, which would otherwise bring the
// erased days back.
func (s *statsStore) reset() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.Lock()
	s.resetGen++
	s.days = map[string]*statsDay{}
	s.diskFiles = map[string]diskStatsFile{}
	s.cache = map[string]cachedStats{}
	s.hist = map[string]*statsAgg{}
	s.rewrite = map[string]bool{}
	s.dirtyBytes = 0
	s.lastEmit = time.Time{}
	s.emitPending = false
	s.gen++
	s.histGen++
	s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var first error
	for _, e := range entries {
		name := e.Name()
		_, ok := classifyStatsFile(statsFileOf(name))
		if e.IsDir() || !ok {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// statsFileOf maps a temp file of a stats file write back to that file's
// name: the first version's "<name>.tmp", fsx's ".<name>.tmp-<random>".
func statsFileOf(name string) string {
	if strings.HasPrefix(name, ".") {
		if i := strings.Index(name, ".tmp-"); i > 0 {
			return name[1:i]
		}
	}
	return strings.TrimSuffix(name, statsTmpExt)
}
