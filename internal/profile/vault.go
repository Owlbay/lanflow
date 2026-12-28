package profile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/model"
)

const (
	// SealedPrefix marks a field encrypted at rest by Vault.
	SealedPrefix = "enc:v1:"

	vaultKeyLen   = 32
	vaultNonceLen = 12
)

var (
	// ErrInvalidVaultKey is returned when a vault key is not 32 bytes.
	ErrInvalidVaultKey = errors.New("profile vault: key must be 32 bytes")
	// ErrVaultDecrypt is returned when a sealed field fails authentication or is malformed.
	ErrVaultDecrypt = errors.New("profile vault: decryption failed")
)

// Stored is a secret field as the disk holds it: sealed by a Vault, or in the
// clear where it was written without one. It is not a string, so nothing can
// take the ciphertext for the link or password itself: only Vault.OpenString
// gives that. A field the vault does not open goes back to the disk as the
// Stored it came as. The zero Stored is an empty field.
type Stored struct{ text string }

// Sealed reports whether the field is ciphertext.
func (s Stored) Sealed() bool { return IsSealed(s.text) }

// InTheClear reports whether the field is a secret that is not sealed.
func (s Stored) InTheClear() bool { return s.text != "" && !s.Sealed() }

// MarshalText is what goes into the file.
func (s Stored) MarshalText() ([]byte, error) { return []byte(s.text), nil }

// UnmarshalText reads what MarshalText wrote.
func (s *Stored) UnmarshalText(text []byte) error {
	s.text = string(text)
	return nil
}

// String is for logs, which hold neither secrets nor ciphertext.
func (Stored) String() string { return "[stored secret]" }

// GoString is String for %#v.
func (s Stored) GoString() string { return s.String() }

// Vault seals and opens sensitive string fields using AES-256-GCM with
// per-field additional authenticated data (AAD). Safe for concurrent use.
type Vault struct {
	aead cipher.AEAD
}

// NewVault creates a Vault backed by a 32-byte AES-256-GCM key.
func NewVault(key []byte) (*Vault, error) {
	if len(key) != vaultKeyLen {
		return nil, ErrInvalidVaultKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Vault{aead: aead}, nil
}

// IsSealed reports whether value carries the local vault sealed prefix.
func IsSealed(value string) bool {
	return strings.HasPrefix(value, SealedPrefix)
}

// SealString encrypts plaintext with AES-256-GCM bound to aad:
// "enc:v1:" + base64(nonce || ciphertext). Empty strings remain empty, and
// strings with the prefix are not sealed again. A nil Vault leaves the
// plaintext in the clear.
func (v *Vault) SealString(aad, plaintext string) (Stored, error) {
	if v == nil || plaintext == "" || IsSealed(plaintext) {
		return Stored{plaintext}, nil
	}
	nonce := make([]byte, vaultNonceLen, vaultNonceLen+len(plaintext)+v.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return Stored{}, err
	}
	out := v.aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return Stored{SealedPrefix + base64.StdEncoding.EncodeToString(out)}, nil
}

// SealStringAs is SealString for a value that the disk holds as was: that
// stays while it is still what was sealed. Sealed anew it would be another
// text for the same value.
func (v *Vault) SealStringAs(was Stored, aad, plaintext string) (Stored, error) {
	if was.Sealed() && plaintext != "" {
		if plain, err := v.OpenString(aad, was); err == nil && plain == plaintext {
			return was, nil
		}
	}
	return v.SealString(aad, plaintext)
}

// OpenString decrypts a value produced by SealString using aad. Plaintext
// values without the "enc:v1:" prefix are returned as-is for transparent
// migration from legacy files. A nil Vault opens no sealed value
// (ErrVaultLocked).
func (v *Vault) OpenString(aad string, value Stored) (string, error) {
	if !value.Sealed() {
		return value.text, nil
	}
	if v == nil {
		return "", ErrVaultLocked
	}
	b64, _ := strings.CutPrefix(value.text, SealedPrefix)
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) < vaultNonceLen+v.aead.Overhead() {
		return "", ErrVaultDecrypt
	}
	plain, err := v.aead.Open(nil, raw[:vaultNonceLen], raw[vaultNonceLen:], []byte(aad))
	if err != nil {
		return "", ErrVaultDecrypt
	}
	return string(plain), nil
}

// OpenWithVault opens (creating if needed) a store rooted at dir with v
// attached before loading on-disk JSON files.
func OpenWithVault(dir string, v *Vault) (*Store, error) {
	s, err := openStoreWithVault(dir, v)
	return &Store{s}, err
}

// SetVault configures optional at-rest field encryption on the store.
// When v is non-nil, the sealed fields a store opened without a vault could
// not read are opened. Those v does not open stay unreadable (locked.go) and
// are reported with ErrVaultDecrypt; v is in use either way.
func (s *Store) SetVault(v *Vault) error {
	return s.s.setVault(v)
}

