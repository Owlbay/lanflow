package syncfile

import (
	"bytes"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"lanflow/internal/i18n"
)

// Whole-document E2E encrypted WebDAV backup envelope (Issue #98 P0-2).
//
// Each backup is encrypted end-to-end before upload as a compact versioned
// JSON envelope:
//
//   - Master key: Argon2id(passphrase, masterSalt, time=3, memory=64 MiB, threads=4) → 32 B.
//     Only {masterSalt, masterKey} is stored in this device's keychain; the raw
//     passphrase is never persisted.
//   - Per-backup DEK: HKDF-SHA256(masterKey, backupSalt, "lanflow-backup-dek-v1") → 32 B,
//     with a fresh random 16 B backupSalt per backup.
//   - Payload: AES-256-GCM with a fresh random 12 B nonce. Every header field
//     (format, v, kdf, time, memoryKiB, threads, masterSalt, backupSalt) is
//     authenticated as AAD so tampering with KDF parameters or header metadata
//     fails authentication.

const (
	// BackupEnvelopeFormat identifies a Lanflow encrypted backup envelope.
	BackupEnvelopeFormat = "lanflow-backup-enc"
	// BackupEnvelopeVersion is the current envelope schema version.
	BackupEnvelopeVersion = 1

	backupDEKInfo = "lanflow-backup-dek-v1"
)

// Typed sentinel errors for encrypted WebDAV backup envelopes.
var (
	ErrBackupPassphraseRequired = i18n.Error("该备份已加密，请输入备份加密口令。")
	ErrBackupWrongPassphrase    = i18n.Error("备份加密口令不正确。")
	ErrBackupCorrupt            = i18n.Error("加密备份文件已损坏或格式不受支持。")
	ErrShortBackupPassphrase    = i18n.Error("备份加密口令至少需要 8 个字符。")
)

// BackupEnvelope is the compact JSON representation of an encrypted backup.
type BackupEnvelope struct {
	Format     string `json:"format"`
	V          int    `json:"v"`
	KDF        string `json:"kdf"`
	Time       int    `json:"time"`
	MemoryKiB  int    `json:"memoryKiB"`
	Threads    int    `json:"threads"`
	MasterSalt string `json:"masterSalt"` // base64, 16 bytes
	BackupSalt string `json:"backupSalt"` // base64, 16 bytes
	Nonce      string `json:"nonce"`      // base64, 12 bytes
	Ciphertext string `json:"ciphertext"` // base64, AES-256-GCM ciphertext + tag
}

// backupEnvelopeHeader is the subset of BackupEnvelope bound into GCM AAD.
type backupEnvelopeHeader struct {
	Format     string `json:"format"`
	V          int    `json:"v"`
	KDF        string `json:"kdf"`
	Time       int    `json:"time"`
	MemoryKiB  int    `json:"memoryKiB"`
	Threads    int    `json:"threads"`
	MasterSalt string `json:"masterSalt"`
	BackupSalt string `json:"backupSalt"`
}

func backupEnvelopeAAD(env BackupEnvelope) []byte {
	b, _ := json.Marshal(backupEnvelopeHeader{
		Format:     env.Format,
		V:          env.V,
		KDF:        env.KDF,
		Time:       env.Time,
		MemoryKiB:  env.MemoryKiB,
		Threads:    env.Threads,
		MasterSalt: env.MasterSalt,
		BackupSalt: env.BackupSalt,
	})
	return b
}

// NewBackupMasterKey generates a fresh 16-byte masterSalt and derives the
// 32-byte masterKey from passphrase using Argon2id with default parameters.
func NewBackupMasterKey(passphrase string) (masterKey, masterSalt []byte, err error) {
	if utf8.RuneCountInString(passphrase) < MinPassphraseLen {
		return nil, nil, ErrShortBackupPassphrase
	}
	masterSalt = make([]byte, saltLen)
	if _, err := rand.Read(masterSalt); err != nil {
		return nil, nil, err
	}
	masterKey, err = DeriveBackupMasterKey(passphrase, masterSalt)
	if err != nil {
		return nil, nil, err
	}
	return masterKey, masterSalt, nil
}

// DeriveBackupMasterKey derives a 32-byte Argon2id master key from passphrase
// and masterSalt using the default KDF parameters (time=3, memory=64 MiB, threads=4).
func DeriveBackupMasterKey(passphrase string, salt []byte) ([]byte, error) {
	return DeriveBackupMasterKeyWithParams(passphrase, salt, newCost.time, newCost.memoryKiB, newCost.threads)
}

// DeriveBackupMasterKeyWithParams derives a 32-byte Argon2id master key using
// explicit KDF parameters, enforcing the package's safety bounds.
func DeriveBackupMasterKeyWithParams(passphrase string, salt []byte, timeCost, memoryKiB, threads int) ([]byte, error) {
	if passphrase == "" {
		return nil, ErrBackupPassphraseRequired
	}
	if len(salt) < saltLen || timeCost < 1 || timeCost > maxTime || memoryKiB < minMemoryKiB || memoryKiB > maxMemoryKiB || threads < 1 || threads > maxThreads {
		return nil, ErrBackupCorrupt
	}
	return argon2.IDKey([]byte(passphrase), salt, uint32(timeCost), uint32(memoryKiB), uint8(threads), keyLen), nil
}

