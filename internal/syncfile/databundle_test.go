package syncfile

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func testDataKey(t *testing.T, fill byte) []byte {
	t.Helper()
	k, err := DeriveDataKey(bytes.Repeat([]byte{fill}, keyLen))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestDeriveDataKey(t *testing.T) {
	t.Parallel()
	syncKey := bytes.Repeat([]byte{7}, keyLen)
	a, err := DeriveDataKey(syncKey)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := DeriveDataKey(syncKey)
	if len(a) != keyLen || !bytes.Equal(a, b) {
		t.Fatalf("key not stable or wrong length: %x %x", a, b)
	}
	if bytes.Equal(a, syncKey) {
		t.Fatal("data key equals the sync key")
	}
	if c := testDataKey(t, 8); bytes.Equal(a, c) {
		t.Fatal("two sync keys gave one data key")
	}
	for _, n := range []int{0, 16, 31, 33} {
		if _, err := DeriveDataKey(make([]byte, n)); err == nil {
			t.Fatalf("sync key of %d bytes accepted", n)
		}
	}
}

func TestDataItemRoundTrip(t *testing.T) {
	t.Parallel()
	key := testDataKey(t, 1)
	plain := []byte(`{"sub":{"name":"机场","url":"https://sub.example.com/?token=s3cret"}}`)
	for _, kind := range []DataKind{DataLocal, DataAggregate, DataTemplate, DataContent} {
		file, err := SealDataItem(key, kind, "a1b2-c3_d4", plain)
		if err != nil {
			t.Fatal(kind, err)
		}
		if !bytes.HasPrefix(file, []byte("LFD1")) || len(file) != 4+12+len(plain)+16 {
			t.Fatalf("%s: layout: %d bytes, prefix %q", kind, len(file), file[:4])
		}
		if bytes.Contains(file, []byte("s3cret")) || bytes.Contains(file, []byte("example")) {
			t.Fatalf("%s: plaintext in the file", kind)
		}
		got, err := OpenDataItem(key, kind, "a1b2-c3_d4", file)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("%s: open = %q, %v", kind, got, err)
		}
	}
	again, _ := SealDataItem(key, DataLocal, "a1b2-c3_d4", plain)
	once, _ := SealDataItem(key, DataLocal, "a1b2-c3_d4", plain)
	if bytes.Equal(again, once) {
		t.Fatal("two seals share a nonce")
	}
	empty, err := SealDataItem(key, DataTemplate, "t1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenDataItem(key, DataTemplate, "t1", empty); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty item: %q, %v", got, err)
	}
}

