package iplist

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
)

// The samples are made up in the publishers' formats; the filler blocks
// only bring them over the minimum number of entries.

var allIDs = IDs(GroupNetwork, GroupRelay, GroupDROP)

// v4 is the i-th filler /24, from 60.0.0.0 on.
func v4(i int) string { return fmt.Sprintf("%d.%d.%d.0/24", 60+i>>16, i>>8&255, i&255) }

func torSample(n int) string {
	var b strings.Builder
	b.WriteString("185.220.101.7\n")
	for i := 1; i < n; i++ {
		b.WriteString(strings.TrimSuffix(v4(i), "/24") + "\n")
	}
	return b.String()
}

func awsSample(n int, at int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"syncToken": "%d", "createDate": "2026-12-23-03-07-05", "prefixes": [`, at)
	b.WriteString(`
  {"ip_prefix": "3.0.0.0/15", "region": "ap-southeast-1", "service": "AMAZON", "network_border_group": "ap-southeast-1"},
  {"ip_prefix": "3.1.0.0/16", "region": "ap-southeast-1", "service": "AMAZON", "network_border_group": "ap-southeast-1"},
  {"ip_prefix": "3.1.0.0/16", "region": "ap-southeast-1", "service": "EC2", "network_border_group": "ap-southeast-1"}`)
	for i := 4; i < n; i++ {
		fmt.Fprintf(&b, `, {"ip_prefix": %q, "region": "us-east-1", "service": "EC2"}`, v4(i))
	}
	b.WriteString(`], "ipv6_prefixes": [{"ipv6_prefix": "2600:1f14::/35", "region": "us-west-2", "service": "EC2", "network_border_group": "us-west-2"}]}`)
	return b.String()
}

func googleSample(n int) string {
	var b strings.Builder
	b.WriteString(`{"syncToken": "1797991458575", "creationTime": "2026-12-22T18:04:18.575193", "prefixes": [
  {"ipv4Prefix": "34.1.208.0/20", "service": "Google Cloud", "scope": "africa-south1"},
  {"ipv6Prefix": "2600:1900:4280::/44", "service": "Google Cloud", "scope": "us-west8"}`)
	for i := 2; i < n; i++ {
		fmt.Fprintf(&b, `, {"ipv4Prefix": %q, "service": "Google Cloud", "scope": "us-west8"}`, v4(i))
	}
	return b.String() + "]}"
}

// oracleSample has no IPv6 blocks.
func oracleSample(n int) string {
	var b strings.Builder
	b.WriteString(`{"last_updated_timestamp": "2026-11-26T11:11:43.865595", "regions": [
  {"region": "mx-monterrey-1", "cidrs": [{"cidr": "40.233.0.0/19", "tags": ["OCI", "OSN"]}], "ipv6_cidrs": []},
  {"region": "us-ashburn-1", "cidrs": [`)
	for i := 1; i < n; i++ {
		if i > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"cidr": %q, "tags": ["OCI"]}`, v4(i))
	}
	return b.String() + "]}]}"
}

const (
	cf4Sample = "173.245.48.0/20\n103.21.244.0/22\n103.22.200.0/22\n103.31.4.0/22\n141.101.64.0/18\n108.162.192.0/18\n190.93.240.0/20\n104.16.0.0/13"
	cf6Sample = "2400:cb00::/32\n2606:4700::/32\n2803:f800::/32\n"
)

func appleSample(n int) string {
	var b strings.Builder
	b.WriteString("172.224.226.0/27,GB,GB-EN,London,\n2606:54c0:4950::/45,MX,,Mulegé,\n")
	for i := 2; i < n; i++ {
		fmt.Fprintf(&b, "2a02:26f7:%x:%x::/64,US,US-CA,City %d,\n", i>>8, i&255, i%50)
	}
	return b.String()
}

const dropAt = 1798005404

func dropMeta(at int64, records int) string {
	return fmt.Sprintf(`{"type":"metadata","timestamp":%d,"size":1,"records":%d,"copyright":"(c) Test Project","terms":"https://example.com/"}`+"\n", at, records)
}

func drop4Sample(n int, at int64) string {
	var b strings.Builder
	b.WriteString(`{"cidr":"45.8.0.0/14","sblid":"SBL1","rir":"ripencc"}
{"cidr":"45.9.0.0/16","sblid":"SBL2","rir":"ripencc"}
{"cidr":"45.9.0.0/16","sblid":"SBL3","rir":"ripencc"}
`)
	for i := 3; i < n; i++ {
		fmt.Fprintf(&b, `{"cidr":%q,"sblid":"SBL9%05d","rir":"apnic"}`+"\n", v4(i), i)
	}
	return b.String() + dropMeta(at, n)
}

func drop6Sample(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `{"cidr":"2a14:c380:%x::/48","sblid":"SBL7%05d","rir":"ripencc"}`+"\n", i, i)
	}
	return b.String() + dropMeta(dropAt, n)
}

func asnSample(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `{"asn":%d,"rir":"arin","domain":"example.com","cc":"US","asname":"EXAMPLE"}`+"\n", 400000+i)
	}
	return b.String() + dropMeta(dropAt, n)
}

