// Package probehist keeps the local history of the 出口 IP checks: when an
// exit was checked and whether its address, ASN or kind changed since.
//
// The file holds no address, node name or network name, only keyed digests
// of them, which tell whether two records are about the same thing. The
// package logs nothing and its errors carry nothing but the file's path, so
// callers may log them.
package probehist

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"lanflow/internal/fsx"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

const (
	retention   = 30 * 24 * time.Hour
	maxRecords  = 5000
	recentCount = 20

	keySize = 32
	// keyInfo is the HKDF purpose label: the digests share no key with
	// anything else derived from the install key.
	keyInfo = "lanflow-probe-history/v1"

	fileVersion = 1
	// badSuffix is added to the name of a file that could not be decoded.
	badSuffix = ".bad"
)

// minClock is before this package existed: an earlier time is a clock that
// was not set yet, as on a machine whose clock has no battery.
var minClock = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Options is what a Store needs from its caller.
type Options struct {
	Path string           // the history file
	Key  []byte           // 32 secret bytes; only a key derived from them is kept
	Now  func() time.Time // nil = time.Now
}

// Sample is the result of one check, in the clear: Record digests Exit,
// Network and IP before keeping them.
type Sample struct {
	Exit string // node name or model.ProbeDirect
	// Network identifies the network the machine was on (adapter and
	// gateway). Only used for model.ProbeDirect; "" = unknown.
	Network string
	IP      string // the primary address; "" = the check got none
	// The rest is dropped when there is no IP. Values of an unexpected
	// form are kept as unknown.
	ASN             string   // "AS64500"
	Country         string   // ISO code
	Kind            string   // model.IPKind*
	KindSources     []string // what had a say in Kind (ipquality.KindSources), in any order
	IPPure, IPQuery *int     // scores 0–100, nil = not obtained
}

// Token stands for a check in progress (Store.Begin). The zero Token is
// never valid.
type Token struct{ gen uint64 }

// Store is the history. It is safe for concurrent use.
type Store struct {
	path string
	key  []byte
	now  func() time.Time

	// fileMu serializes access to the files; it is taken before mu, which
	// is not held during I/O except by load.
	fileMu sync.Mutex

	mu      sync.Mutex
	enabled bool
	closed  bool
	loaded  bool     // the file was read; until then it must not be replaced
	dirty   bool     // records differ from the file
	wipe    bool     // Clear ran: delete every file before writing a new one
	gen     uint64   // bumped by Clear
	records []record // in the order they were added, also in the file
}

// record is one check as stored. Digests are base64, "" = none.
type record struct {
	At      int64  `json:"t"` // Unix seconds
	Exit    string `json:"x"`
	Addr    string `json:"a,omitempty"` // "" = the check failed
	Family  int    `json:"f,omitempty"` // of Addr, 4 or 6
	Network string `json:"n,omitempty"` // direct connection only
	ASN     string `json:"as,omitempty"`
	Country string `json:"c,omitempty"`
	Kind    string `json:"k,omitempty"`
	// KindSources are sorted names of ipquality.KindSourceNames; none when
	// Kind is unknown.
	KindSources []string `json:"ks,omitempty"`
	IPPure      *int     `json:"pure,omitempty"`
	IPQuery     *int     `json:"query,omitempty"`
}

type file struct {
	Version int      `json:"version"`
	Records []record `json:"records"`
}

// Open reads the history and drops what has expired. Recording is off until
// SetEnabled. The error is about the options only: a file that cannot be
// decoded is set aside and the history starts empty, one that cannot be
// read is tried again later.
func Open(o Options) (*Store, error) {
	if o.Path == "" {
		return nil, errors.New("probe history: no path")
	}
	if len(o.Key) != keySize {
		return nil, errors.New("probe history: key has invalid length")
	}
	key, err := hkdf.Key(sha256.New, o.Key, nil, keyInfo, keySize)
	if err != nil {
		return nil, fmt.Errorf("probe history: %w", err)
	}
	s := &Store{path: o.Path, key: key, now: o.Now, gen: 1}
	if s.now == nil {
		s.now = time.Now
	}
	_ = s.Prune() // what failed is tried again by the next call
	return s, nil
}

// Prune deletes what has expired from the disk, whether recording is on or
// off. To be called regularly while the program runs: Summary leaves out
// expired records but does not touch the file.
func (s *Store) Prune() error {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil
	}
	err := s.load()
	if err == nil {
		s.mu.Lock()
		s.pruneLocked()
		s.mu.Unlock()
		err = s.saveLocked()
	}
	return errors.Join(err, s.pruneLeftovers())
}

// SetEnabled turns recording on or off. Turning it off keeps the records.
func (s *Store) SetEnabled(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = on
}

// Begin is called when a check starts; its Token goes to Record with the
// result, which is dropped if Clear ran in between.
func (s *Store) Begin() Token {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Token{s.gen}
}

