package syncfile

import (
	"bytes"
	"cmp"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"lanflow/internal/i18n"
)

// The data bundle (specs/data-bundle-sync): what lanflow.yaml does not
// carry — local file subscriptions, aggregate subscriptions, aggregate
// templates and, optionally, downloaded subscription content — kept in
// the sync folder's data/ directory, which older versions never look at:
//
//	data/manifest.json          written last: the commit point
//	data/items/<kind>-<id>.lfd  one encrypted file per item
//
// An .lfd file is "LFD1" ‖ 12-byte nonce ‖ AES-256-GCM ciphertext, with
// lanflow-data/v1/<kind>/<id> as the additional data, so a file moved to
// another item fails to open. The key is derived from the sync key with
// HKDF (info lanflow-data-v1), apart from the key of lanflow.yaml's
// sealed fields. The manifest holds no names, links or node data: per
// item only the hash of its file (to tell a complete download) and an
// HMAC of its plaintext (to tell a change without revealing equal
// contents).

// DataKind is the kind of a data bundle item.
type DataKind string

// The item kinds.
const (
	DataLocal     DataKind = "local"     // a local file subscription: metadata, content, legacy override
	DataAggregate DataKind = "aggregate" // an aggregate subscription: metadata and spec
	DataTemplate  DataKind = "template"  // an aggregate template
	DataContent   DataKind = "content"   // a link subscription's downloaded content
)

// Valid reports whether k is one of the item kinds.
func (k DataKind) Valid() bool {
	switch k {
	case DataLocal, DataAggregate, DataTemplate, DataContent:
		return true
	}
	return false
}

const (
	// DataManifestFormat is the manifest's format.
	DataManifestFormat = "lanflow-data"
	// DataManifestVersion is the manifest version this build writes and
	// the highest it reads.
	DataManifestVersion = 1

	// MaxDataItemSize is the largest item (plaintext) the bundle carries.
	MaxDataItemSize = 20 << 20
	// MaxDataTotalSize is the most the bundle carries in all.
	MaxDataTotalSize = 200 << 20

	dataKeyInfo   = "lanflow-data-v1"
	manifestInfo  = "lanflow-data-manifest-v1"
	dataCheckText = "lanflow-data-check"
	dataKeyCheckN = 16
	dataMagic     = "LFD1"
	dataAADPrefix = "lanflow-data/v1/"
)

// Errors of the data bundle's format.
var (
	ErrDataForeign         = i18n.Error("数据包由更新版本的 Lanflow 写入，请先升级 Lanflow。")
	ErrDataKeyMismatch     = i18n.Error("数据包的密钥与本机的同步口令不符，口令可能已在其他设备上修改。")
	ErrDataItemDamaged     = i18n.Error("数据项已损坏，或不属于这一项。")
	ErrDataManifestInvalid = i18n.Error("数据包清单无效。")
	// ErrDataManifestUnsigned is a manifest without a MAC: written by an
	// older version, or the MAC was taken out.
	ErrDataManifestUnsigned = i18n.Error("数据包清单缺少校验码，可能由旧版本写入，或校验码被删除。")
	// ErrDataManifestBadMAC is a manifest whose MAC does not match.
	ErrDataManifestBadMAC = i18n.Error("数据包清单的校验码不符，清单可能被改动过。")
)

// dataManifestError is ErrDataManifestInvalid with what is wrong.
type dataManifestError struct{ detail string }

func (e dataManifestError) Error() string {
	return i18n.Tf("数据包清单无效：%s", e.detail)
}

func (e dataManifestError) Is(target error) bool { return target == ErrDataManifestInvalid }

// DataManifest is data/manifest.json.
type DataManifest struct {
	Format     string      `json:"format"`
	V          int         `json:"v"`
	Generation int         `json:"generation"`
	KeyCheck   string      `json:"keyCheck"` // DataKeyCheck of the data key
	Options    DataOptions `json:"options"`
	WrittenAt  time.Time   `json:"writtenAt"`
	Device     string      `json:"device,omitempty"` // os.Hostname, shown only
	// Disabled marks a bundle left behind when the sync passphrase was
	// turned off: kept, not deleted, until the user clears it.
	Disabled bool        `json:"disabled,omitempty"`
	Items    []DataEntry `json:"items"`
	// MAC is hex HMAC-SHA256 of the manifest's canonical form with MAC
	// left out, under a key derived from the data key (SignDataManifest).
	// Older versions neither write nor read it.
	MAC string `json:"mac,omitempty"`
}