// answer is what the test publisher says for one file.
type answer struct {
	status int // 0 = 200
	body   string
	header http.Header // added to the answer
	cut    int         // announce this many bytes more than are sent
	wait   chan struct{}
}

// publisher is a local server with every file, and the store asking it.
type publisher struct {
	*testing.T
	srv *httptest.Server
	dir string
	s   *Store

	mu    sync.Mutex
	clock time.Time
	files map[string]answer
	asked map[string][]http.Header // by file
}

// clear removes every list, as 清理缓存 does.
func (p *publisher) clear() error {
	return p.s.Remove(IDs(GroupNetwork, GroupRelay, GroupDROP))
}

func tag(etag string) http.Header { return http.Header{"Etag": {etag}} }

func newPublisher(t *testing.T) *publisher {
	p := &publisher{T: t, dir: filepath.Join(t.TempDir(), "ipintel"),
		clock: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC),
		asked: map[string][]http.Header{},
	}
	p.files = map[string]answer{
		"tor":           {body: torSample(400), header: http.Header{"Last-Modified": {"Wed, 23 Dec 2026 05:51:20 GMT"}}},
		"aws":           {body: awsSample(8100, 1797995225), header: tag(`"aws-1"`)},
		"google":        {body: googleSample(600)},
		"oracle":        {body: oracleSample(600), header: tag(`"oracle-1"`)},
		"cloudflare-v4": {body: cf4Sample},
		"cloudflare-v6": {body: cf6Sample},
		"apple":         {body: "", header: tag(`"apple-1"`)}, // set by the tests that need it
		"drop-v4":       {body: drop4Sample(600, dropAt), header: tag(`"drop4-1"`)},
		"drop-v6":       {body: drop6Sample(30)},
		"drop-asn":      {body: asnSample(120)},
	}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(p.serve))
	p.srv.Config.ErrorLog = nil
	t.Cleanup(p.srv.Close)
	p.s = p.open()
	return p
}

// open is a store as after a restart.
func (p *publisher) open() *Store {
	names := map[string]string{}
	for _, l := range newLists() {
		for _, part := range l.parts {
			names[part.url] = part.name
		}
	}
	return New(Options{Dir: p.dir, Now: p.now, URL: func(u string) string { return p.srv.URL + "/" + names[u] }})
}

func (p *publisher) serve(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path[1:]
	p.mu.Lock()
	a, ok := p.files[name]
	p.asked[name] = append(p.asked[name], r.Header.Clone())
	p.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	if a.wait != nil {
		select {
		case <-a.wait:
		case <-r.Context().Done():
			hangUp()
		}
	}
	for k, v := range a.header {
		w.Header()[k] = v
	}
	if a.status != 0 {
		w.WriteHeader(a.status)
		return
	}
	etag, mod := a.header.Get("ETag"), a.header.Get("Last-Modified")
	if etag != "" && r.Header.Get("If-None-Match") == etag || etag == "" && mod != "" && r.Header.Get("If-Modified-Since") == mod {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(a.body)+a.cut))
	w.Write([]byte(a.body))
}

// hangUp ends a handler whose client gave up without an answer. Returning
// would send an empty one, or end the body properly, and a client still
// closing the connection can take it for what the publisher said.
func hangUp() { panic(http.ErrAbortHandler) }

func (p *publisher) now() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.clock
}

func (p *publisher) pass(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clock = p.clock.Add(d)
}

func (p *publisher) set(name string, a answer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files[name] = a
}

func (p *publisher) requests(name string) []http.Header {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked[name])
}

func (p *publisher) clients() []*http.Client { return []*http.Client{p.srv.Client()} }

func (p *publisher) update(want string, ids ...string) {
	p.Helper()
	res := p.s.Update(p.Context(), p.clients(), ids)
	for _, id := range ids {
		if res[id] != want {
			p.Fatalf("update %s: %q, want %q", id, res[id], want)
		}
	}
}

func (p *publisher) status(id string) model.ProbeList {
	p.Helper()
	for _, st := range p.s.Status() {
		if st.ID == id {
			return st
		}
	}
	p.Fatalf("no list %s", id)
	return model.ProbeList{}
}

