package app

import (
	"fmt"
	"slices"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// ManualNodes returns all user-defined proxy nodes in order.
func (s *Service) ManualNodes() []model.ManualNode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.ManualNode, len(s.state.manualNodes))
	for i, n := range s.state.manualNodes {
		n.ALPN = append([]string(nil), n.ALPN...)
		out[i] = n
	}
	return out
}

// SaveManualNode validates, stores and applies a user-defined proxy node
// (adding when ID is empty, updating when ID matches). If the core is
// running it reloads; if no subscription exists and this is the first manual
// node, it starts the core when a binary is present.
func (s *Service) SaveManualNode(n model.ManualNode) (model.ManualNode, error) {
	n, err := profile.ValidateManualNode(n)
	if err != nil {
		return n, err
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	defer s.byUser()()

	old := s.d.store.ManualNodes()
	next := make([]model.ManualNode, 0, len(old)+1)
	next = append(next, old...)
	var prev *model.ManualNode
	if n.ID == "" {
		next = append(next, n)
	} else {
		found := false
		for i := range next {
			if next[i].ID == n.ID {
				p := model.CloneManualNode(next[i])
				prev = &p
				next[i] = n
				found = true
				break
			}
		}
		if !found {
			next = append(next, n)
		}
	}

	seen := map[string]bool{}
	for _, x := range next {
		if seen[x.Name] {
			return n, fmt.Errorf(i18n.T("已存在名为「%s」的手动节点，请换一个名称。"), x.Name)
		}
		seen[x.Name] = true
	}
	if newNodeSecret(prev, n) {
		if err := s.needKey(fillsNode + n.ID); err != nil {
			return n, err
		}
	}
	profile.AssignNodeIDs(next) // what is stored is what the core takes (inputsOf)

	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()

	var p prepared
	if bin != "" {
		if p, err = s.prepare(composeArgs{manualNodes: next, useManualNodes: true}); err != nil {
			return n, err
		}
	}

	saved, err := s.d.store.SetManualNodes(next)
	if err != nil {
		p.discard()
		return n, fmt.Errorf(i18n.T("保存手动节点失败：%v"), err)
	}
	s.nodesChanged()

	var outNode model.ManualNode
	for _, x := range saved {
		if (n.ID != "" && x.ID == n.ID) || (n.ID == "" && x.Name == n.Name) {
			outNode = x
			break
		}
	}

	_, hasSub := s.d.store.Current()
	if s.running() {
		if p.tmp != "" {
			if err := s.reloadPrepared(p); err != nil {
				_, _ = s.d.store.SetManualNodes(old)
				s.nodesChanged()
				return n, heldOr(err, fmt.Errorf(i18n.T("手动节点已撤销：%v"), err))
			}
		} else if err := s.reloadLocked(); err != nil {
			_, _ = s.d.store.SetManualNodes(old)
			s.nodesChanged()
			return n, heldOr(err, fmt.Errorf(i18n.T("手动节点已撤销：%v"), err))
		}
		s.onManualNodeSaved(prev, outNode)
		return outNode, nil
	}

	p.discard()
	if !hasSub && len(old) == 0 && bin != "" && s.mayStartItself(startFirst) {
		_ = s.startLocked()
	}
	s.onManualNodeSaved(prev, outNode)
	return outNode, nil
}

// DeleteManualNode removes a user-defined proxy node by ID and updates the
// running core (stopping it if neither subscriptions nor manual nodes remain).
func (s *Service) DeleteManualNode(id string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	old := s.d.store.ManualNodes()
	next := make([]model.ManualNode, 0, len(old))
	for _, x := range old {
		if x.ID != id {
			next = append(next, x)
		}
	}
	if len(next) == len(old) {
		return nil
	}

	_, hasSub := s.d.store.Current()
	if !hasSub && len(next) == 0 {
		if _, err := s.d.store.SetManualNodes(next); err != nil {
			return fmt.Errorf(i18n.T("保存手动节点失败：%v"), err)
		}
		s.nodesChanged()
		s.onManualNodeDeleted(id)
		if s.running() {
			return s.stopLocked()
		}
		return nil
	}

	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()

	var p prepared
	if bin != "" && s.running() {
		var err error
		if p, err = s.prepare(composeArgs{manualNodes: next, useManualNodes: true}); err != nil {
			return err
		}
	}

	if _, err := s.d.store.SetManualNodes(next); err != nil {
		p.discard()
		return fmt.Errorf(i18n.T("保存手动节点失败：%v"), err)
	}
	s.nodesChanged()

	var err error
	switch {
	case !s.running():
		p.discard()
	case p.tmp != "":
		err = s.reloadPrepared(p)
	default:
		err = s.reloadLocked()
	}
	if takenBack(err) {
		_, _ = s.d.store.SetManualNodes(old)
		s.nodesChanged()
		return heldOr(err, fmt.Errorf(i18n.T("手动节点已撤销：%v"), err))
	}
	s.onManualNodeDeleted(id)
	return err
}

// newNodeSecret reports whether n has a credential that prev, nil for none, does
// not have.
func newNodeSecret(prev *model.ManualNode, n model.ManualNode) bool {
	return slices.ContainsFunc(syncfile.ManualNodeSecretFields, func(f string) bool {
		v := *modelSecretPtr(&n, f)
		return v != "" && (prev == nil || v != *modelSecretPtr(prev, f))
	})
}

// nodesChanged follows a change of the stored manual nodes, also one that was
// taken back: the file may have it by then.
func (s *Service) nodesChanged() {
	s.refreshStore(TopicProxies, TopicStatus)
	s.markSyncDirty()
	s.em.emit(TopicSettings) // ConfigSyncStatus says what is still to be uploaded
}

func (s *Service) onManualNodeSaved(prev *model.ManualNode, cur model.ManualNode) {
	s.markSyncDirty()
	s.nodeSaved(prev, cur)
	if prev == nil || s.Settings().Sync.Mode == model.SyncOff {
		return
	}
	for _, f := range syncfile.ManualNodeSecretFields {
		if *modelSecretPtr(prev, f) != "" && *modelSecretPtr(&cur, f) == "" {
			s.forgetManualNodeSecret(cur.ID, f)
		}
	}
}

func (s *Service) onManualNodeDeleted(id string) {
	s.markSyncDirty()
	s.nodeDeleted(id)
	if s.Settings().Sync.Mode != model.SyncOff {
		s.forgetManualNodeSecrets(id)
	}
}
