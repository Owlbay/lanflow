package syncfile

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"hash/crc32"
	"testing"
)

type zipEntry struct {
	name string
	data []byte
}

// zipOf builds a zip as a hostile pack could: any names, repeated ones.
func zipOf(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const testPackIndex = `{"format":"lanflow-pack","v":1,"items":[{"kind":"local","id":"s1"}]}`

func validPackEntries() []zipEntry {
	return []zipEntry{
		{"pack.json", []byte(testPackIndex)},
		{"lanflow.yaml", []byte("format: 1\n")},
		{"data/local-s1.json", []byte(`{"sub":{}}`)},
	}
}

func TestLanflowPackRoundTrip(t *testing.T) {
	t.Parallel()
	yaml := []byte("format: 1\nsubscriptions: []\n")
	items := []PackItem{
		{Kind: DataTemplate, ID: "t1", Plain: []byte(`{"id":"t1","name":"模板"}`)},
		{Kind: DataLocal, ID: "a-1_b", Plain: []byte(`{"sub":{"name":"本地"},"content":"cHJveGllczogW10K"}`)},
		{Kind: DataContent, ID: "s9", Plain: []byte("proxies: []\n")},
		{Kind: DataAggregate, ID: "g1", Plain: nil},
	}
	pack, err := PackLanflow(yaml, items)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := PackLanflow(yaml, []PackItem{items[2], items[0], items[3], items[1]}); !bytes.Equal(pack, again) {
		t.Fatal("pack bytes depend on the item order")
	}
	if items[0].Kind != DataTemplate {
		t.Fatal("PackLanflow reordered the caller's items")
	}
	zr, err := zip.NewReader(bytes.NewReader(pack), int64(len(pack)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	want := []string{"pack.json", "lanflow.yaml", "data/aggregate-g1.json", "data/content-s9.json", "data/local-a-1_b.json", "data/template-t1.json"}
	if len(names) != len(want) {
		t.Fatalf("names %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names %v, want %v", names, want)
		}
	}

	gotYAML, got, err := UnpackLanflow(pack)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotYAML, yaml) || len(got) != len(items) {
		t.Fatalf("yaml %q, %d items", gotYAML, len(got))
	}
	byKey := map[string][]byte{}
	for _, it := range got {
		if it.Plain == nil {
			t.Fatalf("%s/%s: nil plaintext", it.Kind, it.ID)
		}
		byKey[string(it.Kind)+"/"+it.ID] = it.Plain
	}
	for _, it := range items {
		if p, ok := byKey[string(it.Kind)+"/"+it.ID]; !ok || !bytes.Equal(p, it.Plain) {
			t.Fatalf("%s/%s: %q", it.Kind, it.ID, p)
		}
	}

	if _, _, err := UnpackLanflow(zipOf(t, validPackEntries()...)); err != nil {
		t.Fatalf("hand-made pack: %v", err)
	}
	if _, err := PackLanflow(nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLanflowPackRejectsBadItems(t *testing.T) {
	t.Parallel()
	for _, items := range [][]PackItem{
		{{Kind: "rule", ID: "x"}},
		{{Kind: DataLocal, ID: "../x"}},
		{{Kind: DataLocal, ID: ""}},
		{{Kind: DataLocal, ID: "s1"}, {Kind: DataLocal, ID: "s1"}},
	} {
		if _, err := PackLanflow(nil, items); err == nil {
			t.Errorf("%+v accepted", items)
		}
	}
}

func TestLanflowPackRejectsZipSlip(t *testing.T) {
	t.Parallel()
	with := func(extra ...zipEntry) []byte { return zipOf(t, append(validPackEntries(), extra...)...) }
	cases := map[string][]byte{
		"parent":           with(zipEntry{"../evil.json", nil}),
		"absolute":         with(zipEntry{"/etc/evil", nil}),
		"nested parent":    with(zipEntry{"data/../../evil.json", nil}),
		"parent in id":     with(zipEntry{"data/local-../evil.json", nil}),
		"backslash":        with(zipEntry{`data\..\evil.json`, nil}),
		"subdirectory":     with(zipEntry{"data/x/local-s2.json", nil}),
		"unknown file":     with(zipEntry{"run.sh", []byte("#!/bin/sh")}),
		"directory":        with(zipEntry{"data/", nil}),
		"unknown kind":     with(zipEntry{"data/rule-s2.json", nil}),
		"repeated name":    with(zipEntry{"data/local-s1.json", []byte("{}")}),
		"repeated yaml":    with(zipEntry{"lanflow.yaml", nil}),
		"not listed":       with(zipEntry{"data/local-s2.json", nil}),
		"listed, missing":  zipOf(t, validPackEntries()[:2]...),
		"no pack.json":     zipOf(t, validPackEntries()[1:]...),
		"no lanflow.yaml":  zipOf(t, validPackEntries()[0], validPackEntries()[2]),
		"other format":     zipOf(t, zipEntry{"pack.json", []byte(`{"format":"x","v":1,"items":[{"kind":"local","id":"s1"}]}`)}, validPackEntries()[1], validPackEntries()[2]),
		"listed twice":     zipOf(t, zipEntry{"pack.json", []byte(`{"format":"lanflow-pack","v":1,"items":[{"kind":"local","id":"s1"},{"kind":"local","id":"s1"}]}`)}, validPackEntries()[1], validPackEntries()[2]),
		"not a zip":        []byte("format: 1\n"),
		"empty":            nil,
		"bad pack.json":    zipOf(t, zipEntry{"pack.json", []byte("{")}, validPackEntries()[1], validPackEntries()[2]),
		"pack.json v=0":    zipOf(t, zipEntry{"pack.json", []byte(`{"format":"lanflow-pack","v":0,"items":[{"kind":"local","id":"s1"}]}`)}, validPackEntries()[1], validPackEntries()[2]),
		"item list absent": zipOf(t, zipEntry{"pack.json", []byte(`{"format":"lanflow-pack","v":1}`)}, validPackEntries()[1], validPackEntries()[2]),
	}
	for name, b := range cases {
		if _, _, err := UnpackLanflow(b); !errors.Is(err, ErrLanflowPackInvalid) {
			t.Errorf("%s: err = %v, want ErrLanflowPackInvalid", name, err)
		}
	}
	newer := zipOf(t, zipEntry{"pack.json", []byte(`{"format":"lanflow-pack","v":2,"items":[{"kind":"local","id":"s1"}]}`)}, validPackEntries()[1], validPackEntries()[2])
	if _, _, err := UnpackLanflow(newer); !errors.Is(err, ErrDataForeign) {
		t.Errorf("v=2: err = %v, want ErrDataForeign", err)
	}
}

// rawDeflate is a zip entry whose header claims claimed bytes but whose
// stream inflates to n zero bytes: a bomb that lies about its size.
func rawDeflate(t *testing.T, zw *zip.Writer, name string, n int, claimed uint64) {
	t.Helper()
	var comp bytes.Buffer
	fw, _ := flate.NewWriter(&comp, flate.BestSpeed)
	if _, err := fw.Write(make([]byte, n)); err != nil {
		t.Fatal(err)
	}
	fw.Close()
	w, err := zw.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Deflate, CRC32: crc32.ChecksumIEEE(make([]byte, n)),
		CompressedSize64: uint64(comp.Len()), UncompressedSize64: claimed})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(comp.Bytes()); err != nil {
		t.Fatal(err)
	}
}

func TestLanflowPackLimits(t *testing.T) {
	big := make([]byte, MaxDataItemSize+1)
	if _, err := PackLanflow(nil, []PackItem{{Kind: DataContent, ID: "s1", Plain: big}}); !errors.Is(err, ErrDataItemTooLarge) {
		t.Fatalf("pack item over 20 MiB: %v", err)
	}
	if _, err := PackLanflow(big, nil); !errors.Is(err, ErrDataItemTooLarge) {
		t.Fatalf("pack yaml over 20 MiB: %v", err)
	}
	if _, err := PackLanflow(nil, []PackItem{{Kind: DataContent, ID: "s1", Plain: big[:MaxDataItemSize]}}); err != nil {
		t.Fatalf("pack item of exactly 20 MiB: %v", err)
	}
	// 11 items of 19 MiB: each under the item limit, 209 MiB in all
	part := big[:19<<20]
	var many []PackItem
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
		many = append(many, PackItem{Kind: DataContent, ID: id, Plain: part})
	}
	if _, err := PackLanflow(nil, many); !errors.Is(err, ErrDataTooLarge) {
		t.Fatalf("pack of 209 MiB: %v", err)
	}

	unpack := func(build func(zw *zip.Writer)) error {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		build(zw)
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		_, _, err := UnpackLanflow(buf.Bytes())
		return err
	}
	// honest header over the limit
	if err := unpack(func(zw *zip.Writer) {
		rawDeflate(t, zw, "data/content-s1.json", 1, MaxDataItemSize+1)
	}); !errors.Is(err, ErrDataItemTooLarge) {
		t.Fatalf("header over 20 MiB: %v", err)
	}
	// 11 × 19 MiB: each under the item limit, 209 MiB in all
	if err := unpack(func(zw *zip.Writer) {
		for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"} {
			rawDeflate(t, zw, "data/content-"+id+".json", 19<<20, 19<<20)
		}
	}); !errors.Is(err, ErrDataTooLarge) {
		t.Fatalf("209 MiB in all: %v", err)
	}
	// a header that understates the size: the stream inflates past 20 MiB,
	// and past what the header says; it is refused, not read to the end
	if err := unpack(func(zw *zip.Writer) {
		rawDeflate(t, zw, "data/content-s1.json", MaxDataItemSize+1, 10)
	}); !errors.Is(err, ErrLanflowPackInvalid) && !errors.Is(err, ErrDataItemTooLarge) {
		t.Fatalf("lying header: %v", err)
	}
}