// lookup compares ip with ids and checks the outcome; a hit is written as
// "list prefix tag,tag".
func (p *publisher) lookup(ip string, ids []string, wantChecked []string, wantHits ...string) {
	p.Helper()
	hits, checked := p.s.Lookup(netip.MustParseAddr(ip), ids)
	var got []string
	for _, h := range hits {
		got = append(got, strings.TrimSpace(h.List+" "+h.Prefix+" "+strings.Join(h.Tags, ",")))
	}
	if !slices.Equal(got, wantHits) || !slices.Equal(checked, wantChecked) {
		p.Fatalf("lookup %s:\n hits    %q\n want    %q\n checked %q\n want    %q", ip, got, wantHits, checked, wantChecked)
	}
}

func TestListUpdate(t *testing.T) {
	p := newPublisher(t)
	p.set("apple", answer{body: appleSample(100001)})
	if due := p.s.Due(allIDs); !slices.Equal(due, allIDs) {
		t.Fatalf("due before the first download: %q", due)
	}
	p.update(model.SourceOK, allIDs...)

	want := map[string]model.ProbeList{
		Tor:        {Group: GroupNetwork, IPv4: 400, Entries: 400, PublishedAt: time.Date(2026, 12, 23, 5, 51, 20, 0, time.UTC)},
		AWS:        {Group: GroupNetwork, IPv4: 8099, IPv6: 1, Entries: 8100, PublishedAt: time.Unix(1797995225, 0).UTC()},
		Google:     {Group: GroupNetwork, IPv4: 599, IPv6: 1, Entries: 600, PublishedAt: time.UnixMilli(1797991458575).UTC()},
		Oracle:     {Group: GroupNetwork, IPv4: 600, Entries: 600, PublishedAt: time.Date(2026, 11, 26, 11, 11, 43, 865595000, time.UTC)},
		Cloudflare: {Group: GroupNetwork, IPv4: 8, IPv6: 3, Entries: 11},
		DROP:       {Group: GroupDROP, IPv4: 600, IPv6: 30, Entries: 750, PublishedAt: time.Unix(dropAt, 0).UTC(), Copyright: "(c) Test Project"},
		Apple:      {Group: GroupRelay, IPv4: 1, IPv6: 100000, Entries: 100001},
	}
	for restart := range 2 { // the second round reads the files
		if restart == 1 {
			p.s = p.open()
		}
		for id, w := range want {
			got := p.status(id)
			w.ID, w.UpdatedAt, w.Size = id, p.now(), got.Size
			if !reflect.DeepEqual(got, w) || got.Size == 0 {
				t.Errorf("status of %s:\n got  %+v\n want %+v", id, got, w)
			}
		}
	}

	entries, err := os.ReadDir(p.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if fi, _ := e.Info(); !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
			t.Errorf("%s has mode %v", e.Name(), fi.Mode())
		}
	}
	if len(entries) != 10 {
		t.Errorf("%d files, want one for each source: %v", len(entries), entries)
	}
}

func TestListUpdateNotModified(t *testing.T) {
	p := newPublisher(t)
	p.update(model.SourceOK, Tor, AWS)
	p.pass(8 * 24 * time.Hour)
	if st := p.status(AWS); !st.Expired {
		t.Fatal("not expired after 8 days")
	}
	p.update(model.SourceOK, Tor, AWS)
	if got := p.requests("aws")[1].Get("If-None-Match"); got != `"aws-1"` {
		t.Errorf("If-None-Match = %q", got)
	}
	if got := p.requests("tor")[1].Get("If-Modified-Since"); got != "Wed, 23 Dec 2026 05:51:20 GMT" {
		t.Errorf("If-Modified-Since = %q", got)
	}
	for range 2 {
		if st := p.status(AWS); st.Expired || !st.UpdatedAt.Equal(p.now()) || st.Entries != 8100 {
			t.Errorf("a confirmed list: %+v", st)
		}
		p.lookup("3.4.0.1", []string{AWS}, []string{AWS})
		p.lookup("3.1.2.3", []string{AWS}, []string{AWS},
			"aws 3.1.0.0/16 AMAZON,ap-southeast-1,EC2", "aws 3.0.0.0/15 AMAZON,ap-southeast-1")
		p.s = p.open() // the confirmation was stored
	}
	if _, err := os.Stat(filepath.Join(p.dir, "aws.prev.bin")); err == nil {
		t.Error("a confirmation replaced the previous version")
	}
	// A 304 nobody asked for is no list.
	p.set("google", answer{status: http.StatusNotModified})
	p.update(model.SourceFailed, Google)
}

