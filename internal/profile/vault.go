package profile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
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

// SealString encrypts plaintext with AES-256-GCM bound to aad and returns
// "enc:v1:" + base64(nonce || ciphertext). Empty strings remain empty, and
// already-sealed strings are returned unchanged.
func (v *Vault) SealString(aad, plaintext string) (string, error) {
	if plaintext == "" || IsSealed(plaintext) {
		return plaintext, nil
	}
	nonce := make([]byte, vaultNonceLen, vaultNonceLen+len(plaintext)+v.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := v.aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return SealedPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// OpenString decrypts a value produced by SealString using aad. Plaintext
// values without the "enc:v1:" prefix are returned as-is for transparent
// migration from legacy files. A nil Vault opens no sealed value
// (ErrVaultLocked).
func (v *Vault) OpenString(aad, value string) (string, error) {
	if value == "" || !IsSealed(value) {
		return value, nil
	}
	if v == nil {
		return "", ErrVaultLocked
	}
	b64, _ := strings.CutPrefix(value, SealedPrefix)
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