func TestDataItemMovedOrDamaged(t *testing.T) {
	t.Parallel()
	key := testDataKey(t, 1)
	file, err := SealDataItem(key, DataLocal, "s1", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	flipped := bytes.Clone(file)
	flipped[len(flipped)-1] ^= 1
	badMagic := bytes.Clone(file)
	badMagic[0] = 'X'
	cases := []struct {
		name string
		key  []byte
		kind DataKind
		id   string
		file []byte
	}{
		{"other kind", key, DataAggregate, "s1", file},
		{"other id", key, DataLocal, "s2", file},
		{"other key", testDataKey(t, 2), DataLocal, "s1", file},
		{"flipped byte", key, DataLocal, "s1", flipped},
		{"bad magic", key, DataLocal, "s1", badMagic},
		{"truncated", key, DataLocal, "s1", file[:4+12+15]},
		{"empty", key, DataLocal, "s1", nil},
	}
	for _, c := range cases {
		if _, err := OpenDataItem(c.key, c.kind, c.id, c.file); !errors.Is(err, ErrDataItemDamaged) {
			t.Errorf("%s: err = %v, want ErrDataItemDamaged", c.name, err)
		}
	}
	for _, bad := range []struct {
		kind DataKind
		id   string
	}{{"rule", "s1"}, {DataLocal, ""}, {DataLocal, "../s1"}, {DataLocal, "a/b"}, {DataLocal, strings.Repeat("a", 65)}} {
		if _, err := SealDataItem(key, bad.kind, bad.id, nil); err == nil {
			t.Errorf("seal %q/%q accepted", bad.kind, bad.id)
		}
		if _, err := OpenDataItem(key, bad.kind, bad.id, file); err == nil {
			t.Errorf("open %q/%q accepted", bad.kind, bad.id)
		}
	}
	if _, err := SealDataItem(key[:16], DataLocal, "s1", nil); err == nil {
		t.Error("short key accepted")
	}
}

func TestDataItemMAC(t *testing.T) {
	t.Parallel()
	key := testDataKey(t, 1)
	m := DataItemMAC(key, DataLocal, "s1", []byte("x"))
	if !isHexSHA256(m) || m != DataItemMAC(key, DataLocal, "s1", []byte("x")) {
		t.Fatalf("mac %q not stable hex", m)
	}
	others := []string{
		DataItemMAC(key, DataAggregate, "s1", []byte("x")),
		DataItemMAC(key, DataLocal, "s2", []byte("x")),
		DataItemMAC(key, DataLocal, "s1", []byte("y")),
		DataItemMAC(testDataKey(t, 2), DataLocal, "s1", []byte("x")),
		// the separators keep id and plaintext apart
		DataItemMAC(key, DataLocal, "s", []byte("1\x00x")),
	}
	for i, o := range others {
		if o == m {
			t.Errorf("variant %d has the same mac", i)
		}
	}
}

func TestDataKeyCheck(t *testing.T) {
	t.Parallel()
	key := testDataKey(t, 1)
	c := DataKeyCheck(key)
	if len(c) != 16 || c != DataKeyCheck(key) {
		t.Fatalf("keyCheck %q", c)
	}
	m := DataManifest{KeyCheck: c}
	if err := m.CheckKey(key); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckKey(testDataKey(t, 2)); !errors.Is(err, ErrDataKeyMismatch) {
		t.Fatalf("other key: %v, want ErrDataKeyMismatch", err)
	}
	if err := (DataManifest{}).CheckKey(key); !errors.Is(err, ErrDataKeyMismatch) {
		t.Fatalf("no keyCheck: %v, want ErrDataKeyMismatch", err)
	}
}

func testManifest(t *testing.T) DataManifest {
	t.Helper()
	key := testDataKey(t, 1)
	east := time.FixedZone("UTC+8", 8*3600)
	at := time.Date(2026, 12, 14, 18, 0, 0, 0, east)
	file, _ := SealDataItem(key, DataLocal, "a1", []byte("local"))
	sum := func(b []byte) string { return DataItemMAC(key, DataContent, "x", b) } // any 64-hex value
	return DataManifest{
		Format: DataManifestFormat, V: 1, Generation: 42, KeyCheck: DataKeyCheck(key),
		Options: DataOptions{IncludeContent: true}, WrittenAt: at, Device: "mac-mini",
		Items: []DataEntry{
			{Kind: DataTemplate, ID: "t9", FileSha256: sum([]byte("f3")), MAC: sum([]byte("m3")), Size: 7, ModifiedAt: at},
			{Kind: DataLocal, ID: "b2", FileSha256: sum([]byte("f2")), MAC: sum([]byte("m2")), Size: 5, ModifiedAt: at},
			{Kind: DataAggregate, ID: "z", Deleted: true, ModifiedAt: at},
			{Kind: DataLocal, ID: "a1", FileSha256: sum(file), MAC: DataItemMAC(key, DataLocal, "a1", []byte("local")), Size: 5, ModifiedAt: at},
		},
	}
}

func TestDataManifestCanonical(t *testing.T) {
	t.Parallel()
	m := testManifest(t)
	enc := m.Encode()
	if !bytes.Equal(enc, m.Encode()) {
		t.Fatal("Encode is not stable")
	}
	shuffled := m
	shuffled.Items = []DataEntry{m.Items[2], m.Items[0], m.Items[3], m.Items[1]}
	shuffled.WrittenAt = m.WrittenAt.UTC()
	if !bytes.Equal(enc, shuffled.Encode()) {
		t.Fatalf("item order or time zone changed the form:\n%s\n%s", enc, shuffled.Encode())
	}
	if m.Items[0].Kind != DataTemplate {
		t.Fatal("Encode reordered the caller's items")
	}
	got, err := DecodeDataManifest(enc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Encode(), enc) {
		t.Fatalf("decode/encode changed the form:\n%s\n%s", enc, got.Encode())
	}
	order := []string{}
	for _, e := range got.Items {
		order = append(order, string(e.Kind)+"/"+e.ID)
	}
	if strings.Join(order, " ") != "aggregate/z local/a1 local/b2 template/t9" {
		t.Fatalf("order %v", order)
	}
	if !got.WrittenAt.Equal(m.WrittenAt) || got.WrittenAt.Location() != time.UTC || got.Generation != 42 || !got.Options.IncludeContent || got.KeyCheck != m.KeyCheck {
		t.Fatalf("decoded %+v", got)
	}
	tomb := got.Items[0]
	if !tomb.Deleted || tomb.FileSha256 != "" || tomb.MAC != "" {
		t.Fatalf("tombstone %+v", tomb)
	}
	s := string(enc)
	if strings.Contains(s, `"fileSha256": ""`) || strings.Contains(s, `"deleted": false`) || !strings.Contains(s, `"writtenAt": "2026-12-14T10:00:00Z"`) {
		t.Fatalf("form:\n%s", s)
	}
	empty := DataManifest{Format: DataManifestFormat, V: 1}.Encode()
	if !strings.Contains(string(empty), `"items": []`) {
		t.Fatalf("empty manifest: %s", empty)
	}
	if _, err := DecodeDataManifest(empty); err != nil {
		t.Fatal(err)
	}
}

func TestDataManifestRejects(t *testing.T) {
	t.Parallel()
	edit := func(f func(m *DataManifest)) []byte {
		m := testManifest(t)
		f(&m)
		return m.Encode()
	}
	if _, err := DecodeDataManifest(edit(func(m *DataManifest) { m.V = 2 })); !errors.Is(err, ErrDataForeign) {
		t.Fatalf("v=2: %v, want ErrDataForeign", err)
	}
	invalid := map[string][]byte{
		"not json":       []byte("{"),
		"other format":   edit(func(m *DataManifest) { m.Format = "lanflow-backup-enc" }),
		"no format":      []byte(`{"v":1,"items":[]}`),
		"v=0":            edit(func(m *DataManifest) { m.V = 0 }),
		"negative gen":   edit(func(m *DataManifest) { m.Generation = -1 }),
		"unknown kind":   edit(func(m *DataManifest) { m.Items[0].Kind = "rule" }),
		"empty id":       edit(func(m *DataManifest) { m.Items[0].ID = "" }),
		"path id":        edit(func(m *DataManifest) { m.Items[0].ID = "../../x" }),
		"repeated item":  edit(func(m *DataManifest) { m.Items[1] = m.Items[3] }),
		"repeated tomb":  edit(func(m *DataManifest) { m.Items[0] = m.Items[2] }),
		"negative size":  edit(func(m *DataManifest) { m.Items[0].Size = -1 }),
		"no fileSha256":  edit(func(m *DataManifest) { m.Items[0].FileSha256 = "" }),
		"bad mac":        edit(func(m *DataManifest) { m.Items[0].MAC = "zz" }),
		"items not list": []byte(`{"format":"lanflow-data","v":1,"items":{}}`),
	}
	for name, b := range invalid {
		_, err := DecodeDataManifest(b)
		if !errors.Is(err, ErrDataManifestInvalid) || errors.Is(err, ErrDataForeign) {
			t.Errorf("%s: err = %v, want ErrDataManifestInvalid", name, err)
		} else if err.Error() == ErrDataManifestInvalid.Error() {
			t.Errorf("%s: no detail in %q", name, err)
		}
	}
}

// TestDataManifestMAC: a signed manifest verifies after going through
// the file; changing any field, another key, or taking the MAC out fails.
func TestDataManifestMAC(t *testing.T) {
	t.Parallel()
	key := testDataKey(t, 1)
	m := testManifest(t)
	if err := VerifyDataManifest(m, key); !errors.Is(err, ErrDataManifestUnsigned) {
		t.Fatalf("unsigned: %v, want ErrDataManifestUnsigned", err)
	}
	SignDataManifest(&m, key)
	if !isHexSHA256(m.MAC) {
		t.Fatalf("mac %q", m.MAC)
	}
	if err := VerifyDataManifest(m, key); err != nil {
		t.Fatalf("VerifyDataManifest: %v", err)
	}
	enc := m.Encode()
	if !strings.Contains(string(enc), `"mac": "`+m.MAC+`"`) {
		t.Fatalf("mac not written:\n%s", enc)
	}
	got, err := DecodeDataManifest(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got.MAC != m.MAC || !bytes.Equal(got.Encode(), enc) {
		t.Fatalf("decode/encode changed the signed manifest:\n%s\n%s", enc, got.Encode())
	}
	if err := VerifyDataManifest(got, key); err != nil {
		t.Fatalf("VerifyDataManifest after the file: %v", err)
	}
	// signing again gives the same MAC: the MAC is not signed
	again := got
	SignDataManifest(&again, key)
	if again.MAC != m.MAC {
		t.Fatal("re-signing changed the MAC")
	}
	// item order and time zone are not part of what is signed
	shuffled := got
	shuffled.Items = []DataEntry{got.Items[3], got.Items[1], got.Items[0], got.Items[2]}
	shuffled.WrittenAt = got.WrittenAt.In(time.FixedZone("UTC-5", -5*3600))
	if err := VerifyDataManifest(shuffled, key); err != nil {
		t.Fatalf("reordered items: %v", err)
	}
	upper := got
	upper.MAC = strings.ToUpper(got.MAC)
	if err := VerifyDataManifest(upper, key); err != nil {
		t.Fatalf("upper-case MAC: %v", err)
	}

	if err := VerifyDataManifest(got, testDataKey(t, 2)); !errors.Is(err, ErrDataManifestBadMAC) {
		t.Fatalf("another key: %v, want ErrDataManifestBadMAC", err)
	}
	edits := map[string]func(m *DataManifest){
		"tombstone added": func(m *DataManifest) { m.Items[1] = DataEntry{Kind: m.Items[1].Kind, ID: m.Items[1].ID, Deleted: true} },
		"tombstone moved": func(m *DataManifest) { m.Items[0].ID = "y" },
		"item dropped":    func(m *DataManifest) { m.Items = m.Items[1:] },
		"item file hash":  func(m *DataManifest) { m.Items[2].FileSha256 = m.Items[3].FileSha256 },
		"item mac":        func(m *DataManifest) { m.Items[2].MAC = m.Items[3].MAC },
		"item size":       func(m *DataManifest) { m.Items[2].Size++ },
		"item time":       func(m *DataManifest) { m.Items[2].ModifiedAt = m.Items[2].ModifiedAt.Add(time.Second) },
		"generation down": func(m *DataManifest) { m.Generation = 41 },
		"generation up":   func(m *DataManifest) { m.Generation = 43 },
		"disabled":        func(m *DataManifest) { m.Disabled = true },
		"options":         func(m *DataManifest) { m.Options.IncludeContent = false },
		"key check":       func(m *DataManifest) { m.KeyCheck = DataKeyCheck(testDataKey(t, 2)) },
		"device":          func(m *DataManifest) { m.Device = "other" },
		"written at":      func(m *DataManifest) { m.WrittenAt = m.WrittenAt.Add(time.Hour) },
	}
	for name, f := range edits {
		d, err := DecodeDataManifest(enc)
		if err != nil {
			t.Fatal(err)
		}
		f(&d)
		if err := VerifyDataManifest(d, key); !errors.Is(err, ErrDataManifestBadMAC) {
			t.Errorf("%s: %v, want ErrDataManifestBadMAC", name, err)
		}
		back, err := DecodeDataManifest(d.Encode())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := VerifyDataManifest(back, key); !errors.Is(err, ErrDataManifestBadMAC) {
			t.Errorf("%s through the file: %v, want ErrDataManifestBadMAC", name, err)
		}
	}

	// the MAC taken out of the file
	stripped := strings.Replace(string(enc), `,
  "mac": "`+m.MAC+`"`, "", 1)
	d, err := DecodeDataManifest([]byte(stripped))
	if err != nil || d.MAC != "" {
		t.Fatalf("stripped: %v %q\n%s", err, d.MAC, stripped)
	}
	if err := VerifyDataManifest(d, key); !errors.Is(err, ErrDataManifestUnsigned) {
		t.Fatalf("mac stripped: %v, want ErrDataManifestUnsigned", err)
	}
	// a MAC that is not 64 hex digits is an invalid manifest
	for _, bad := range []string{"zz", strings.Repeat("g", 64), strings.Repeat("a", 62)} {
		b := got
		b.MAC = bad
		if _, err := DecodeDataManifest(b.Encode()); !errors.Is(err, ErrDataManifestInvalid) {
			t.Errorf("mac %q: %v, want ErrDataManifestInvalid", bad, err)
		}
		if err := VerifyDataManifest(b, key); !errors.Is(err, ErrDataManifestBadMAC) {
			t.Errorf("Verify with mac %q: %v, want ErrDataManifestBadMAC", bad, err)
		}
	}
}