// Reseal seals what the files of the store have in the clear, from before it
// had a vault. It goes by the disk: a file without such a secret is not
// written. What cannot be read stays as it is. The store is only locked for
// writing.
func (s *Store) Reseal() error {
	st := s.s
	st.mu.RLock()
	vault := st.vault
	aggregates := st.aggregateIDs()
	st.mu.RUnlock()
	if vault == nil {
		return nil
	}
	reseal := func(path string, disk diskFile, save func() error) error {
		if clear, err := inTheClear(path, disk); !clear {
			return err
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		return save()
	}
	errs := []error{
		reseal(filepath.Join(st.dir, indexFile), &diskIndex{}, st.saveIndex),
		reseal(filepath.Join(st.dir, manualNodesFile), &diskNodes{}, st.saveManualNodes),
	}
	for _, id := range aggregates {
		errs = append(errs, reseal(st.aggregatePath(id), &diskSpec{}, func() error { return st.resealAggregate(id) }))
	}
	return errors.Join(errs...)
}

// aggregateIDs are the IDs of the aggregate subscriptions; mu held.
func (s *store) aggregateIDs() (out []string) {
	for _, e := range s.index.Subscriptions {
		if e.Source == model.SourceAggregate && validID(e.ID) {
			out = append(out, e.ID)
		}
	}
	return out
}

// InTheClear reports whether the disk has a secret that is not sealed.
func (s *Store) InTheClear() bool {
	st := s.s
	st.mu.RLock()
	defer st.mu.RUnlock()
	in := func(path string, disk diskFile) bool {
		clear, _ := inTheClear(path, disk) // of one that cannot be read whoever needs it says so
		return clear
	}
	return in(filepath.Join(st.dir, indexFile), &diskIndex{}) || in(filepath.Join(st.dir, manualNodesFile), &diskNodes{}) ||
		slices.ContainsFunc(st.aggregateIDs(), func(id string) bool { return in(st.aggregatePath(id), &diskSpec{}) })
}

// resealAggregate writes the spec of aggregate id again; mu held.
func (s *store) resealAggregate(id string) error {
	data, err := os.ReadFile(s.aggregatePath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil // deleted meanwhile
	}
	if err != nil {
		return err
	}
	spec, err := s.decodeAggregateSpec(id, data)
	if errors.Is(err, ErrVaultDecrypt) {
		return nil // aggregateLocked
	}
	if err != nil {
		return err
	}
	return s.writeAggregateSpec(id, spec)
}

// inTheClear reports whether the file at path, which it reads into disk, has
// a secret that is not sealed.
func inTheClear(path string, disk diskFile) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if json.Unmarshal(data, disk) != nil {
		return false, nil // damaged: whoever needs it says so, and it stays
	}
	return slices.ContainsFunc(disk.stored(), func(v *Stored) bool { return v.InTheClear() }), nil
}

func profileURLAAD(id string) string {
	return "local-store/v1/profiles/" + id + "/url"
}

func manualNodeFieldAAD(id, field string) string {
	return "local-store/v1/manual-nodes/" + id + "/" + field
}

func aggregateSourceAAD(id string) string {
	return "local-store/v1/aggregate/" + id + "/source"
}

type manualSecretField struct {
	name string
	ptr  *string
}

func manualNodeSecretFields(n *model.ManualNode) []manualSecretField {
	return []manualSecretField{
		{"password", &n.Password},
		{"uuid", &n.UUID},
		{"token", &n.Token},
		{"authStr", &n.AuthStr},
		{"ssOptsPassword", &n.SSOptsPassword},
		{"obfsPassword", &n.ObfsPassword},
		{"realityShortId", &n.RealityShortID},
	}
}

// The files with sealed fields as they are on the disk: the same JSON as the
// model's, with a Stored over each secret, which hides the model's string.

// diskFile is such a file; stored are its secrets.
type diskFile interface{ stored() []*Stored }

// diskIndex is profiles.json.
type diskIndex struct {
	Current       string      `json:"current"`
	Subscriptions []diskEntry `json:"subscriptions"`
}

func (d *diskIndex) stored() (out []*Stored) {
	for i := range d.Subscriptions {
		out = append(out, &d.Subscriptions[i].URL)
	}
	return out
}

type diskEntry struct {
	indexEntry
	URL Stored `json:"url,omitzero"`
}

// diskNode is an entry of manual-nodes.json.
type diskNode struct {
	model.ManualNode
	Password       Stored `json:"password,omitzero"`
	UUID           Stored `json:"uuid,omitzero"`
	Token          Stored `json:"token,omitzero"`
	AuthStr        Stored `json:"authStr,omitzero"`
	SSOptsPassword Stored `json:"ssOptsPassword,omitzero"`
	ObfsPassword   Stored `json:"obfsPassword,omitzero"`
	RealityShortID Stored `json:"realityShortId,omitzero"`
}

// stored are the fields of manualNodeSecretFields, in its order.
func (d *diskNode) stored() []*Stored {
	return []*Stored{&d.Password, &d.UUID, &d.Token, &d.AuthStr, &d.SSOptsPassword, &d.ObfsPassword, &d.RealityShortID}
}

// diskNodes is manual-nodes.json.
type diskNodes []diskNode

func (d *diskNodes) stored() (out []*Stored) {
	for i := range *d {
		out = append(out, (*d)[i].stored()...)
	}
	return out
}

// diskSpec is profiles/<id>.aggregate.json.
type diskSpec struct {
	model.AggregateSpec
	Sources []diskSource `json:"sources"`
}

func (d *diskSpec) stored() (out []*Stored) {
	for i := range d.Sources {
		for _, s := range d.Sources[i].secrets() {
			out = append(out, s.disk)
		}
	}
	return out
}

type diskSource struct {
	model.AggregateSource
	URL   Stored `json:"url,omitzero"`
	YAML  Stored `json:"yaml,omitzero"`
	Links Stored `json:"links,omitzero"`
}

// secrets pairs each secret of the source in memory with the one on the disk.
func (d *diskSource) secrets() []struct {
	plain *string
	disk  *Stored
} {
	src := &d.AggregateSource
	return []struct {
		plain *string
		disk  *Stored
	}{{&src.URL, &d.URL}, {&src.Links, &d.Links}, {&src.YAML, &d.YAML}}
}
