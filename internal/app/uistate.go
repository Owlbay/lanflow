package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

const uiStateFile = "ui-state.json"

func loadUIStateFile(dir string) (model.UIState, bool) {
	data, err := os.ReadFile(filepath.Join(dir, uiStateFile))
	if err != nil {
		return model.UIState{}, false
	}
	var u model.UIState
	if json.Unmarshal(data, &u) != nil {
		return model.UIState{}, false
	}
	return u, true
}

func saveUIStateFile(dir string, u model.UIState) error {
	data, err := json.Marshal(u)
	if err != nil {
		return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
	}
	if err := writeFileAtomic(filepath.Join(dir, uiStateFile), data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("保存设置失败：%v"), err)
	}
	return nil
}

// UI state (docs/design.md §5.2 展开状态: remember each group's expanded
// state) is persisted to ui-state.json (and merged on loadSettings) so a
// click on a group header or sort column never rewrites settings.json or
// goes near the core.

// UIState returns the remembered presentation state.
func (s *Service) UIState() model.UIState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return copyUIState(s.state.settings.UI)
}

// SaveUIState records u and writes ui-state.json. It replaces the whole
// state: two pages that read, change and save their own field race with
// each other; UpdateUIState does not.
func (s *Service) SaveUIState(u model.UIState) error {
	return s.UpdateUIState(func(cur *model.UIState) { cur.Replace(u) })
}

// UpdateUIState changes the remembered presentation state in place and
// writes ui-state.json: fn gets the current state (a private copy) under
// the settings lock, so concurrent updates of different fields (one page's
// open groups, another's log level) never lose each other. fn must not
// block or call back into the service. A new theme, and what a Wayland
// desktop confirmed of the shortcuts, is told as a change of the settings:
// the tray's panel and the window, which may be other processes, have it
// too.
func (s *Service) UpdateUIState(fn func(*model.UIState)) error {
	changed, err := s.updateUIState(fn)
	if changed {
		s.em.emit(TopicSettings)
	}
	return err
}

func (s *Service) updateUIState(fn func(*model.UIState)) (changed bool, err error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.mu.Lock()
	u := copyUIState(s.state.settings.UI)
	was, confirmed := u.Theme, maps.Clone(u.ShortcutsConfirmed)
	fn(&u)
	s.state.settings.UI = copyUIState(u)
	s.mu.Unlock()
	// What the window reads of it may be another process's copy.
	changed = u.Theme != was || !maps.Equal(u.ShortcutsConfirmed, confirmed)
	return changed, saveUIStateFile(s.opt.DataDir, u)
}

func copyUIState(u model.UIState) model.UIState {
	out := u
	out.ShortcutsConfirmed = maps.Clone(u.ShortcutsConfirmed)
	if u.OpenGroups != nil {
		out.OpenGroups = make(map[string]bool, len(u.OpenGroups))
		for k, v := range u.OpenGroups {
			out.OpenGroups[k] = v
		}
	}
	if u.Sizes != nil {
		out.Sizes = make(map[string]float32, len(u.Sizes))
		for k, v := range u.Sizes {
			out.Sizes[k] = v
		}
	}
	if u.PinnedProxies != nil {
		out.PinnedProxies = make([]string, len(u.PinnedProxies))
		copy(out.PinnedProxies, u.PinnedProxies)
	}
	if u.OverviewOrder != nil {
		out.OverviewOrder = make([]string, len(u.OverviewOrder))
		copy(out.OverviewOrder, u.OverviewOrder)
	}
	return out
}
