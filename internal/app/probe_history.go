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

// The history of the 检测 page (package probehist): off until the user turns
// it on, and then one record for each ProbeAll, each ProbeIP that asks the
// online sources and each round of ProbeStability. It is written once the
// result is final; a run that was stopped or taken back leaves none.
//
// The file stays on this machine: nothing that is exported, synced, backed
// up or reported reads it, and on a phone it is kept out of the system's
// backup (Options.NoBackupDir). While recording is off and there is no file,
// nothing is opened or created, the install key included.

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
	none   bool      // off, and there is no file
	failed time.Time // when it could not be opened, zero = it could
	pruned time.Time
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

// historyStore is the history, nil when there is none: recording is off and
// nothing is left of an earlier time, or it cannot be opened.
func (s *Service) historyStore() *probehist.Store {
	h := &s.hist
	h.mu.Lock()
	defer h.mu.Unlock()
	on := s.historyOn()
	if h.store != nil || h.none && !on {
		return h.store
	}
	if !on && !historyLeft(s.historyDir()) {
		h.none = true
		return nil
	}
	now := s.d.now()
	if age := now.Sub(h.failed); !h.failed.IsZero() && age >= 0 && age < historyRetry {
		return nil
	}
	store, err := s.openHistory()
	if err != nil {
		h.failed = now
		s.alog.Warnf("probe history not opened: %v", err)
		return nil
	}
	store.SetEnabled(on)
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

func (s *Service) openHistory() (*probehist.Store, error) {
	dir := s.historyDir()
	if s.opt.NoBackupDir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := excludeFromBackup(dir); err != nil {
			return nil, err // rather no history than one in the backup
		}
	}
	key, err := loadOrCreateInstallKey(s.opt.DataDir)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return probehist.Open(probehist.Options{Path: filepath.Join(dir, historyFile), Key: key, Now: s.d.now})
}

// followHistory turns recording on or off as the settings say now. What is
// recorded stays when it is turned off.
func (s *Service) followHistory() {
	store := s.historyStore()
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
	store := s.historyStore()
	if store == nil {
		return
	}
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
	if err := store.Prune(); err != nil {
		s.alog.Warnf("%v", err)
	}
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
	if store := s.historyStore(); store != nil {
		h = store.Summary(target)
	}
	h.Enabled = s.historyOn()
	return h
}

// ClearProbeHistory deletes the whole history. A check that has begun
// before is not recorded.
func (s *Service) ClearProbeHistory() error {
	store := s.historyStore()
	var err error
	if store == nil {
		// None, or it cannot be opened: deleting needs no key.
		s.hist.mu.Lock()
		if store, err = probehist.Open(probehist.Options{Path: filepath.Join(s.historyDir(), historyFile), Key: make([]byte, installKeySize), Now: s.d.now}); err == nil {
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
func (r *probeRun) recording() bool { return r.history != probehist.Token{} }

// beginHistory is the token of a run that begins now, the zero one when
// nothing is to be recorded.
func (s *Service) beginHistory() probehist.Token {
	if !s.historyOn() {
		return probehist.Token{}
	}
	store := s.historyStore()
	if store == nil {
		return probehist.Token{}
	}
	return store.Begin()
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

// recordRun records the 出口 IP part of r. A run that found no address, or
// could not ask, is a failed check.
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
	if !r.recording() || r.ctx.Err() != nil || !s.probeLive(r) {
		return
	}
	store := s.historyStore()
	if store == nil {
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
	if err := store.Record(r.history, sm); err != nil {
		s.alog.Warnf("%v", err)
	}
	s.em.emit(TopicProbe)
}
