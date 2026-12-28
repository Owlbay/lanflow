package app

import (
	"maps"
	"strings"

	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// A credential of a manual node may be empty here for two reasons: this machine
// lacks it (the file has it sealed while there is no key, or as a reference the
// keychain does not know), or the user has none. Only the second is a change:
// written, it takes the credential from every device. So syncPersist.Missing
// keeps which are the first, over a restart, and what the file has for them is
// written back. Loading a file says it anew; here a field leaves the list once
// it is filled in, or its node is deleted. Saving a node with the field still
// empty, as to rename it, does not say that it has none.

// missingNodeRefs is syncPersist.Missing.
func (s *Service) missingNodeRefs() map[string]string {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return maps.Clone(s.cs.missing)
}

// expectMissing adds refs, of a file that is about to be loaded, to
// syncPersist.Missing: before the nodes are stored without them, as from then on
// nothing else tells them from emptied ones. The error is that this is not on
// the disk, so the file may not be loaded. undo takes it back.
func (s *Service) expectMissing(refs map[string]string) (undo func(), err error) {
	type entry struct {
		ref string
		had bool
	}
	was := map[string]entry{}
	err = s.changeSyncState(func() bool {
		for path, ref := range refs {
			if old, had := s.cs.missing[path]; !had || old != ref {
				was[path], s.cs.missing[path] = entry{old, had}, ref
			}
		}
		return len(was) > 0 || len(refs) > 0 && s.cs.unsaved
	})
	undo = func() {
		_ = s.changeSyncState(func() bool {
			for path, old := range was {
				switch {
				case s.cs.missing[path] != refs[path]: // the user's by now
				case old.had:
					s.cs.missing[path] = old.ref
				default:
					delete(s.cs.missing, path)
				}
			}
			return len(was) > 0
		})
	}
	return undo, err
}

// setMissingNodes records what a file that was loaded has and this machine
// lacks: all there is of that.
func (s *Service) setMissingNodes(refs map[string]string) {
	changed := false
	s.changeSyncState(func() bool {
		changed = !maps.Equal(s.cs.missing, refs)
		was := s.cs.missingAll
		s.cs.missing, s.cs.missingAll = maps.Clone(refs), true
		return changed || !was
	})
	if changed {
		s.em.emit(TopicSettings) // ConfigSyncStatus names the nodes
	}
}

// findMissingNodes makes syncPersist.Missing, which an older version did not
// keep, complete by doc, the sync file: what doc has and this machine does not
// is missing, unless the user has emptied it since.
func (s *Service) findMissingNodes(doc syncfile.Doc) {
	s.cs.mu.Lock()
	s.loadSyncHashesLocked()
	all := s.cs.missingAll
	s.cs.mu.Unlock()
	if all || s.configLocked() != nil {
		return
	}
	found := s.lackedOf(doc)
	s.changeSyncState(func() bool {
		if s.cs.missingAll {
			return false
		}
		for path, ref := range found {
			if _, known := s.cs.missing[path]; !known {
				s.cs.missing[path] = ref
			}
		}
		maps.DeleteFunc(s.cs.missing, func(_, ref string) bool { return ref == "" })
		s.cs.missingAll = true
		return true
	})
}

// lackedOf is what doc, the sync file, has of the credentials that the nodes of
// this machine do not have.
func (s *Service) lackedOf(doc syncfile.Doc) map[string]string {
	own := map[string]model.ManualNode{}
	for _, n := range s.d.store.ManualNodes() {
		own[n.ID] = n
	}
	found := map[string]string{}
	for i := range doc.ManualNodes {
		e := &doc.ManualNodes[i]
		n, ok := own[e.ID]
		if !ok {
			continue
		}
		for _, f := range syncfile.ManualNodeSecretFields {
			ref := *e.SecretFieldPtr(f)
			if ref == "" || *modelSecretPtr(&n, f) != "" {
				continue
			}
			if _, ok := syncfile.KeychainKey(ref); !ok {
				ref = syncfile.ManualNodeSecretRef(e.ID, f)
			}
			found[syncfile.ManualNodeSecretPath(e.ID, f)] = ref
		}
	}
	return found
}

// nodeSaved updates syncPersist.Missing: the user has saved cur in place of
// prev, nil for a new node.
func (s *Service) nodeSaved(prev *model.ManualNode, cur model.ManualNode) {
	filled := false
	s.changeSyncState(func() bool {
		changed := false
		for _, f := range syncfile.ManualNodeSecretFields {
			path := syncfile.ManualNodeSecretPath(cur.ID, f)
			ref, had := s.cs.missing[path]
			switch {
			case *modelSecretPtr(&cur, f) != "":
				filled = filled || ref != ""
			case prev != nil && *modelSecretPtr(prev, f) == "" && profile.ManualNodeUses(cur, f):
				continue // as it was
			case !s.cs.missingAll:
				s.cs.missing[path] = ""
				changed = changed || !had || ref != ""
				continue
			}
			delete(s.cs.missing, path)
			changed = changed || had
		}
		return changed
	})
	if filled {
		s.forgetAgreed() // emptied again, it is as it was when it was missing, but for the user
	}
}

// nodeDeleted forgets what the manual node id lacked.
func (s *Service) nodeDeleted(id string) {
	s.changeSyncState(func() bool {
		n := len(s.cs.missing)
		maps.DeleteFunc(s.cs.missing, func(path, _ string) bool { return strings.HasPrefix(path, syncfile.ManualNodeSecretPath(id, "")) })
		return len(s.cs.missing) != n
	})
}

// nodesLacking names those of nodes that lack a credential on this machine.
func (s *Service) nodesLacking(nodes []model.ManualNode) (names []string) {
	missing := s.missingNodeRefs()
	for _, n := range nodes {
		lacks := profile.ManualNodeMissingSecret(n)
		for _, f := range syncfile.ManualNodeSecretFields {
			lacks = lacks || missing[syncfile.ManualNodeSecretPath(n.ID, f)] != "" && *modelSecretPtr(&n, f) == ""
		}
		if lacks {
			names = append(names, n.Name)
		}
	}
	return names
}

// keepMissing has doc, of this machine's configuration, say of the credentials
// that are missing here (missingNodeRefs) what the file said. One that its
// protocol requires is missing in any case: the user cannot leave it empty, and
// other devices refuse a file without it.
func keepMissing(doc *syncfile.Doc, missing map[string]string) {
	for i := range doc.ManualNodes {
		e := &doc.ManualNodes[i]
		for _, f := range syncfile.ManualNodeSecretFields {
			if p := e.SecretFieldPtr(f); *p == "" {
				*p = missing[syncfile.ManualNodeSecretPath(e.ID, f)]
			}
		}
		for _, f := range profile.ManualNodeMissing(manualNodeFromDoc(*e)) {
			*e.SecretFieldPtr(f) = syncfile.ManualNodeSecretRef(e.ID, f)
		}
	}
}