// DataOptions are the bundle's options, the same on every device.
type DataOptions struct {
	IncludeContent bool `json:"includeContent"` // carry link subscriptions' content (DataContent)
}

// DataEntry is one item of the manifest; Deleted marks a tombstone.
type DataEntry struct {
	Kind       DataKind  `json:"kind"`
	ID         string    `json:"id"`
	FileSha256 string    `json:"fileSha256,omitempty"` // hex SHA-256 of the .lfd file
	MAC        string    `json:"mac,omitempty"`        // DataItemMAC of the plaintext
	Size       int64     `json:"size,omitempty"`       // plaintext bytes
	ModifiedAt time.Time `json:"modifiedAt,omitzero"`
	Deleted    bool      `json:"deleted,omitempty"`
}

// DeriveDataKey derives the data bundle's key from the 32-byte sync key.
func DeriveDataKey(syncKey []byte) ([]byte, error) {
	if len(syncKey) != keyLen {
		return nil, errors.New("syncfile: sync key must be 32 bytes")
	}
	return hkdf.Key(sha256.New, syncKey, nil, dataKeyInfo, keyLen)
}

// DataKeyCheck is the manifest's keyCheck for dataKey: the first 16
// characters of base64(HMAC-SHA256(dataKey, "lanflow-data-check")).
func DataKeyCheck(dataKey []byte) string {
	m := hmac.New(sha256.New, dataKey)
	m.Write([]byte(dataCheckText))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))[:dataKeyCheckN]
}

// CheckKey reports ErrDataKeyMismatch when the manifest was written with
// another data key (the passphrase was changed elsewhere).
func (m DataManifest) CheckKey(dataKey []byte) error {
	if subtle.ConstantTimeCompare([]byte(m.KeyCheck), []byte(DataKeyCheck(dataKey))) != 1 {
		return ErrDataKeyMismatch
	}
	return nil
}

// manifestMAC is the MAC of m (its own MAC left out) under dataKey.
func manifestMAC(m DataManifest, dataKey []byte) []byte {
	k, err := hkdf.Key(sha256.New, dataKey, nil, manifestInfo, keyLen)
	if err != nil {
		panic("syncfile: hkdf: " + err.Error()) // only for a length over 255 hashes
	}
	m.MAC = ""
	h := hmac.New(sha256.New, k)
	h.Write(m.Encode())
	return h.Sum(nil)
}

// SignDataManifest fills in the manifest's MAC under dataKey:
// hex HMAC-SHA256(HKDF(dataKey, info lanflow-data-manifest-v1),
// Encode(m with MAC "")). Sign last, after every other field is set.
func SignDataManifest(m *DataManifest, dataKey []byte) {
	m.MAC = hex.EncodeToString(manifestMAC(*m, dataKey))
}

// VerifyDataManifest checks the manifest's MAC under dataKey:
// ErrDataManifestUnsigned without one, ErrDataManifestBadMAC when it does
// not match (a field was changed, or another key). It says nothing of the
// generation: the caller compares it with the one it has seen.
func VerifyDataManifest(m DataManifest, dataKey []byte) error {
	if m.MAC == "" {
		return ErrDataManifestUnsigned
	}
	got, err := hex.DecodeString(m.MAC)
	if err != nil || !hmac.Equal(got, manifestMAC(m, dataKey)) {
		return ErrDataManifestBadMAC
	}
	return nil
}

func dataAAD(kind DataKind, id string) []byte {
	return []byte(dataAADPrefix + string(kind) + "/" + id)
}

func checkDataItem(kind DataKind, id string) error {
	if !kind.Valid() || !idPattern.MatchString(id) {
		return errors.New(i18n.Tf("数据项「%s/%s」的种类或 ID 无效", kind, id))
	}
	return nil
}

// SealDataItem encrypts the plaintext of item kind/id into an .lfd file.
func SealDataItem(dataKey []byte, kind DataKind, id string, plain []byte) ([]byte, error) {
	if err := checkDataItem(kind, id); err != nil {
		return nil, err
	}
	aead, err := newAEAD(dataKey)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(dataMagic)+nonceLen, len(dataMagic)+nonceLen+len(plain)+aead.Overhead())
	copy(out, dataMagic)
	nonce := out[len(dataMagic):]
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(out, nonce, plain, dataAAD(kind, id)), nil
}