// Record adds the result of the check t stands for and saves the file. It
// does nothing when recording is off, after Close, and when the history was
// cleared since Begin. An error means that the history could not be read or
// saved; the check itself is not affected.
func (s *Store) Record(t Token, sm Sample) error {
	r := s.newRecord(sm)

	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if !s.accepts(t) {
		return nil
	}
	if err := s.load(); err != nil {
		return err
	}
	s.mu.Lock()
	// Recording may have been turned off while the file was read.
	if s.enabled && !s.closed && t.gen == s.gen {
		r.At = s.now().Unix()
		s.records = append(s.records, r)
		s.dirty = true
		s.pruneLocked()
	}
	s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) accepts(t Token) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled && !s.closed && t.gen == s.gen
}

// Summary sums up the records of one exit (node name or model.ProbeDirect).
//
// Changes are counted between successive successful checks; a failed check
// or a value that was not obtained is not a change. Only records of the same
// address family are compared: which one the primary address is of depends
// on the source that answered. For the direct connection they must be of the
// same network too, and those of an unknown network are compared with
// nothing. Kinds are compared when the same sources had a say in them.
// Networks counts the networks of the successful checks, all unknown ones as
// one. Compared counts the checks that had an earlier one to be compared
// with, UnknownNetwork those left out.
func (s *Store) Summary(exit string) model.ProbeHistory {
	id := s.digest("exit", exit)
	direct := exit == model.ProbeDirect

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	h := model.ProbeHistory{Enabled: s.enabled}
	type group struct {
		network string // nodes all use ""
		family  int
	}
	type seen struct {
		addr, asn string
		kinds     map[string]string // by KindSources
	}
	last := map[group]*seen{}
	distinct := map[int]int{} // by family
	networks := map[string]bool{}
	addrs := map[string]int{}
	var points []model.HistoryPoint
	for _, r := range s.records {
		if r.Exit != id {
			continue
		}
		at := time.Unix(r.At, 0)
		if h.Samples == 0 {
			h.First = at
		}
		h.Last = at
		h.Samples++
		p := model.HistoryPoint{At: at}
		if r.Addr != "" {
			h.Valid++
			if addrs[r.Addr] == 0 {
				addrs[r.Addr] = len(addrs) + 1
				distinct[r.Family]++
			}
			p = model.HistoryPoint{
				At: at, OK: true, Addr: addrs[r.Addr], Family: r.Family,
				ASN: r.ASN, Country: r.Country, Kind: r.Kind,
				IPPure: clone(r.IPPure), IPQuery: clone(r.IPQuery),
			}
			if direct {
				networks[r.Network] = true
			}
			if direct && r.Network == "" {
				h.UnknownNetwork++
			} else {
				g := group{r.Network, r.Family}
				l := last[g]
				if l == nil {
					l = &seen{kinds: map[string]string{}}
					last[g] = l
				} else {
					h.Compared++
				}
				h.IPChanges += changed(&l.addr, r.Addr)
				h.ASNChanges += changed(&l.asn, r.ASN)
				from := strings.Join(r.KindSources, ",")
				kind := l.kinds[from]
				if n := changed(&kind, r.Kind); n > 0 {
					h.KindChanges += n
					// What other sources led to was before this change: they
					// would only see the same one again.
					clear(l.kinds)
				}
				l.kinds[from] = kind
			}
		}
		points = append(points, p)
	}
	h.DistinctIPv4, h.DistinctIPv6, h.Networks = distinct[4], distinct[6], len(networks)
	points = points[max(0, len(points)-recentCount):]
	slices.Reverse(points)
	h.Recent = points
	return h
}

// changed moves last on to v and returns 1 when that is a change. An
// unknown v leaves last alone.
func changed(last *string, v string) int {
	if v == "" || v == *last {
		return 0
	}
	first := *last == ""
	*last = v
	if first {
		return 0
	}
	return 1
}

// Clear deletes the whole history, a file set aside included. Checks that
// began before it are not recorded. When the files cannot be deleted the
// history is still empty, and the next save or Close tries again.
func (s *Store) Clear() error {
	// Before waiting for a save in progress: from here on no earlier
	// check gets in, and an unread file is not read any more.
	s.mu.Lock()
	s.gen++
	s.records = nil
	s.loaded, s.dirty, s.wipe = true, true, true
	s.mu.Unlock()

	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	return s.saveLocked()
}

// Close saves what is not saved yet. Later results are not recorded.
func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	return s.saveLocked()
}

// load reads the file unless that was done; fileMu must be held.
func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("probe history: %w", err)
	}
	if err == nil {
		var f file
		if json.Unmarshal(b, &f) != nil || f.Version != fileVersion {
			if err := fsx.Rename(s.path, s.path+badSuffix); err != nil {
				return fmt.Errorf("probe history: %w", err)
			}
		} else {
			s.records = f.Records
		}
	}
	s.loaded = true
	s.pruneLocked()
	return nil
}

