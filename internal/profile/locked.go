package profile

import (
	"errors"
	"os"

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
type lockedFields map[string]string

// open returns the value of a field read from the disk. One that v cannot
// open is kept in l and returned empty with the reason.
func (l lockedFields) open(v *Vault, aad, value string) (string, error) {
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
func (l lockedFields) seal(v *Vault, aad, value string) (string, error) {
	if kept := l[aad]; value == "" && kept != "" {
		return kept, nil
	}
	if v == nil {
		return value, nil
	}
	return v.SealString(aad, value)
}

// LinkLocked reports whether subscription id has a link that cannot be read.
func (s *Store) LinkLocked(id string) bool {
	st := s.s
	st.mu.RLock()
	defer st.mu.RUnlock()
	i := st.find(id)
	return i >= 0 && st.index.Subscriptions[i].URL == "" && st.locked[profileURLAAD(id)] != ""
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
		if *f.ptr == "" && manualNodeUses(n, f.name) && s.locked[manualNodeFieldAAD(n.ID, f.name)] != "" {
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
		if e.URL == "" && st.locked[profileURLAAD(e.ID)] != "" {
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
