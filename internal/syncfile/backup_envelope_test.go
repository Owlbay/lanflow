package syncfile

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestBackupEnvelopeRoundTrip(t *testing.T) {
	t.Parallel()
	const pass = "correct horse battery staple"
	masterKey, masterSalt, err := NewBackupMasterKey(pass)
	if err != nil {
		t.Fatalf("NewBackupMasterKey: %v", err)
	}
	if len(masterKey) != keyLen || len(masterSalt) != saltLen {
		t.Fatalf("unexpected lengths: key=%d salt=%d", len(masterKey), len(masterSalt))
	}

	plaintext := []byte("format: 1\nsubscriptions:\n  - id: s1\n    url: https://sub.example.com/?token=super-secret-token\n")
	env1, err := SealBackupEnvelope(plaintext, masterKey, masterSalt)
	if err != nil {
		t.Fatalf("SealBackupEnvelope: %v", err)
	}
	env2, err := SealBackupEnvelope(plaintext, masterKey, masterSalt)
	if err != nil {
		t.Fatalf("SealBackupEnvelope 2: %v", err)
	}
	if bytes.Equal(env1, env2) {
		t.Fatal("two envelopes of the same plaintext must have fresh backupSalt and nonce")
	}
	if strings.Contains(string(env1), "super-secret-token") || strings.Contains(string(env1), "sub.example.com") {
		t.Fatalf("envelope leaked plaintext: %s", env1)
	}
	if !IsBackupEnvelope(env1) {
		t.Fatal("IsBackupEnvelope returned false for valid envelope")
	}
	if IsBackupEnvelope(plaintext) || IsBackupEnvelope([]byte(`{"app":"lanflow","format":1}`)) || IsBackupEnvelope(nil) {
		t.Fatal("IsBackupEnvelope returned true for non-envelope data")
	}

	peekedSalt, err := PeekBackupEnvelopeSalt(env1)
	if err != nil {
		t.Fatalf("PeekBackupEnvelopeSalt: %v", err)
	}
	if !bytes.Equal(peekedSalt, masterSalt) {
		t.Fatal("peeked masterSalt mismatch")
	}

	// Open with stored masterKey.
	gotKey, err := OpenBackupEnvelopeWithKey(env1, masterKey)
	if err != nil {
		t.Fatalf("OpenBackupEnvelopeWithKey: %v", err)
	}
	if !bytes.Equal(gotKey, plaintext) {
		t.Fatalf("plaintext mismatch (key): got %q", gotKey)
	}

	// Open with passphrase (cross-device restore).
	gotPass, err := OpenBackupEnvelopeWithPassphrase(env1, pass)
	if err != nil {
		t.Fatalf("OpenBackupEnvelopeWithPassphrase: %v", err)
	}
	if !bytes.Equal(gotPass, plaintext) {
		t.Fatalf("plaintext mismatch (passphrase): got %q", gotPass)
	}

	// Empty plaintext roundtrips cleanly.
	emptyEnv, err := SealBackupEnvelope([]byte{}, masterKey, masterSalt)
	if err != nil {
		t.Fatalf("SealBackupEnvelope empty: %v", err)
	}
	gotEmpty, err := OpenBackupEnvelopeWithKey(emptyEnv, masterKey)
	if err != nil || len(gotEmpty) != 0 {
		t.Fatalf("open empty: len=%d err=%v", len(gotEmpty), err)
	}
}

func TestBackupEnvelopeWrongAndEmptyPassphrase(t *testing.T) {
	t.Parallel()
	masterKey, masterSalt, err := NewBackupMasterKey("my-strong-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	env, err := SealBackupEnvelope([]byte("secret payload"), masterKey, masterSalt)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := OpenBackupEnvelopeWithPassphrase(env, ""); !errors.Is(err, ErrBackupPassphraseRequired) {
		t.Fatalf("empty passphrase: got %v, want ErrBackupPassphraseRequired", err)
	}
	if _, err := OpenBackupEnvelopeWithPassphrase(env, "wrong-passphrase"); !errors.Is(err, ErrBackupWrongPassphrase) {
		t.Fatalf("wrong passphrase: got %v, want ErrBackupWrongPassphrase", err)
	}

	otherKey, _, err := NewBackupMasterKey("my-strong-passphrase") // different salt -> different key
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBackupEnvelopeWithKey(env, otherKey); !errors.Is(err, ErrBackupWrongPassphrase) {
		t.Fatalf("wrong master key: got %v, want ErrBackupWrongPassphrase", err)
	}

	if _, _, err := NewBackupMasterKey("short"); !errors.Is(err, ErrShortBackupPassphrase) {
		t.Fatalf("short passphrase: got %v, want ErrShortBackupPassphrase", err)
	}
}