// pruneLocked drops the expired records and the oldest ones over the
// limit; mu must be held.
//
// Records from the future were made before the clock was set back. They
// are dated now, so that they expire too; but not by a clock that is not
// set yet, or they would all have expired once it is.
func (s *Store) pruneLocked() {
	t := s.now()
	now, cutoff := t.Unix(), t.Add(-retention).Unix()
	if !t.Before(minClock) {
		for i := range s.records {
			if s.records[i].At > now {
				s.records[i].At = now
				s.dirty = true
			}
		}
	}
	before := len(s.records)
	s.records = slices.DeleteFunc(s.records, func(r record) bool { return r.At < cutoff })
	if n := len(s.records) - maxRecords; n > 0 {
		s.records = slices.Delete(s.records, 0, n)
	}
	if len(s.records) != before {
		s.dirty = true
	}
}

// pruneLeftovers deletes the leftovers last written before the retention
// period, as everything in them is older; fileMu must be held. Files from
// the future are dated now, like records.
func (s *Store) pruneLeftovers() error {
	names, err := s.leftovers()
	errs := []error{err}
	now := s.now()
	for _, n := range names {
		fi, err := os.Stat(n)
		switch {
		case err != nil:
		case fi.ModTime().Before(now.Add(-retention)):
			err = os.Remove(n)
		case fi.ModTime().After(now) && !now.Before(minClock):
			err = os.Chtimes(n, now, now)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("probe history: %w", err)
	}
	return nil
}

// saveLocked brings the file in line with the records; fileMu must be held.
// Without records there is no file.
func (s *Store) saveLocked() error {
	s.mu.Lock()
	if !s.loaded || !s.dirty {
		s.mu.Unlock()
		return nil
	}
	empty := len(s.records) == 0
	wipe := s.wipe || empty
	b, err := json.Marshal(file{Version: fileVersion, Records: s.records})
	s.dirty, s.wipe = false, false
	s.mu.Unlock()

	if err == nil && wipe {
		err = s.removeFiles()
	}
	if err == nil && !empty {
		err = fsx.WriteFile(s.path, b, 0o600)
	}
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.wipe = s.wipe || wipe
		s.mu.Unlock()
		return fmt.Errorf("probe history: %w", err)
	}
	return nil
}

// removeFiles deletes the history file and the leftovers.
func (s *Store) removeFiles() error {
	names, err := s.leftovers()
	errs := []error{err}
	for _, n := range append(names, s.path) {
		if err := os.Remove(n); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// leftovers returns the paths of the file set aside and of temp files that
// a crash left behind (fsx.CreateTemp names them ".<name>.tmp-*").
func (s *Store) leftovers() ([]string, error) {
	dir, name := filepath.Split(s.path)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if n := e.Name(); n == name+badSuffix || strings.HasPrefix(n, "."+name+".tmp-") {
			paths = append(paths, filepath.Join(dir, n))
		}
	}
	return paths, nil
}

// newRecord digests the sample; the time is set when it is added.
func (s *Store) newRecord(sm Sample) record {
	r := record{Exit: s.digest("exit", sm.Exit)}
	if sm.Exit == model.ProbeDirect && sm.Network != "" {
		r.Network = s.digest("network", sm.Network)
	}
	ip, err := netip.ParseAddr(sm.IP)
	if err != nil {
		return r
	}
	ip = ip.Unmap().WithZone("")
	r.Addr, r.Family = s.digest("addr", ip.String()), 6
	if ip.Is4() {
		r.Family = 4
	}
	// These come from third parties: keep only the expected forms, so
	// that no other text ends up in the file.
	if isASN(sm.ASN) {
		r.ASN = sm.ASN
	}
	if isCountry(sm.Country) {
		r.Country = sm.Country
	}
	switch sm.Kind {
	case model.IPKindDatacenter, model.IPKindResidential, model.IPKindMobile, model.IPKindISP, model.IPKindConflict:
		r.Kind = sm.Kind
		for _, name := range ipquality.KindSourceNames() {
			if slices.Contains(sm.KindSources, name) {
				r.KindSources = append(r.KindSources, name)
			}
		}
		slices.Sort(r.KindSources)
	}
	r.IPPure, r.IPQuery = score(sm.IPPure), score(sm.IPQuery)
	return r
}

// digest is HMAC-SHA256 over what the value is and the value, so that equal
// text of two sorts gives different digests.
func (s *Store) digest(sort, value string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(sort + "\x00" + value))
	return base64.RawStdEncoding.EncodeToString(m.Sum(nil))
}

func isASN(v string) bool {
	n, ok := strings.CutPrefix(v, "AS")
	return ok && n != "" && len(n) <= 10 && strings.Trim(n, "0123456789") == ""
}

func isCountry(v string) bool {
	return len(v) == 2 && v[0] >= 'A' && v[0] <= 'Z' && v[1] >= 'A' && v[1] <= 'Z'
}

func score(v *int) *int {
	if v == nil || *v < 0 || *v > 100 {
		return nil
	}
	return clone(v)
}

func clone(v *int) *int {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}