func TestListUpdateRejected(t *testing.T) {
	const html = "<!DOCTYPE html>\n<html><body>Sign in to the network</body></html>\n"
	later := func(body string) answer { return answer{body: body, header: tag(`"bad"`)} }
	sum := md5.Sum([]byte("something else"))
	wrongSum := later(awsSample(8100, 1797995226))
	wrongSum.header["X-Amz-Meta-Content-Md5"] = []string{base64.StdEncoding.EncodeToString(sum[:])}
	cut := later(awsSample(8100, 1797995226))
	cut.cut = 1000
	older := later(torSample(400))
	older.header.Set("Last-Modified", "Wed, 23 Dec 2026 05:51:19 GMT")

	for _, tc := range []struct {
		name, file, list string
		a                answer
		want             string
	}{
		{"broken off", "aws", AWS, cut, model.SourceFailed},
		{"truncated JSON", "aws", AWS, later(awsSample(8100, 1797995226)[:590000]), model.SourceInvalid},
		{"truncated lines", "drop-v4", DROP, later(strings.Join(strings.SplitAfter(drop4Sample(600, dropAt+1), "\n")[:550], "")), model.SourceInvalid},
		{"HTML for JSON", "aws", AWS, later(html), model.SourceInvalid},
		{"HTML for lines", "tor", Tor, later(html), model.SourceInvalid},
		{"HTML for DROP", "drop-v4", DROP, later(html), model.SourceInvalid},
		{"empty JSON", "aws", AWS, later(""), model.SourceInvalid},
		{"empty lines", "tor", Tor, later(""), model.SourceInvalid},
		{"empty DROP", "drop-asn", DROP, later(""), model.SourceInvalid},
		{"too few", "tor", Tor, later(torSample(299)), model.SourceInvalid},
		{"half gone", "drop-v4", DROP, later(drop4Sample(550, dropAt+1)), model.SourceInvalid},
		{"IPv6 in an IPv4 list", "cloudflare-v4", Cloudflare, later(cf4Sample + "\n2400:cb00::/32"), model.SourceInvalid},
		{"IPv4 in an IPv6 list", "cloudflare-v6", Cloudflare, later(cf6Sample + "104.24.0.0/14"), model.SourceInvalid},
		{"IPv6 in an IPv4 field", "aws", AWS, later(strings.Replace(awsSample(8100, 1797995226), "3.0.0.0/15", "2600:1f14::/35", 1)), model.SourceInvalid},
		{"mapped address", "cloudflare-v6", Cloudflare, later(cf6Sample + "::ffff:104.24.0.0/110"), model.SourceInvalid},
		{"private block", "cloudflare-v4", Cloudflare, later(cf4Sample + "\n192.168.1.0/24"), model.SourceInvalid},
		{"block around a private one", "cloudflare-v4", Cloudflare, later(cf4Sample + "\n192.0.0.0/9"), model.SourceInvalid},
		{"documentation block", "cloudflare-v6", Cloudflare, later(cf6Sample + "2001:db8::/48"), model.SourceInvalid},
		{"local IPv6 block", "cloudflare-v6", Cloudflare, later(cf6Sample + "fd00::/16"), model.SourceInvalid},
		{"IPv4 too wide", "cloudflare-v4", Cloudflare, later(cf4Sample + "\n64.0.0.0/7"), model.SourceInvalid},
		{"IPv6 too wide", "cloudflare-v6", Cloudflare, later(cf6Sample + "2400::/15"), model.SourceInvalid},
		{"host bits", "cloudflare-v4", Cloudflare, later(cf4Sample + "\n104.24.0.1/14"), model.SourceInvalid},
		{"published earlier", "aws", AWS, later(awsSample(8100, 1797995224)), model.SourceInvalid},
		{"modified earlier", "tor", Tor, older, model.SourceInvalid},
		{"wrong checksum", "aws", AWS, wrongSum, model.SourceInvalid},
		{"data after the document", "aws", AWS, later(awsSample(8100, 1797995226) + "{}"), model.SourceInvalid},
		{"missing field", "google", Google, later(`{"syncToken": "1797991458576"}`), model.SourceInvalid},
		{"too large", "tor", Tor, later(torSample(400) + strings.Repeat("\n", 1<<20)), model.SourceInvalid},
		{"wrong record count", "drop-v4", DROP, later(strings.Replace(drop4Sample(600, dropAt+1), `"records":600`, `"records":601`, 1)), model.SourceInvalid},
		{"no metadata", "drop-v6", DROP, later(strings.Join(strings.SplitAfter(drop6Sample(30), "\n")[:30], "")), model.SourceInvalid},
		{"metadata not last", "drop-v6", DROP, later(dropMeta(dropAt, 30) + drop6Sample(30)), model.SourceInvalid},
		{"no AS number", "drop-asn", DROP, later(`{"cidr":"45.8.0.0/14"}` + "\n" + asnSample(120)), model.SourceInvalid},
		{"429", "aws", AWS, answer{status: 429}, model.SourceLimited},
		{"401", "aws", AWS, answer{status: 401}, model.SourceRefused},
		{"403", "aws", AWS, answer{status: 403}, model.SourceRefused},
		{"404", "aws", AWS, answer{status: 404}, model.SourceFailed},
		{"503", "aws", AWS, answer{status: 503}, model.SourceFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newPublisher(t)
			if tc.name == "half gone" {
				p.set("drop-v4", answer{body: drop4Sample(1100, dropAt)})
			}
			p.update(model.SourceOK, Tor, AWS, Google, Cloudflare, DROP)
			before := p.status(tc.list)
			good := p.files[tc.file]
			p.pass(time.Hour)
			p.set(tc.file, tc.a)
			p.update(tc.want, tc.list)

			st := p.status(tc.list)
			if st.Error != tc.want || st.Updating {
				t.Errorf("status = %+v", st)
			}
			st.Error = ""
			if tc.list == Cloudflare || tc.list == DROP {
				st.UpdatedAt = before.UpdatedAt // the other files were confirmed
			}
			if st != before {
				t.Errorf("the list changed:\n got  %+v\n want %+v", st, before)
			}
			for range 2 {
				p.lookup("185.220.101.7", []string{Tor}, []string{Tor}, "tor 185.220.101.7/32")
				p.lookup("3.0.2.3", []string{AWS}, []string{AWS}, "aws 3.0.0.0/15 AMAZON,ap-southeast-1")
				p.lookup("104.17.0.1", []string{Cloudflare}, []string{Cloudflare}, "cloudflare 104.16.0.0/13")
				p.lookup("2606:4700::1111", []string{Cloudflare}, []string{Cloudflare}, "cloudflare 2606:4700::/32")
				p.lookup("45.8.0.1", []string{DROP}, []string{DROP}, "drop 45.8.0.0/14 SBL1")
				if hit, checked := p.s.LookupASN("AS400001"); hit == nil || !checked {
					t.Error("the AS list is gone")
				}
				p.s = p.open()
			}

			// The rejected answer's ETag was not taken over, and a good
			// one clears the error.
			p.set(tc.file, good)
			p.update(model.SourceOK, tc.list)
			reqs := p.requests(tc.file)
			if got := reqs[len(reqs)-1].Get("If-None-Match"); got != good.header.Get("ETag") {
				t.Errorf("If-None-Match = %q after a rejected answer", got)
			}
			if st := p.status(tc.list); st.Error != "" {
				t.Errorf("error %q after a good update", st.Error)
			}
		})
	}
}

