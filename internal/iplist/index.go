package iplist

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"io"
	"net/netip"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"lanflow/internal/model"
)

// Stored file:
//
//	magic
//	length and CRC-32C of the header (uint32 each)
//	header, JSON
//	body
//	CRC-32C of the body (uint32)
//
// The body is what stays in memory for lookups, byte for byte (index):
//
//	IPv4 records  address (4)  prefix length (1)  tag number (4)
//	IPv6 records  address (16) prefix length (1)  tag number (4)
//	ASNs          (4)
//	tag offsets   where each tag's text ends (4)
//	tag texts
//
// Numbers are big-endian, so records sort as bytes: by address, then from
// wide to narrow. A tag's text is the tags of an entry joined by tagSep;
// tag 0 is empty.
const (
	magic     = "LFIPL001"
	maxHeader = 64 << 10
	maxBody   = 64 << 20
	recLen4   = 4 + 1 + 4
	recLen6   = 16 + 1 + 4
	tagSep    = "\x1f"
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// header describes a stored file. The validators are in the same file as
// the data they belong to, so one can never be replaced without the other.
type header struct {
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
	Published    time.Time `json:"published,omitzero"`
	Checked      time.Time `json:"checked"` // when the publisher last confirmed this version (200 or 304)
	Copyright    string    `json:"copyright,omitempty"`
	Entries      int       `json:"entries"` // as published, repeated ones included

	V4       int `json:"v4"`
	V6       int `json:"v6"`
	ASN      int `json:"asn"`
	Tags     int `json:"tags"`
	TagBytes int `json:"tagBytes"`
}

func (h *header) bodySize() int64 {
	return int64(h.V4)*recLen4 + int64(h.V6)*recLen6 + int64(h.ASN)*4 + int64(h.Tags)*4 + int64(h.TagBytes)
}

type rec4 struct {
	addr uint32
	tag  uint32
	bits uint8
}

type rec6 struct {
	hi, lo uint64
	tag    uint32
	bits   uint8
}

// blocks is a slice in pieces: it grows without copying, which would
// briefly take twice the memory (the Apple list has 285,000 entries).
type blocks[T any] struct {
	parts   [][]T
	n       int
	compare func(a, b T) int
}

const (
	blockShift = 12
	blockLen   = 1 << blockShift
)

func (b *blocks[T]) add(v T) {
	if b.n%blockLen == 0 {
		b.parts = append(b.parts, make([]T, 0, blockLen))
	}
	last := &b.parts[len(b.parts)-1]
	*last = append(*last, v)
	b.n++
}

func (b *blocks[T]) at(i int) *T { return &b.parts[i>>blockShift][i&(blockLen-1)] }

// Len, Less and Swap implement sort.Interface.
func (b *blocks[T]) Len() int           { return b.n }
func (b *blocks[T]) Less(i, j int) bool { return b.compare(*b.at(i), *b.at(j)) < 0 }
func (b *blocks[T]) Swap(i, j int)      { x, y := b.at(i), b.at(j); *x, *y = *y, *x }

// builder collects the entries of one file.
type builder struct {
	v4      blocks[rec4]
	v6      blocks[rec6]
	asn     []uint32
	tags    map[string]uint32
	texts   []string // by tag number
	key     []byte   // scratch
	entries int

	published time.Time
	copyright string
}

func newBuilder() *builder {
	return &builder{
		v4: blocks[rec4]{compare: func(x, y rec4) int {
			return cmp.Or(cmp.Compare(x.addr, y.addr), cmp.Compare(x.bits, y.bits), cmp.Compare(x.tag, y.tag))
		}},
		v6: blocks[rec6]{compare: func(x, y rec6) int {
			return cmp.Or(cmp.Compare(x.hi, y.hi), cmp.Compare(x.lo, y.lo), cmp.Compare(x.bits, y.bits), cmp.Compare(x.tag, y.tag))
		}},
		tags:  map[string]uint32{"": 0},
		texts: []string{""},
	}
}

// add takes one entry; empty tags are left out.
func (b *builder) add(prefix string, fam family, tags ...string) error {
	p, err := netip.ParsePrefix(prefix)
	if err != nil {
		return err
	}
	if err := checkPrefix(p, fam); err != nil {
		return err
	}
	b.key = b.key[:0]
	for _, t := range tags {
		if t == "" {
			continue
		}
		if err := checkTag(t); err != nil {
			return err
		}
		if len(b.key) > 0 {
			b.key = append(b.key, tagSep...)
		}
		b.key = append(b.key, t...)
	}
	tag, ok := b.tags[string(b.key)]
	if !ok {
		text := string(b.key)
		tag = uint32(len(b.texts))
		b.tags[text] = tag
		b.texts = append(b.texts, text)
	}
	if p.Addr().Is4() {
		a := p.Addr().As4()
		b.v4.add(rec4{addr: binary.BigEndian.Uint32(a[:]), bits: uint8(p.Bits()), tag: tag})
	} else {
		a := p.Addr().As16()
		b.v6.add(rec6{hi: binary.BigEndian.Uint64(a[:8]), lo: binary.BigEndian.Uint64(a[8:]), bits: uint8(p.Bits()), tag: tag})
	}
	b.entries++
	return nil
}

func (b *builder) addASN(n uint32) {
	b.asn = append(b.asn, n)
	b.entries++
}

// finish sorts the entries and fills in the parts of h that describe them.
func (b *builder) finish(h *header) {
	sort.Sort(&b.v4)
	sort.Sort(&b.v6)
	slices.Sort(b.asn)

	h.Entries, h.Published, h.Copyright = b.entries, b.published, b.copyright
	h.V4, h.V6, h.ASN, h.Tags = b.v4.n, b.v6.n, len(b.asn), len(b.texts)
	h.TagBytes = 0
	for _, s := range b.texts {
		h.TagBytes += len(s)
	}
}

// writeBody writes the records of a finished builder.
func (b *builder) writeBody(w io.Writer) error {
	var buf [recLen6]byte
	be := binary.BigEndian
	for i := range b.v4.n {
		r := b.v4.at(i)
		be.PutUint32(buf[0:], r.addr)
		buf[4] = r.bits
		be.PutUint32(buf[5:], r.tag)
		if _, err := w.Write(buf[:recLen4]); err != nil {
			return err
		}
	}
	for i := range b.v6.n {
		r := b.v6.at(i)
		be.PutUint64(buf[0:], r.hi)
		be.PutUint64(buf[8:], r.lo)
		buf[16] = r.bits
		be.PutUint32(buf[17:], r.tag)
		if _, err := w.Write(buf[:recLen6]); err != nil {
			return err
		}
	}
	for _, n := range b.asn {
		be.PutUint32(buf[:], n)
		if _, err := w.Write(buf[:4]); err != nil {
			return err
		}
	}
	end := 0
	for _, s := range b.texts {
		end += len(s)
		be.PutUint32(buf[:], uint32(end))
		if _, err := w.Write(buf[:4]); err != nil {
			return err
		}
	}
	for _, s := range b.texts {
		if _, err := io.WriteString(w, s); err != nil {
			return err
		}
	}
	return nil
}

// writeFile writes a stored file, its body coming from body.
func writeFile(w io.Writer, h *header, body func(io.Writer) error) error {
	text, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if len(text) > maxHeader {
		return errors.New("header too large")
	}
	bw := bufio.NewWriterSize(w, 32<<10)
	head := binary.BigEndian.AppendUint32([]byte(magic), uint32(len(text)))
	head = binary.BigEndian.AppendUint32(head, crc32.Checksum(text, castagnoli))
	bw.Write(head) // a failed write is reported by Flush
	bw.Write(text)
	sum := crc32.New(castagnoli)
	if err := body(io.MultiWriter(bw, sum)); err != nil {
		return err
	}
	bw.Write(binary.BigEndian.AppendUint32(nil, sum.Sum32()))
	return bw.Flush()
}

// openFile opens a stored file, reads its header and leaves r at the body.
func openFile(path string) (f *os.File, h *header, size int64, err error) {
	f, err = os.Open(path)
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() {
		if err != nil {
			f.Close()
			f = nil
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return f, nil, 0, err
	}
	head := make([]byte, len(magic)+8)
	if _, err := io.ReadFull(f, head); err != nil {
		return f, nil, 0, err
	}
	n := binary.BigEndian.Uint32(head[len(magic):])
	if string(head[:len(magic)]) != magic || n > maxHeader {
		return f, nil, 0, errors.New("not a stored list")
	}
	text := make([]byte, n)
	if _, err := io.ReadFull(f, text); err != nil {
		return f, nil, 0, err
	}
	if crc32.Checksum(text, castagnoli) != binary.BigEndian.Uint32(head[len(magic)+4:]) {
		return f, nil, 0, errors.New("damaged header")
	}
	h = new(header)
	if err := json.Unmarshal(text, h); err != nil {
		return f, nil, 0, err
	}
	if min(h.V4, h.V6, h.ASN, h.Tags, h.TagBytes) < 0 || h.bodySize() > maxBody ||
		st.Size() != int64(len(head))+int64(n)+h.bodySize()+4 {
		return f, nil, 0, errors.New("size does not match the header")
	}
	return f, h, st.Size(), nil
}

// copyBody copies the body of an opened file and checks it.
func copyBody(w io.Writer, f io.Reader, h *header) error {
	sum := crc32.New(castagnoli)
	if _, err := io.CopyN(io.MultiWriter(w, sum), f, h.bodySize()); err != nil {
		return err
	}
	var want [4]byte
	if _, err := io.ReadFull(f, want[:]); err != nil {
		return err
	}
	if sum.Sum32() != binary.BigEndian.Uint32(want[:]) {
		return errors.New("damaged data")
	}
	return nil
}

// fixedBuf is a bytes.Buffer that never grows: the index keeps exactly
// what it needs.
type fixedBuf struct{ b []byte }

func (f *fixedBuf) Write(p []byte) (int, error) {
	if len(p) > cap(f.b)-len(f.b) {
		return 0, io.ErrShortBuffer
	}
	f.b = append(f.b, p...)
	return len(p), nil
}

// readFile loads a stored file.
func readFile(path string) (h *header, ix *index, size int64, err error) {
	f, h, size, err := openFile(path)
	if err != nil {
		return nil, nil, 0, err
	}
	defer f.Close()
	buf := fixedBuf{make([]byte, 0, h.bodySize())}
	if err := copyBody(&buf, f, h); err != nil {
		return nil, nil, 0, err
	}
	return h, newIndex(h, buf.b), size, nil
}

// index answers lookups from the body of a stored file. It is immutable.
type index struct {
	v4, v6 table
	asn    []byte
	ends   []byte
	texts  []byte
}

// table is the sorted records of one address family.
type table struct {
	recs   []byte
	recLen int
	bits   []int // the prefix lengths present, narrowest block first
}

func newIndex(h *header, body []byte) *index {
	cut := func(n int) []byte {
		part := body[:n:n]
		body = body[n:]
		return part
	}
	ix := &index{v4: newTable(cut(h.V4*recLen4), recLen4), v6: newTable(cut(h.V6*recLen6), recLen6)}
	ix.asn = cut(h.ASN * 4)
	ix.ends = cut(h.Tags * 4)
	ix.texts = body
	return ix
}

func newTable(recs []byte, recLen int) table {
	t := table{recs: recs, recLen: recLen}
	var have [129]bool
	for i := recLen - 5; i < len(recs); i += recLen {
		have[min(recs[i], 128)] = true
	}
	for b := 128; b >= 0; b-- {
		if have[b] {
			t.bits = append(t.bits, b)
		}
	}
	return t
}

// find appends a hit for every block that contains a, the narrowest first;
// blocks listed several times give one hit with all their tags. There are
// few different prefix lengths, so it searches once for each.
func (ix *index) find(id string, a netip.Addr, hits []model.ListHit) []model.ListHit {
	t := &ix.v6
	if a.Is4() {
		t = &ix.v4
	}
	n := len(t.recs) / t.recLen
	keyLen := t.recLen - 4
	for _, bits := range t.bits {
		p, err := a.Prefix(bits)
		if err != nil {
			continue
		}
		key := append(p.Addr().AsSlice(), byte(bits))
		i := sort.Search(n, func(i int) bool {
			return bytes.Compare(t.recs[i*t.recLen:][:keyLen], key) >= 0
		})
		var tags []string
		found := false
		for ; i < n; i++ {
			rec := t.recs[i*t.recLen:][:t.recLen]
			if !bytes.Equal(rec[:keyLen], key) {
				break
			}
			found = true
			for _, tag := range ix.tag(binary.BigEndian.Uint32(rec[keyLen:])) {
				if !slices.Contains(tags, tag) {
					tags = append(tags, tag)
				}
			}
		}
		if found {
			hits = append(hits, model.ListHit{List: id, Prefix: p.String(), Tags: tags})
		}
	}
	return hits
}

// tag returns the tags with number n.
func (ix *index) tag(n uint32) []string {
	at := func(n uint32) uint32 { return binary.BigEndian.Uint32(ix.ends[n*4:]) }
	if n == 0 || int(n) >= len(ix.ends)/4 {
		return nil
	}
	return strings.Split(string(ix.texts[at(n-1):at(n)]), tagSep)
}

func (ix *index) hasASN(asn uint32) bool {
	n := len(ix.asn) / 4
	at := func(i int) uint32 { return binary.BigEndian.Uint32(ix.asn[i*4:]) }
	i := sort.Search(n, func(i int) bool { return at(i) >= asn })
	return i < n && at(i) == asn
}
