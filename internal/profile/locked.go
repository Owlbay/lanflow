package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"lanflow/internal/model"
)

// Sealed values the store cannot open: the vault key was not readable (the
// user refused the keychain, no keyring), or is not the one that sealed
// them. In memory such a field is empty, so the ciphertext is never taken
// for the link or credential itself; the store keeps it aside by its AAD
// and writes it back whenever the field is still empty. A value entered in
// its place, or deleting the entry, is what removes it from the disk.

// ErrVaultLocked is returned for sealed fields read without a vault, and
// for a change that would overwrite a sealed value nobody has seen.
var ErrVaultLocked = errors.New("profile vault: sealed value cannot be read")

// lockedFields are the ciphertexts of the unreadable fields by their AAD.
type lockedFields map[string]Stored

// open returns the value of a field read from the disk. One that v cannot
// open is kept in l and returned empty with the reason.
func (l lockedFields) open(v *Vault, aad string, value Stored) (string, error) {
	plain, err := v.OpenString(aad, value)
	if err != nil {
		l[aad] = value
		return "", err
	}
	return plain, nil
}

// seal returns what the disk holds for a field: the ciphertext kept for an
// unreadable one that is still empty, else value sealed with v (as it is
// without a vault).
func (l lockedFields) seal(v *Vault, aad, value string) (Stored, error) {
	if kept := l[aad]; value == "" && kept.Sealed() {
		return kept, nil
	}
	return v.SealString(aad, value)
}

// openField is lockedFields.open; mu held for writing.
func (s *store) openField(v *Vault, aad string, value Stored) (string, error) {
	plain, err := s.locked.open(v, aad, value)
	if err == nil && value.Sealed() {
		s.sealed[aad] = value
	}
	return plain, err
}

// sealField is lockedFields.seal, which leaves a value that has not changed as
// the disk has it: what the core started with stays the same thing
// (StoredSecrets). mu held for writing.
func (s *store) sealField(aad, value string) (Stored, error) {
	if value == "" || s.vault == nil {
		return s.locked.seal(s.vault, aad, value)
	}
	was, before := s.sealed[aad], s.sealedBefore[aad]
	out, err := s.vault.SealStringAs(was, aad, value)
	if err == nil && out != was && before.Sealed() {
		out, err = s.vault.SealStringAs(before, aad, value) // a change taken back
	}
	if err == nil && out.Sealed() && out != was {
		s.sealed[aad], s.sealedBefore[aad] = out, was
	}
	return out, err
}

// LinkLocked reports whether subscription id has a link that cannot be read.
func (s *Store) LinkLocked(id string) bool {
	st := s.s
	st.mu.RLock()
	defer st.mu.RUnlock()
	i := st.find(id)
	return i >= 0 && st.index.Subscriptions[i].URL == "" && st.locked[profileURLAAD(id)].Sealed()
}

// ManualNodeLocked reports whether a credential n needs is empty because
// the stored one cannot be read.
func (s *Store) ManualNodeLocked(n model.ManualNode) bool {
	s.s.mu.RLock()
	defer s.s.mu.RUnlock()
	return s.s.nodeLocked(n)
}

// nodeLocked is ManualNodeLocked; mu held.
func (s *store) nodeLocked(n model.ManualNode) bool {
	for _, f := range manualNodeSecretFields(&n) {
		if *f.ptr == "" && ManualNodeUses(n, f.name) && s.locked[manualNodeFieldAAD(n.ID, f.name)].Sealed() {
			return true
		}
	}
	return false
}

// AggregateLocked reports whether the sources of aggregate subscription id
// are there but cannot be read.
func (s *Store) AggregateLocked(id string) bool {
	s.s.mu.RLock()
	defer s.s.mu.RUnlock()
	return s.s.aggregateLocked(id)
}

// aggregateLocked is AggregateLocked; mu held.
func (s *store) aggregateLocked(id string) bool {
	if !validID(id) {
		return false
	}
	data, err := os.ReadFile(s.aggregatePath(id))
	if err != nil {
		return false
	}
	_, err = s.decodeAggregateSpec(id, data)
	return errors.Is(err, ErrVaultLocked) || errors.Is(err, ErrVaultDecrypt)
}

// Locked says which parts of the store have values that cannot be read.
type Locked struct{ Links, Nodes, Aggregates bool }

// Locked looks for the values that cannot be read. On a store opened
// without a vault that is every sealed value on the disk.
func (s *Store) Locked() Locked {
	st := s.s
	st.mu.RLock()
	defer st.mu.RUnlock()
	var out Locked
	for _, e := range st.index.Subscriptions {
		if e.URL == "" && st.locked[profileURLAAD(e.ID)].Sealed() {
			out.Links = true
		}
		if e.Source == model.SourceAggregate && st.aggregateLocked(e.ID) {
			out.Aggregates = true
		}
	}
	for _, n := range st.manualNodes {
		if st.nodeLocked(n) {
			out.Nodes = true
		}
	}
	return out
}

// StoredSecrets are the credentials of the manual nodes as the disk holds them,
// a text for each that changes when the credential does.
func (s *Store) StoredSecrets() ([]string, error) {
	st := s.s
	st.mu.RLock()
	defer st.mu.RUnlock()
	data, err := os.ReadFile(filepath.Join(st.dir, manualNodesFile))
	if errors.Is(err, os.ErrNotExist) || err == nil && len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var disk diskNodes
	if err == nil {
		err = json.Unmarshal(data, &disk)
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for i := range disk {
		for j, f := range manualNodeSecretFields(&disk[i].ManualNode) {
			if v := *disk[i].stored()[j]; v.text != "" {
				out = append(out, manualNodeFieldAAD(disk[i].ID, f.name), v.text)
			}
		}
	}
	return out, nil
}

// SameSecrets reports whether the nodes that a and b have both have the same
// credentials in them.
func SameSecrets(a, b []model.ManualNode) bool {
	of := map[string]model.ManualNode{}
	for _, n := range b {
		of[n.ID] = n
	}
	for _, n := range a {
		m, ok := of[n.ID]
		if !ok {
			continue
		}
		other := manualNodeSecretFields(&m)
		for i, f := range manualNodeSecretFields(&n) {
			if *f.ptr != *other[i].ptr {
				return false
			}
		}
	}
	return true
}

// WithoutSecrets returns nodes without their credentials.
func WithoutSecrets(nodes []model.ManualNode) []model.ManualNode {
	out := slices.Clone(nodes)
	for i := range out {
		for _, f := range manualNodeSecretFields(&out[i]) {
			*f.ptr = ""
		}
	}
	return out
}