func TestListUpdateDamagedFile(t *testing.T) {
	p := newPublisher(t)
	p.update(model.SourceOK, DROP)
	p.pass(time.Hour)
	next := answer{body: strings.Replace(drop4Sample(700, dropAt+1), "45.8.0.0/14", "46.8.0.0/14", 1), header: tag(`"drop4-2"`)}
	p.set("drop-v4", next)
	p.update(model.SourceOK, DROP)
	p.lookup("46.8.0.1", []string{DROP}, []string{DROP}, "drop 46.8.0.0/14 SBL1")

	cur, prev := filepath.Join(p.dir, "drop-v4.bin"), filepath.Join(p.dir, "drop-v4.prev.bin")
	good, err := os.ReadFile(cur)
	if err != nil {
		t.Fatal(err)
	}
	flip := bytes.Clone(good)
	flip[len(flip)/2] ^= 1
	head := bytes.Clone(good)
	head[len(magic)+20] ^= 1
	for name, data := range map[string][]byte{"flipped bit": flip, "header": head, "short": good[:len(good)-7], "empty": {}, "missing": nil} {
		t.Run(name, func(t *testing.T) {
			p.T = t
			if data == nil {
				os.Remove(cur)
			} else if err := os.WriteFile(cur, data, 0o600); err != nil {
				t.Fatal(err)
			}
			p.s = p.open()
			p.lookup("45.8.0.1", []string{DROP}, []string{DROP}, "drop 45.8.0.0/14 SBL1")
			p.lookup("46.8.0.1", []string{DROP}, []string{DROP})
		})
	}
	p.T = t

	// With the damaged file in place an update asks with the validators of
	// the version in use and does not push the damaged file into its place.
	os.WriteFile(cur, flip, 0o600)
	p.s = p.open()
	p.update(model.SourceOK, DROP)
	reqs := p.requests("drop-v4")
	if got := reqs[len(reqs)-1].Get("If-None-Match"); got != `"drop4-1"` {
		t.Errorf("If-None-Match = %q", got)
	}
	p.lookup("46.8.0.1", []string{DROP}, []string{DROP}, "drop 46.8.0.0/14 SBL1")
	if h, _, _, err := readFile(prev); err != nil || h.ETag != `"drop4-1"` {
		t.Errorf("previous version: %+v, %v", h, err)
	}

	// The same when the version in use is confirmed: it becomes current.
	os.WriteFile(cur, flip, 0o600)
	p.set("drop-v4", answer{body: drop4Sample(600, dropAt), header: tag(`"drop4-1"`)})
	p.s = p.open()
	p.update(model.SourceOK, DROP)
	if h, _, _, err := readFile(cur); err != nil || h.ETag != `"drop4-1"` || !h.Checked.Equal(p.now()) {
		t.Errorf("current version: %+v, %v", h, err)
	}

	// Both damaged: nothing to conclude, and a full download next time.
	os.WriteFile(cur, flip, 0o600)
	os.WriteFile(prev, flip, 0o600)
	p.s = p.open()
	p.lookup("45.8.0.1", []string{DROP}, nil)
	if due := p.s.Due([]string{DROP}); len(due) != 1 {
		t.Error("a damaged list is not due")
	}
	p.update(model.SourceOK, DROP)
	reqs = p.requests("drop-v4")
	if got := reqs[len(reqs)-1].Get("If-None-Match"); got != "" {
		t.Errorf("If-None-Match = %q without a usable version", got)
	}
	p.lookup("45.8.0.1", []string{DROP}, []string{DROP}, "drop 45.8.0.0/14 SBL1")
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestListUpdateClients(t *testing.T) {
	p := newPublisher(t)
	calls := 0
	broken := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, os.ErrClosed
	})}
	// An answer whose certificate nobody checked.
	unverified := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		resp, err := p.srv.Client().Transport.RoundTrip(r)
		if err == nil {
			state := *resp.TLS // shared by the requests of a connection
			state.VerifiedChains = nil
			resp.TLS = &state
		}
		return resp, err
	})}
	if got := p.s.Update(t.Context(), []*http.Client{broken, unverified}, []string{Google}); got[Google] != model.SourceFailed || calls != 2 {
		t.Errorf("without a usable client: %v after %d calls", got, calls)
	}
	if got := p.s.Update(t.Context(), nil, []string{Google}); got[Google] != model.SourceFailed {
		t.Errorf("without clients: %v", got)
	}
	p.lookup("34.1.208.1", []string{Google}, nil)
	good := p.srv.Client()
	if got := p.s.Update(t.Context(), []*http.Client{broken, good, broken}, []string{Google}); got[Google] != model.SourceOK || calls != 3 {
		t.Errorf("with the second client good: %v after %d calls", got, calls)
	}

	// Redirects only stay on the host, and never leave HTTPS.
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed to another host")
	}))
	defer elsewhere.Close()
	for _, to := range []string{elsewhere.URL + "/x", strings.Replace(p.srv.URL, "https:", "http:", 1) + "/oracle"} {
		p.set("oracle", answer{status: http.StatusFound, header: http.Header{"Location": {to}}})
		p.update(model.SourceFailed, Oracle)
	}

	slow := *p.srv.Client()
	slow.Timeout = 50 * time.Millisecond
	p.set("oracle", answer{wait: make(chan struct{})})
	if got := p.s.Update(t.Context(), []*http.Client{&slow}, []string{Oracle}); got[Oracle] != model.SourceTimeout {
		t.Errorf("a silent server: %v", got)
	}
}

