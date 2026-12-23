package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"

	"lanflow/internal/fsx"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// Which runtime rule is which custom rule (specs/rule-hit-count): the core
// reports the rules of its config by position, in its own spelling, so the
// custom ones are told apart by where the composer put them, never by
// comparing text or counting. The positions belong to one config: the
// service uses those of the config the core runs, and switches only when
// the core has taken another one.

// ruleIDs maps the position of a rule in a runtime config to the ID of the
// custom rule it came from. It is not changed once made. Nil: not known, no
// rule counts as a custom one.
type ruleIDs map[int]string

// composedRuleIDs are the positions a composition reported.
func composedRuleIDs(rules []model.CustomRule, out profile.Output) ruleIDs {
	ids := ruleIDs{}
	for i, idx := range out.CustomIndex {
		if idx >= 0 && i < len(rules) && rules[i].ID != "" {
			ids[idx] = rules[i].ID
		}
	}
	return ids
}

// ruleMapFile keeps the positions of runtime.yaml and runtime.yaml.bak, next
// to them, for a core or a backup of a previous run: a core taken over
// (takeover.go) or a start falling back to the backup is not composed here.
const ruleMapFile = "custom-rule-map.json"

// ruleMaps are the ruleIDs of configs by the hex SHA-256 of their content.
type ruleMaps map[string]ruleIDs

func configKey(y []byte) string {
	sum := sha256.Sum256(y)
	return hex.EncodeToString(sum[:])
}

func (s *Service) ruleMapPath() string { return filepath.Join(s.workDir, ruleMapFile) }

// loadRuleMapsLocked returns the maps kept, reading the file of the previous
// run the first time; opMu must be held. A missing or damaged file is no map.
func (s *Service) loadRuleMapsLocked() ruleMaps {
	if s.ruleMaps != nil {
		return s.ruleMaps
	}
	s.ruleMaps = ruleMaps{}
	b, err := os.ReadFile(s.ruleMapPath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.alog.Warnf("custom rule positions: %v", err)
		}
		return s.ruleMaps
	}
	var m ruleMaps
	if err := json.Unmarshal(b, &m); err != nil {
		s.alog.Warnf("custom rule positions: %v", err)
	} else if m != nil {
		s.ruleMaps = m
	}
	return s.ruleMaps
}

// saveRuleMapsLocked keeps m, in memory and on disk; opMu must be held. A
// file that cannot be written only costs the next run the positions.
func (s *Service) saveRuleMapsLocked(m ruleMaps) {
	s.ruleMaps = m
	b, err := json.Marshal(m)
	if err == nil {
		err = fsx.WriteFile(s.ruleMapPath(), b, 0o600)
	}
	if err != nil {
		s.alog.Warnf("custom rule positions: %v", err)
	}
}

// restoreRuleMapsLocked puts back what was known before a commit that was
// rolled back (the two configs may be the same text with other rule IDs);
// opMu must be held.
func (s *Service) restoreRuleMapsLocked(prev ruleMaps) {
	m := maps.Clone(s.ruleMaps)
	maps.Copy(m, prev)
	s.saveRuleMapsLocked(m)
}

// runtimeRuleIDsLocked looks up the positions of what runtime.yaml holds now;
// nil when they are not known. opMu must be held.
func (s *Service) runtimeRuleIDsLocked() ruleIDs {
	b, err := os.ReadFile(s.runtime)
	if err != nil {
		return nil
	}
	return s.loadRuleMapsLocked()[configKey(b)]
}

// setRunningRulesLocked records that the core now runs the config whose
// custom rules are at ids, and ends holdRuleFetchesLocked; call with mu held.
func (s *Service) setRunningRulesLocked(ids ruleIDs) {
	s.state.ruleIDs = ids
	s.state.rulesFloor = s.state.rulesSeq
	s.dropRuleFetchesLocked()
}

// setRunningRules is setRunningRulesLocked taking mu.
func (s *Service) setRunningRules(ids ruleIDs) {
	s.mu.Lock()
	s.setRunningRulesLocked(ids)
	s.mu.Unlock()
}
