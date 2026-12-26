package app

import (
	"bytes"
	"fmt"
	"maps"
	"os"

	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
)

// writeToldLocked makes runtime.yaml toldRuntime, for another core to run it:
// before the one that runs is stopped, which goes on when that cannot be
// written. anew: it cannot say what the core was told, and the next start is to
// compose another. opMu must be held.
func (s *Service) writeToldLocked() (anew bool, err error) {
	config, err := s.toldRuntime()
	if err != nil {
		s.alog.Warnf("the core starts on a config composed anew: %v", err)
		return true, nil
	}
	failed := func(err error) (bool, error) {
		return false, fmt.Errorf(i18n.T("写入运行时配置失败：%v"), err)
	}
	kept, was, ok := s.readRuntimeInputs()
	if !ok {
		if was, err = os.ReadFile(s.runtime); err != nil {
			return failed(err)
		}
	}
	if bytes.Equal(was, config) {
		return false, nil
	}
	if err := fsx.WriteFile(s.runtime, config, 0o600); err != nil {
		return failed(err)
	}
	at := maps.Clone(s.loadRuleMapsLocked())
	if ids, known := at[configKey(was)]; known {
		at[configKey(config)] = ids
		s.saveRuleMapsLocked(at)
	}
	s.readRuntimeLocked()
	if ok {
		kept.Config = configKey(config)
		s.writeRuntimeInputs(kept)
		s.toldLocked(s.Settings())
	}
	return false, nil
}