func TestListUpdateOnce(t *testing.T) {
	p := newPublisher(t)
	gate := make(chan struct{})
	a := p.files["google"]
	a.wait = gate
	p.set("google", a)
	first, cancel := context.WithCancel(t.Context())
	defer cancel()
	results := make(chan string, 9)
	run := func(ctx context.Context) {
		results <- p.s.Update(ctx, p.clients(), []string{Google})[Google]
	}
	go run(first)
	for len(p.requests("google")) == 0 {
		time.Sleep(time.Millisecond)
	}
	if !p.status(Google).Updating {
		t.Error("not shown as updating")
	}
	for range 8 {
		go run(t.Context())
	}
	time.Sleep(20 * time.Millisecond)
	if n := len(p.requests("google")); n != 1 {
		t.Fatalf("%d requests at the same time", n)
	}
	// The first caller giving up does not take the others along.
	cancel()
	if got := <-results; got != model.SourceCanceled {
		t.Errorf("the canceled update: %s", got)
	}
	if st := p.status(Google); st.Error != "" {
		t.Errorf("a canceled update is shown as an error: %s", st.Error)
	}
	close(gate)
	for range 8 {
		if got := <-results; got != model.SourceOK {
			t.Errorf("a waiting update: %s", got)
		}
	}
}