// OpenDataItem decrypts the .lfd file of item kind/id. A wrong key, a
// damaged file and a file of another item all give ErrDataItemDamaged.
func OpenDataItem(dataKey []byte, kind DataKind, id string, file []byte) ([]byte, error) {
	if err := checkDataItem(kind, id); err != nil {
		return nil, err
	}
	aead, err := newAEAD(dataKey)
	if err != nil {
		return nil, err
	}
	head := len(dataMagic) + nonceLen
	if len(file) < head+aead.Overhead() || string(file[:len(dataMagic)]) != dataMagic {
		return nil, ErrDataItemDamaged
	}
	plain, err := aead.Open(nil, file[len(dataMagic):head], file[head:], dataAAD(kind, id))
	if err != nil {
		return nil, ErrDataItemDamaged
	}
	if plain == nil {
		plain = []byte{}
	}
	return plain, nil
}

// DataItemMAC is the manifest's mac of item kind/id with plaintext plain:
// hex HMAC-SHA256(dataKey, kind ‖ 0 ‖ id ‖ 0 ‖ plain).
func DataItemMAC(dataKey []byte, kind DataKind, id string, plain []byte) string {
	m := hmac.New(sha256.New, dataKey)
	m.Write([]byte(kind))
	m.Write([]byte{0})
	m.Write([]byte(id))
	m.Write([]byte{0})
	m.Write(plain)
	return hex.EncodeToString(m.Sum(nil))
}

func isHexSHA256(s string) bool {
	if len(s) != 2*sha256.Size {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// DecodeDataManifest reads data/manifest.json. It refuses another format,
// a version above DataManifestVersion (ErrDataForeign), unknown kinds,
// invalid IDs and repeated items.
func DecodeDataManifest(b []byte) (DataManifest, error) {
	var m DataManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return DataManifest{}, dataManifestError{i18n.T("不是有效的 JSON")}
	}
	if m.Format != DataManifestFormat {
		return DataManifest{}, dataManifestError{i18n.Tf("格式「%s」不是 lanflow-data", m.Format)}
	}
	if m.V > DataManifestVersion {
		return DataManifest{}, ErrDataForeign
	}
	if m.V < 1 {
		return DataManifest{}, dataManifestError{i18n.Tf("版本号 %d 无效", m.V)}
	}
	if m.Generation < 0 {
		return DataManifest{}, dataManifestError{i18n.T("generation 不能为负数")}
	}
	if m.MAC != "" && !isHexSHA256(m.MAC) {
		return DataManifest{}, dataManifestError{i18n.T("清单的 mac 应为 64 位十六进制数")}
	}
	seen := make(map[DataEntry]bool, len(m.Items))
	for i, e := range m.Items {
		n := i + 1
		if !e.Kind.Valid() {
			return DataManifest{}, dataManifestError{i18n.Tf("第 %d 项的种类「%s」未知", n, e.Kind)}
		}
		if !idPattern.MatchString(e.ID) {
			return DataManifest{}, dataManifestError{i18n.Tf("第 %d 项的 ID 无效", n)}
		}
		key := DataEntry{Kind: e.Kind, ID: e.ID}
		if seen[key] {
			return DataManifest{}, dataManifestError{i18n.Tf("第 %d 项重复", n)}
		}
		seen[key] = true
		if e.Size < 0 {
			return DataManifest{}, dataManifestError{i18n.Tf("第 %d 项的大小无效", n)}
		}
		if !e.Deleted && (!isHexSHA256(e.FileSha256) || !isHexSHA256(e.MAC)) {
			return DataManifest{}, dataManifestError{i18n.Tf("第 %d 项缺少有效的 fileSha256 或 mac", n)}
		}
	}
	return m, nil
}

// Encode writes the manifest in its canonical form: items sorted by kind
// and ID, times in UTC. The same manifest always gives the same bytes.
func (m DataManifest) Encode() []byte {
	m.WrittenAt = m.WrittenAt.UTC()
	items := make([]DataEntry, len(m.Items))
	for i, e := range m.Items {
		e.ModifiedAt = e.ModifiedAt.UTC()
		items[i] = e
	}
	slices.SortFunc(items, func(a, b DataEntry) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	})
	m.Items = items
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	_ = enc.Encode(m) // the types always encode
	return buf.Bytes()
}