func TestBackupEnvelopeTamperDetection(t *testing.T) {
	t.Parallel()
	masterKey, masterSalt, err := NewBackupMasterKey("tamper-test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	rawEnv, err := SealBackupEnvelope([]byte("format: 1\n"), masterKey, masterSalt)
	if err != nil {
		t.Fatal(err)
	}
	var orig BackupEnvelope
	if err := json.Unmarshal(rawEnv, &orig); err != nil {
		t.Fatal(err)
	}

	flipBase64 := func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) == 0 {
			t.Fatalf("bad b64 %q", s)
		}
		b[0] ^= 0xff
		return base64.StdEncoding.EncodeToString(b)
	}

	cases := map[string]struct {
		mut     func(*BackupEnvelope)
		wantErr error
	}{
		"tampered time AAD": {
			mut:     func(e *BackupEnvelope) { e.Time = orig.Time + 1 },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered memoryKiB AAD": {
			mut:     func(e *BackupEnvelope) { e.MemoryKiB = orig.MemoryKiB + 1 },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered threads AAD": {
			mut:     func(e *BackupEnvelope) { e.Threads = orig.Threads + 1 },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered masterSalt AAD": {
			mut:     func(e *BackupEnvelope) { e.MasterSalt = flipBase64(e.MasterSalt) },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered backupSalt AAD": {
			mut:     func(e *BackupEnvelope) { e.BackupSalt = flipBase64(e.BackupSalt) },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered nonce": {
			mut:     func(e *BackupEnvelope) { e.Nonce = flipBase64(e.Nonce) },
			wantErr: ErrBackupWrongPassphrase,
		},
		"tampered ciphertext": {
			mut:     func(e *BackupEnvelope) { e.Ciphertext = flipBase64(e.Ciphertext) },
			wantErr: ErrBackupWrongPassphrase,
		},
		"wrong format": {
			mut:     func(e *BackupEnvelope) { e.Format = "other-format" },
			wantErr: ErrBackupCorrupt,
		},
		"unsupported version": {
			mut:     func(e *BackupEnvelope) { e.V = 2 },
			wantErr: ErrBackupCorrupt,
		},
		"unsupported kdf": {
			mut:     func(e *BackupEnvelope) { e.KDF = "scrypt" },
			wantErr: ErrBackupCorrupt,
		},
		"OOM memoryKiB > 256MiB": {
			mut:     func(e *BackupEnvelope) { e.MemoryKiB = 256*1024 + 1 },
			wantErr: ErrBackupCorrupt,
		},
		"huge memoryKiB 1GiB": {
			mut:     func(e *BackupEnvelope) { e.MemoryKiB = 1024 * 1024 },
			wantErr: ErrBackupCorrupt,
		},
		"time too high": {
			mut:     func(e *BackupEnvelope) { e.Time = maxTime + 1 },
			wantErr: ErrBackupCorrupt,
		},
		"threads too high": {
			mut:     func(e *BackupEnvelope) { e.Threads = maxThreads + 1 },
			wantErr: ErrBackupCorrupt,
		},
		"short masterSalt": {
			mut:     func(e *BackupEnvelope) { e.MasterSalt = base64.StdEncoding.EncodeToString([]byte("short")) },
			wantErr: ErrBackupCorrupt,
		},
		"short nonce": {
			mut:     func(e *BackupEnvelope) { e.Nonce = base64.StdEncoding.EncodeToString([]byte("short")) },
			wantErr: ErrBackupCorrupt,
		},
		"truncated ciphertext": {
			mut:     func(e *BackupEnvelope) { e.Ciphertext = base64.StdEncoding.EncodeToString([]byte("tiny")) },
			wantErr: ErrBackupCorrupt,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := orig
			tc.mut(&e)
			data, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := OpenBackupEnvelopeWithKey(data, masterKey); !errors.Is(err, tc.wantErr) {
				t.Fatalf("OpenBackupEnvelopeWithKey: got %v, want %v", err, tc.wantErr)
			}
			// OOM & corrupt cases must be rejected BEFORE running Argon2id!
			if tc.wantErr == ErrBackupCorrupt {
				if _, err := OpenBackupEnvelopeWithPassphrase(data, "tamper-test-passphrase"); !errors.Is(err, ErrBackupCorrupt) {
					t.Fatalf("OpenBackupEnvelopeWithPassphrase: got %v, want ErrBackupCorrupt", err)
				}
			}
		})
	}

	// Malformed JSON.
	if _, err := OpenBackupEnvelopeWithKey([]byte("{not json"), masterKey); !errors.Is(err, ErrBackupCorrupt) {
		t.Fatalf("bad json: %v", err)
	}
	if _, err := PeekBackupEnvelopeSalt([]byte("{not json")); !errors.Is(err, ErrBackupCorrupt) {
		t.Fatalf("peek bad json: %v", err)
	}
}

func TestSealMemoryLimit256MiB(t *testing.T) {
	t.Parallel()
	enc := testSharedEnc().enc
	enc.MemoryKiB = 256*1024 + 1
	if err := enc.Validate(); err == nil {
		t.Fatal("Validate accepted memoryKiB > 256 MiB")
	}
	if _, err := enc.DeriveKey(testPass); err == nil {
		t.Fatal("DeriveKey accepted memoryKiB > 256 MiB")
	}
	enc.MemoryKiB = 256 * 1024
	if err := enc.Validate(); err != nil {
		t.Fatalf("Validate rejected memoryKiB == 256 MiB: %v", err)
	}
}