func TestListUpdateCleared(t *testing.T) {
	p := newPublisher(t)
	p.update(model.SourceOK, Google, Oracle)
	leftover := filepath.Join(p.dir, ".oracle.bin.tmp-123")
	other := filepath.Join(p.dir, "other.txt")
	os.WriteFile(leftover, nil, 0o600)
	os.WriteFile(other, nil, 0o600)

	gate := make(chan struct{})
	a := answer{body: googleSample(700), wait: gate}
	p.set("google", a)
	done := make(chan string)
	go func() { done <- p.s.Update(t.Context(), p.clients(), []string{Google})[Google] }()
	for len(p.requests("google")) < 2 {
		time.Sleep(time.Millisecond)
	}
	if err := p.clear(); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if got := <-done; got != model.SourceCanceled {
		t.Errorf("the update in progress: %s", got)
	}
	// Writing after the clear is refused even when the download made it.
	h := &header{}
	b := newBuilder()
	b.finish(h)
	google := p.s.lists[2]
	if err := p.s.install(google, google.parts[0], 0, h, true, b.writeBody); err == nil {
		t.Error("an update begun before the clear was stored")
	}
	entries, _ := os.ReadDir(p.dir)
	if len(entries) != 1 || entries[0].Name() != "other.txt" {
		t.Errorf("left: %v", entries)
	}
	p.lookup("34.1.208.1", []string{Google, Oracle}, nil)
	if st := p.status(Oracle); st != (model.ProbeList{ID: Oracle, Group: GroupNetwork}) {
		t.Errorf("status after the clear: %+v", st)
	}
	p.update(model.SourceOK, Google)
	p.lookup("34.1.208.1", []string{Google}, []string{Google}, "google 34.1.208.0/20 Google Cloud,africa-south1")
}

func TestListUpdateConcurrent(t *testing.T) {
	p := newPublisher(t)
	ids := []string{Tor, Google, Cloudflare, DROP}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			for j := range 15 {
				switch i % 6 {
				case 0, 1:
					if i == 1 && j%5 == 0 {
						p.set("google", answer{body: googleSample(600 + j)})
					}
					p.s.Update(t.Context(), p.clients(), ids)
				case 2, 3:
					hits, _ := p.s.Lookup(netip.MustParseAddr("45.9.1.1"), ids)
					if len(hits) != 0 && (len(hits) != 2 || len(hits[0].Tags) != 2) {
						t.Errorf("half a list: %v", hits)
					}
					p.s.LookupASN("AS400001")
				case 4:
					p.s.ReleaseIdle(0)
					p.s.Status()
					p.s.Due(ids)
				case 5:
					if j%7 == 6 {
						if err := p.clear(); err != nil {
							t.Error(err)
						}
					}
				}
			}
		})
	}
	wg.Wait()
	p.update(model.SourceOK, ids...)
	p.lookup("45.9.1.1", ids, []string{Tor, Google, Cloudflare, DROP}, "drop 45.9.0.0/16 SBL2,SBL3", "drop 45.8.0.0/14 SBL1")
	if tmps, _ := filepath.Glob(filepath.Join(p.dir, ".*")); len(tmps) > 0 {
		t.Errorf("left behind: %q", tmps)
	}
}

