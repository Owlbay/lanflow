package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/model"
	"lanflow/internal/probehist"
)

// The history of the 检测 page (package probehist): unless the user turns it
// off, one record for each ProbeAll, each ProbeIP that asks the
// online sources and each round of ProbeStability. It is written once the
// result is final; a run that was stopped or taken back leaves none, and
// neither does one that sent no request: it says nothing about the exit.
//
// The file stays on this machine: nothing that is exported, synced, backed
// up or reported reads it, and on a phone it is kept out of the system's
// backup (Options.NoBackupDir). The file, its directory there and the install
// key are created by the first record: reading and pruning create nothing.

const (
	historyFile = "probe-history.json"
	// historyPruneEvery is how often expired records are deleted from the
	// disk (watchSystem).
	historyPruneEvery = time.Hour
	// historyRetry is how long a history that cannot be opened is left alone.
	historyRetry = time.Minute
)

// historyState is the open history.
type historyState struct {
	mu     sync.Mutex // taken before Service.mu
	store  *probehist.Store
	none   bool      // there is no file, and none was written since
	failed time.Time // when it could not be opened, zero = it could
	pruned time.Time
	clears int // how often it was cleared
}

// historyMark is what a run knows of the history as it begins. The zero one
// stands for a run that is not to be recorded.
type historyMark struct {
	on     bool
	clears int
}

// historyDir is where the history file is.
func (s *Service) historyDir() string {
	if s.opt.NoBackupDir != "" {
		return s.opt.NoBackupDir
	}
	return s.opt.DataDir
}

func (s *Service) historyOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.settings.Probe.History
}

// historyStore is the history, nil when it cannot be opened. With create
// unset it is also nil when there is none, or no key to read it with.
func (s *Service) historyStore(create bool) *probehist.Store {
	h := &s.hist
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store != nil || h.none && !create {
		return h.store
	}
	if !create && !historyLeft(s.historyDir()) {
		h.none = true
		return nil
	}
	now := s.d.now()
	if age := now.Sub(h.failed); !h.failed.IsZero() && age >= 0 && age < historyRetry {
		return nil
	}
	store, err := s.openHistory(create)
	if !create && os.IsNotExist(err) {
		return nil // no key: a record can still be written, with a new one
	}
	if err != nil {
		h.failed = now
		s.alog.Warnf("probe history not opened: %v", err)
		return nil
	}
	store.SetEnabled(s.historyOn())
	h.store, h.none, h.failed, h.pruned = store, false, time.Time{}, now
	return store
}

// historyLeft reports whether dir holds the history file or a leftover of
// it.
func historyLeft(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return !os.IsNotExist(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), historyFile) {
			return true
		}
	}
	return false
}

// openHistory opens the history, with create set also when that takes a new
// directory or key.
func (s *Service) openHistory(create bool) (*probehist.Store, error) {
	dir := s.historyDir()
	if s.opt.NoBackupDir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := excludeFromBackup(dir); err != nil {
			return nil, err // rather no history than one in the backup
		}
	}
	load := readInstallKey
	if create {
		load = loadOrCreateInstallKey
	}
	key, err := load(s.opt.DataDir)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return probehist.Open(probehist.Options{Path: filepath.Join(dir, historyFile), Key: key, Now: s.d.now})
}

// followHistory turns recording on or off as the settings say now. What is
// recorded stays when it is turned off.
func (s *Service) followHistory() {
	store := s.historyStore(false)
	if store == nil {
		return
	}
	s.hist.mu.Lock()
	store.SetEnabled(s.historyOn())
	s.hist.mu.Unlock()
}

// pruneHistory deletes expired records from the disk now and then, also
// while recording is off.
func (s *Service) pruneHistory() {
	now := s.d.now()
	s.hist.mu.Lock()
	age := now.Sub(s.hist.pruned)
	due := age < 0 || age >= historyPruneEvery
	if due {
		s.hist.pruned = now
	}
	s.hist.mu.Unlock()
	if !due {
		return
	}
	var err error
	if store := s.historyStore(false); store != nil {
		err = store.Prune()
	} else if historyLeft(s.historyDir()) {
		_, err = s.keylessHistory() // opening it prunes
	}
	if err != nil {
		s.alog.Warnf("%v", err)
	}
}

// keylessHistory is the history opened without its key, which neither
// deleting nor pruning needs. Nothing can be read from it or recorded.
func (s *Service) keylessHistory() (*probehist.Store, error) {
	return probehist.Open(probehist.Options{Path: filepath.Join(s.historyDir(), historyFile), Key: make([]byte, installKeySize), Now: s.d.now})
}