// SealBackupEnvelope encrypts plaintext into a compact versioned JSON envelope
// under a per-backup DEK derived from masterKey and a fresh random backupSalt.
func SealBackupEnvelope(plaintext []byte, masterKey []byte, masterSalt []byte) ([]byte, error) {
	if len(masterKey) != keyLen {
		return nil, errors.New("syncfile: backup master key must be 32 bytes")
	}
	if len(masterSalt) < saltLen {
		return nil, errors.New("syncfile: backup master salt must be at least 16 bytes")
	}
	backupSalt := make([]byte, saltLen)
	if _, err := rand.Read(backupSalt); err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	dek, err := hkdf.Key(sha256.New, masterKey, backupSalt, backupDEKInfo, keyLen)
	if err != nil {
		return nil, err
	}
	defer clear(dek)

	aead, err := newAEAD(dek)
	if err != nil {
		return nil, err
	}
	env := BackupEnvelope{
		Format:     BackupEnvelopeFormat,
		V:          BackupEnvelopeVersion,
		KDF:        KDFArgon2id,
		Time:       newCost.time,
		MemoryKiB:  newCost.memoryKiB,
		Threads:    newCost.threads,
		MasterSalt: base64.StdEncoding.EncodeToString(masterSalt),
		BackupSalt: base64.StdEncoding.EncodeToString(backupSalt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
	}
	aad := backupEnvelopeAAD(env)
	ct := aead.Seal(nil, nonce, plaintext, aad)
	env.Ciphertext = base64.StdEncoding.EncodeToString(ct)
	return json.Marshal(env)
}

func parseBackupEnvelope(data []byte) (env BackupEnvelope, masterSalt, backupSalt, nonce, ciphertext []byte, err error) {
	if err := json.Unmarshal(data, &env); err != nil {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	if env.Format != BackupEnvelopeFormat || env.V != BackupEnvelopeVersion || env.KDF != KDFArgon2id {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	if env.Time < 1 || env.Time > maxTime || env.MemoryKiB < minMemoryKiB || env.MemoryKiB > maxMemoryKiB || env.Threads < 1 || env.Threads > maxThreads {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	masterSalt, err = base64.StdEncoding.DecodeString(env.MasterSalt)
	if err != nil || len(masterSalt) < saltLen {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	backupSalt, err = base64.StdEncoding.DecodeString(env.BackupSalt)
	if err != nil || len(backupSalt) < saltLen {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	nonce, err = base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != nonceLen {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	ciphertext, err = base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil || len(ciphertext) < 16 {
		return env, nil, nil, nil, nil, ErrBackupCorrupt
	}
	return env, masterSalt, backupSalt, nonce, ciphertext, nil
}

func openBackupEnvelope(env BackupEnvelope, backupSalt, nonce, ciphertext, masterKey []byte) ([]byte, error) {
	if len(masterKey) != keyLen {
		return nil, ErrBackupWrongPassphrase
	}
	dek, err := hkdf.Key(sha256.New, masterKey, backupSalt, backupDEKInfo, keyLen)
	if err != nil {
		return nil, ErrBackupCorrupt
	}
	defer clear(dek)

	aead, err := newAEAD(dek)
	if err != nil {
		return nil, ErrBackupCorrupt
	}
	plain, err := aead.Open(nil, nonce, ciphertext, backupEnvelopeAAD(env))
	if err != nil {
		return nil, ErrBackupWrongPassphrase
	}
	if plain == nil {
		plain = []byte{}
	}
	return plain, nil
}

// OpenBackupEnvelopeWithKey decrypts envelope using a pre-derived 32-byte
// masterKey (for example, loaded from the system keychain).
func OpenBackupEnvelopeWithKey(envelope []byte, masterKey []byte) ([]byte, error) {
	env, _, backupSalt, nonce, ciphertext, err := parseBackupEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	return openBackupEnvelope(env, backupSalt, nonce, ciphertext, masterKey)
}

// OpenBackupEnvelopeWithPassphrase validates envelope parameters, derives the
// master key from passphrase and the envelope's masterSalt, and decrypts the
// payload.
func OpenBackupEnvelopeWithPassphrase(envelope []byte, passphrase string) ([]byte, error) {
	env, masterSalt, backupSalt, nonce, ciphertext, err := parseBackupEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	if passphrase == "" {
		return nil, ErrBackupPassphraseRequired
	}
	masterKey, err := DeriveBackupMasterKeyWithParams(passphrase, masterSalt, env.Time, env.MemoryKiB, env.Threads)
	if err != nil {
		return nil, err
	}
	defer clear(masterKey)
	return openBackupEnvelope(env, backupSalt, nonce, ciphertext, masterKey)
}

// IsBackupEnvelope reports whether data looks like a Lanflow encrypted backup
// JSON envelope.
func IsBackupEnvelope(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	var head struct {
		Format string `json:"format"`
	}
	return json.Unmarshal(trimmed, &head) == nil && head.Format == BackupEnvelopeFormat
}

// PeekBackupEnvelopeSalt validates the envelope header and returns its decoded
// masterSalt, so a caller can check whether a locally stored master key matches
// before attempting decryption.
func PeekBackupEnvelopeSalt(data []byte) ([]byte, error) {
	_, masterSalt, _, _, _, err := parseBackupEnvelope(data)
	if err != nil {
		return nil, err
	}
	return masterSalt, nil
}