func TestListLookup(t *testing.T) {
	p := newPublisher(t)
	p.set("apple", answer{body: appleSample(100000)})
	p.lookup("3.1.2.3", allIDs, nil) // nothing downloaded yet
	p.update(model.SourceOK, allIDs...)

	all := []string{Tor, AWS, Google, Oracle, Cloudflare, DROP, Apple}
	// Nested and repeated blocks: every tag, the narrowest block first.
	p.lookup("3.1.2.3", allIDs, all, "aws 3.1.0.0/16 AMAZON,ap-southeast-1,EC2", "aws 3.0.0.0/15 AMAZON,ap-southeast-1")
	p.lookup("45.9.255.255", allIDs, all, "drop 45.9.0.0/16 SBL2,SBL3", "drop 45.8.0.0/14 SBL1")
	p.lookup("45.10.0.0", allIDs, all, "drop 45.8.0.0/14 SBL1")
	p.lookup("45.12.0.0", allIDs, all)
	p.lookup("185.220.101.7", allIDs, all, "tor 185.220.101.7/32")
	p.lookup("185.220.101.8", allIDs, all)
	p.lookup("::ffff:104.16.0.1", allIDs, all, "cloudflare 104.16.0.0/13")
	p.lookup("40.233.1.1", allIDs, all, "oracle 40.233.0.0/19 OCI,OSN,mx-monterrey-1")
	p.lookup("172.224.226.31", allIDs, all, "apple 172.224.226.0/27 GB,GB-EN,London")
	// The first and last addresses of the space are fine to ask about.
	p.lookup("0.0.0.0", allIDs, all)
	p.lookup("255.255.255.255", allIDs, all)
	// Tor and this Oracle file have no IPv6 blocks, so they say nothing.
	six := []string{AWS, Google, Cloudflare, DROP, Apple}
	p.lookup("2606:4700::1111", allIDs, six, "cloudflare 2606:4700::/32")
	p.lookup("2606:54c0:4950::1%en0", allIDs, six, "apple 2606:54c0:4950::/45 MX,Mulegé")
	p.lookup("2600:1f14::1", allIDs, six, "aws 2600:1f14::/35 EC2,us-west-2")
	p.lookup("2001:4860:4860::8888", allIDs, six)
	// Only the lists asked for take part.
	p.lookup("3.1.2.3", []string{Tor, "nonsense"}, []string{Tor})
	p.lookup("3.1.2.3", nil, nil)
	if hits, checked := p.s.Lookup(netip.Addr{}, allIDs); hits != nil || checked != nil {
		t.Errorf("no address: %v %v", hits, checked)
	}

	for asn, want := range map[string][2]bool{
		"AS400001": {true, true}, "as400001": {true, true}, "400119": {true, true},
		"AS400120": {false, true}, "AS1": {false, true},
		"": {}, "AS": {}, "AS0": {}, "ASX": {}, "AS99999999999": {},
	} {
		hit, checked := p.s.LookupASN(asn)
		if [2]bool{hit != nil, checked} != want || hit != nil && hit.List != DROP {
			t.Errorf("LookupASN(%q) = %v, %v", asn, hit, checked)
		}
	}

	// Released memory comes back on demand.
	loaded := func() (n int) {
		for _, l := range p.s.lists {
			for _, part := range l.parts {
				if part.ix != nil {
					n++
				}
			}
		}
		return n
	}
	if loaded() != 10 {
		t.Fatalf("%d files in memory", loaded())
	}
	p.pass(5 * time.Minute)
	p.lookup("185.220.101.7", []string{Tor}, []string{Tor}, "tor 185.220.101.7/32")
	p.s.ReleaseIdle(5 * time.Minute)
	if loaded() != 1 {
		t.Errorf("%d files in memory after releasing the idle ones, want 1", loaded())
	}
	p.s.ReleaseIdle(0)
	if loaded() != 0 {
		t.Errorf("%d files in memory after releasing all", loaded())
	}
	p.lookup("45.10.0.0", allIDs, all, "drop 45.8.0.0/14 SBL1")

	// Lists expire one after the other: Tor after a day, DROP after two,
	// the clouds after seven, Apple after fourteen. An expired list gives
	// neither a hit nor a "not listed".
	due := func(want ...string) {
		t.Helper()
		if got := p.s.Due(allIDs); !slices.Equal(got, want) {
			t.Errorf("due = %q, want %q", got, want)
		}
	}
	due()
	p.pass(6*time.Hour - 5*time.Minute)
	due(Tor)
	p.pass(18*time.Hour - time.Second)
	p.lookup("185.220.101.7", allIDs, all, "tor 185.220.101.7/32")
	p.pass(time.Second)
	p.lookup("185.220.101.7", allIDs, all[1:])
	due(Tor, AWS, Google, Oracle, Cloudflare, DROP)
	p.pass(24 * time.Hour)
	p.lookup("45.10.0.0", allIDs, []string{AWS, Google, Oracle, Cloudflare, Apple})
	if hit, checked := p.s.LookupASN("AS400001"); hit != nil || checked {
		t.Error("an expired AS list was used")
	}
	p.pass(5 * 24 * time.Hour)
	p.lookup("3.1.2.3", allIDs, []string{Apple})
	due(allIDs...)
	p.pass(7 * 24 * time.Hour)
	p.lookup("172.224.226.31", allIDs, nil)
	if st := p.status(Apple); !st.Expired || st.Entries != 100000 {
		t.Errorf("an expired list: %+v", st)
	}
	// Downloaded in the "future": its age is unknown.
	p.pass(-30 * 24 * time.Hour)
	p.lookup("172.224.226.31", allIDs, nil)
}

// A list of two files covers the family it has an unexpired file for.
func TestListLookupPartial(t *testing.T) {
	p := newPublisher(t)
	p.set("cloudflare-v6", answer{status: 503})
	p.update(model.SourceFailed, Cloudflare)
	p.lookup("104.16.0.1", []string{Cloudflare}, []string{Cloudflare}, "cloudflare 104.16.0.0/13")
	p.lookup("2606:4700::1111", []string{Cloudflare}, nil)
	p.pass(retrySteps[0])
	if due := p.s.Due([]string{Cloudflare}); len(due) != 1 {
		t.Error("half a list is not due")
	}
	p.set("cloudflare-v6", answer{body: cf6Sample})
	p.update(model.SourceOK, Cloudflare)
	p.lookup("2606:4700::1111", []string{Cloudflare}, []string{Cloudflare}, "cloudflare 2606:4700::/32")
}

func TestListChecksumAccepted(t *testing.T) {
	p := newPublisher(t)
	a := p.files["aws"]
	sum := md5.Sum([]byte(a.body))
	a.header = http.Header{"X-Amz-Meta-Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}}
	p.set("aws", a)
	p.update(model.SourceOK, AWS)
}
