package syncfile

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"lanflow/internal/i18n"
)

// A .lanflow export pack is a zip of
//
//	lanflow.yaml               the settings, as ExportSettings writes them
//	data/<kind>-<id>.json      each data item's plaintext
//	pack.json                  the format, version and item list
//
// The items are plain, not sealed with the data key, so a device without
// the sync passphrase can import the pack; the app seals the whole zip
// with an export passphrase (SealBackupEnvelope) instead. Reading
// accepts only these names — no paths that could leave a directory — and
// stops at MaxDataItemSize per file and MaxDataTotalSize in all,
// whatever the zip's headers claim.

const (
	// LanflowPackFormat is pack.json's format.
	LanflowPackFormat = "lanflow-pack"
	// LanflowPackVersion is the pack version this build writes and the
	// highest it reads.
	LanflowPackVersion = 1

	packYAML     = "lanflow.yaml"
	packManifest = "pack.json"
	packDataDir  = "data/"
	packDataExt  = ".json"
)

// Errors of the .lanflow pack.
var (
	ErrLanflowPackInvalid = i18n.Error("不是有效的 .lanflow 文件，或文件已损坏。")
	ErrDataItemTooLarge   = i18n.Error("有数据项超过 20 MiB 的单项上限。")
	ErrDataTooLarge       = i18n.Error("数据总量超过 200 MiB 的上限。")
)

// PackItem is one data item of a .lanflow pack.
type PackItem struct {
	Kind  DataKind
	ID    string
	Plain []byte // the item's plaintext, as sealed into an .lfd file
}

type packIndex struct {
	Format string          `json:"format"`
	V      int             `json:"v"`
	Items  []packIndexItem `json:"items"`
}

type packIndexItem struct {
	Kind DataKind `json:"kind"`
	ID   string   `json:"id"`
}

func packItemName(kind DataKind, id string) string {
	return packDataDir + string(kind) + "-" + id + packDataExt
}

// parsePackItemName is the kind and ID of a data/<kind>-<id>.json name,
// ok only for a valid kind and ID (which hold no / or ..).
func parsePackItemName(name string) (DataKind, string, bool) {
	rest, ok := strings.CutPrefix(name, packDataDir)
	if !ok {
		return "", "", false
	}
	rest, ok = strings.CutSuffix(rest, packDataExt)
	if !ok {
		return "", "", false
	}
	k, id, ok := strings.Cut(rest, "-") // kinds hold no '-'
	kind := DataKind(k)
	if !ok || !kind.Valid() || !idPattern.MatchString(id) {
		return "", "", false
	}
	return kind, id, true
}

// PackLanflow writes a .lanflow pack (unencrypted zip) of the settings
// yaml and items, in a stable order.
func PackLanflow(yaml []byte, items []PackItem) ([]byte, error) {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b PackItem) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID))
	})
	if len(yaml) > MaxDataItemSize {
		return nil, ErrDataItemTooLarge
	}
	total := int64(len(yaml))
	idx := packIndex{Format: LanflowPackFormat, V: LanflowPackVersion, Items: make([]packIndexItem, 0, len(sorted))}
	for i, it := range sorted {
		if err := checkDataItem(it.Kind, it.ID); err != nil {
			return nil, err
		}
		if i > 0 && sorted[i-1].Kind == it.Kind && sorted[i-1].ID == it.ID {
			return nil, errors.New(i18n.Tf("数据项「%s/%s」重复", it.Kind, it.ID))
		}
		if len(it.Plain) > MaxDataItemSize {
			return nil, ErrDataItemTooLarge
		}
		if total += int64(len(it.Plain)); total > MaxDataTotalSize {
			return nil, ErrDataTooLarge
		}
		idx.Items = append(idx.Items, packIndexItem{Kind: it.Kind, ID: it.ID})
	}
	head, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, b []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	if err := add(packManifest, head); err != nil {
		return nil, err
	}
	if err := add(packYAML, yaml); err != nil {
		return nil, err
	}
	for _, it := range sorted {
		if err := add(packItemName(it.Kind, it.ID), it.Plain); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnpackLanflow reads a .lanflow pack (unencrypted zip). It refuses any
// name but lanflow.yaml, pack.json and data/<kind>-<id>.json, repeated
// names, items not matching pack.json, a pack version above
// LanflowPackVersion (ErrDataForeign), and files over the size limits
// (ErrDataItemTooLarge, ErrDataTooLarge). Items come in pack.json's order.
func UnpackLanflow(b []byte) (yaml []byte, items []PackItem, err error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil { // including zip.ErrInsecurePath
		return nil, nil, ErrLanflowPackInvalid
	}
	var (
		head    []byte
		haveYML bool
		total   int64
		plain   = map[packIndexItem][]byte{}
		seen    = map[string]bool{}
	)
	for _, f := range zr.File {
		if seen[f.Name] {
			return nil, nil, ErrLanflowPackInvalid
		}
		seen[f.Name] = true
		kind, id, isItem := parsePackItemName(f.Name)
		if !isItem && f.Name != packYAML && f.Name != packManifest {
			return nil, nil, ErrLanflowPackInvalid
		}
		data, err := readPackFile(f, MaxDataTotalSize-total)
		if err != nil {
			return nil, nil, err
		}
		total += int64(len(data))
		switch {
		case isItem:
			plain[packIndexItem{Kind: kind, ID: id}] = data
		case f.Name == packYAML:
			yaml, haveYML = data, true
		default:
			head = data
		}
	}
	if head == nil || !haveYML {
		return nil, nil, ErrLanflowPackInvalid
	}
	var idx packIndex
	if json.Unmarshal(head, &idx) != nil || idx.Format != LanflowPackFormat || idx.V < 1 {
		return nil, nil, ErrLanflowPackInvalid
	}
	if idx.V > LanflowPackVersion {
		return nil, nil, ErrDataForeign
	}
	if len(idx.Items) != len(plain) {
		return nil, nil, ErrLanflowPackInvalid
	}
	items = make([]PackItem, 0, len(idx.Items))
	for _, it := range idx.Items {
		p, ok := plain[it]
		if !ok {
			return nil, nil, ErrLanflowPackInvalid // missing, or listed twice
		}
		delete(plain, it)
		if p == nil {
			p = []byte{}
		}
		items = append(items, PackItem{Kind: it.Kind, ID: it.ID, Plain: p})
	}
	return yaml, items, nil
}

// readPackFile reads f, at most MaxDataItemSize and at most left bytes:
// the reader is limited, not the zip header's size trusted.
func readPackFile(f *zip.File, left int64) ([]byte, error) {
	if f.UncompressedSize64 > MaxDataItemSize {
		return nil, ErrDataItemTooLarge
	}
	if f.UncompressedSize64 > uint64(left) {
		return nil, ErrDataTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, ErrLanflowPackInvalid
	}
	defer rc.Close()
	limit := min(int64(MaxDataItemSize), left)
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, ErrLanflowPackInvalid
	}
	if int64(len(data)) > limit {
		if limit == MaxDataItemSize {
			return nil, ErrDataItemTooLarge
		}
		return nil, ErrDataTooLarge
	}
	return data, nil
}
