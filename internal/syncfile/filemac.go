package syncfile

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"lanflow/internal/i18n"
)

// Authentication of lanflow.yaml (specs/sync-integrity §1). A file sealed
// with the sync passphrase carries, in its encryption block, a write
// sequence number and a MAC of the whole file:
//
//	macKey = HKDF-SHA256(syncKey, salt=nil, info="lanflow-yaml-mac-v1", 32)
//	body   = Encode(doc with Encryption.MAC = "")      (seq included)
//	mac    = hex(HMAC-SHA256(macKey, "lanflow.yaml/mac/v1\x00" ‖ body))
//
// Anyone who can write the sync folder but does not know the passphrase
// can neither change a field nor replay an older file (a lower seq)
// without the devices noticing. Verification relies on Encode being
// canonical: decoding a file and encoding it again gives the same bytes.
// A file without the encryption block cannot be authenticated at all.

const (
	fileMACInfo   = "lanflow-yaml-mac-v1"
	fileMACDomain = "lanflow.yaml/mac/v1\x00"
)

// Errors of VerifyDoc.
var (
	ErrFileUnsigned = i18n.Error("同步文件没有用同步口令加密，无法确认它是否被改动。")
	ErrFileNoMAC    = i18n.Error("同步文件缺少校验码，可能由旧版本写入，或校验码被删除。")
	ErrFileBadMAC   = i18n.Error("同步文件的校验码不符，文件可能被改动过。")
)

// FileMACKey derives the key of lanflow.yaml's MAC from the 32-byte sync
// key, apart from the key of the sealed fields.
func FileMACKey(syncKey []byte) ([]byte, error) {
	if len(syncKey) != keyLen {
		return nil, errors.New("syncfile: sync key must be 32 bytes")
	}
	return hkdf.Key(sha256.New, syncKey, nil, fileMACInfo, keyLen)
}

// fileMAC is the MAC of doc (its own MAC left out) under macKey.
func fileMAC(doc Doc, macKey []byte) []byte {
	e := *doc.Encryption
	e.MAC = ""
	doc.Encryption = &e
	m := hmac.New(sha256.New, macKey)
	m.Write([]byte(fileMACDomain))
	m.Write(Encode(doc))
	return m.Sum(nil)
}

// StampDoc sets the doc's write sequence number to seq and fills in its
// MAC under syncKey. The doc must have an encryption block; StampDoc
// gives it a copy of the block, so a block shared with another Doc is
// left as it was.
func StampDoc(doc *Doc, syncKey []byte, seq int) error {
	if doc.Encryption == nil {
		return ErrFileUnsigned
	}
	macKey, err := FileMACKey(syncKey)
	if err != nil {
		return err
	}
	e := *doc.Encryption
	e.Seq = seq
	e.MAC = ""
	doc.Encryption = &e
	e.MAC = hex.EncodeToString(fileMAC(*doc, macKey))
	return nil
}

// VerifyDoc checks the doc's MAC under syncKey: ErrFileUnsigned without
// an encryption block, ErrFileNoMAC with a block but no MAC, ErrFileBadMAC
// when the MAC does not match (a field was changed, or another key).
// It says nothing of the sequence number: the caller compares it with the
// highest one it has accepted.
func VerifyDoc(doc Doc, syncKey []byte) error {
	if doc.Encryption == nil {
		return ErrFileUnsigned
	}
	if doc.Encryption.MAC == "" {
		return ErrFileNoMAC
	}
	macKey, err := FileMACKey(syncKey)
	if err != nil {
		return err
	}
	got, err := hex.DecodeString(doc.Encryption.MAC)
	if err != nil || !hmac.Equal(got, fileMAC(doc, macKey)) {
		return ErrFileBadMAC
	}
	return nil
}

// Unstamped is the doc's encoding without its sequence number and MAC:
// what to compare to tell whether two files hold the same configuration,
// since the stamp differs on every write.
func Unstamped(doc Doc) []byte {
	if doc.Encryption != nil {
		e := *doc.Encryption
		e.Seq, e.MAC = 0, ""
		doc.Encryption = &e
	}
	return Encode(doc)
}