// closeHistory saves what is not saved yet.
func (s *Service) closeHistory() {
	s.hist.mu.Lock()
	store := s.hist.store
	s.hist.mu.Unlock()
	if store == nil {
		return
	}
	if err := store.Close(); err != nil {
		s.alog.Warnf("%v", err)
	}
}

// ProbeHistory sums up what was recorded of target.
func (s *Service) ProbeHistory(target string) model.ProbeHistory {
	h := model.ProbeHistory{}
	if store := s.historyStore(false); store != nil {
		h = store.Summary(target)
	}
	h.Enabled = s.historyOn()
	return h
}

// ClearProbeHistory deletes the whole history. A check that has begun
// before is not recorded.
func (s *Service) ClearProbeHistory() error {
	s.hist.mu.Lock()
	s.hist.clears++
	s.hist.mu.Unlock()
	store := s.historyStore(false)
	var err error
	if store == nil { // none, or it cannot be opened
		s.hist.mu.Lock()
		if store, err = s.keylessHistory(); err == nil {
			err = store.Clear()
		}
		s.hist.mu.Unlock()
	} else {
		err = store.Clear()
	}
	s.em.emit(TopicProbe)
	if err != nil {
		return fmt.Errorf(i18n.T("清除检测历史失败：%v"), err)
	}
	return nil
}

// ---- recording ----

// recorded reports whether r is of a kind that is recorded.
func (r *probeRun) recorded() bool { return r.stability || r.ip && r.online }

// recording reports whether r began while the history was on.
func (r *probeRun) recording() bool { return r.history.on }

// beginHistory is the mark of a run that begins now.
func (s *Service) beginHistory() historyMark {
	on := s.historyOn()
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	return historyMark{on: on, clears: s.hist.clears}
}

// wanted reports whether what a run with this mark found is still to be
// recorded: recording is on and the history was not cleared since.
func (s *Service) wanted(m historyMark) bool {
	if !m.on || !s.historyOn() {
		return false
	}
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	return s.hist.clears == m.clears
}

// directNetwork identifies the network a direct run that is recorded is
// measured in; "" for a node, and when it is not known. Addresses of the
// direct exit are compared within one network only.
func (s *Service) directNetwork(r *probeRun) string {
	if r.target != model.ProbeDirect || !r.recording() || s.d.directNet == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.ctx, directNetTimeout)
	defer cancel()
	return s.d.directNet(ctx)
}

// recordRun records the 出口 IP part of r. A run that asked and found no
// address is a failed check.
func (s *Service) recordRun(r *probeRun, network string) {
	s.mu.Lock()
	rep := s.state.probe.ip[r.target]
	s.mu.Unlock()
	s.record(r, network, rep.Addresses, rep.Sources)
}

// recordRound records one round of a ProbeStability. Its network type is
// left unknown: the sources that tell it were not asked, and the guess from
// the ASN alone would pass for a change of the type.
func (s *Service) recordRound(r *probeRun, rd round) {
	if !r.recording() {
		return
	}
	evidence := map[string]ipquality.Evidence{}
	for _, ip := range ipquality.Addresses(rd.facts) {
		evidence[ip] = s.localEvidence(ip)
	}
	addrs := ipquality.Merge(rd.facts, evidence)
	for i := range addrs {
		addrs[i].Kind = ""
	}
	s.record(r, rd.network, addrs, rd.facts)
}

// record adds a check that found addrs to the history, unless r has ended.
func (s *Service) record(r *probeRun, network string, addrs []model.ExitAddress, facts []model.SourceFact) {
	if !s.wanted(r.history) || r.ctx.Err() != nil || !s.probeLive(r) {
		return
	}
	store := s.historyStore(true)
	if store == nil {
		return
	}
	token := store.Begin()
	if !s.wanted(r.history) { // cleared since: the token would not tell
		return
	}
	sm := probehist.Sample{Exit: r.target, Network: network}
	if len(addrs) > 0 {
		a := addrs[0]
		sm.IP, sm.ASN = a.IP, a.Local.ASN
		if from, partial := ipquality.KindSources(a, facts); !partial {
			sm.Kind, sm.KindSources = a.Kind, from
		}
		if a.Place != nil {
			sm.Country = a.Place.Country
		}
		for _, f := range facts {
			if f.Status != model.SourceOK || f.IP != a.IP {
				continue // about another address
			}
			switch f.Source {
			case model.SourceIPPure:
				sm.IPPure = f.Score
			case model.SourceIPQuery:
				sm.IPQuery = f.Score
			}
		}
	}
	if err := store.Record(token, sm); err != nil {
		s.alog.Warnf("%v", err)
	}
	s.em.emit(TopicProbe)
}
