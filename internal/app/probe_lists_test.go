package app

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/iplist"
	"lanflow/internal/model"
)

// listURLs are the files of each list, as host and path.
var listURLs = map[string][]string{
	iplist.Tor:        {"check.torproject.org/torbulkexitlist"},
	iplist.AWS:        {"ip-ranges.amazonaws.com/ip-ranges.json"},
	iplist.Google:     {"www.gstatic.com/ipranges/cloud.json"},
	iplist.Oracle:     {"docs.oracle.com/en-us/iaas/tools/public_ip_ranges.json"},
	iplist.Cloudflare: {"www.cloudflare.com/ips-v4", "www.cloudflare.com/ips-v6"},
	iplist.DROP:       {"www.spamhaus.org/drop/drop_v4.json", "www.spamhaus.org/drop/drop_v6.json", "www.spamhaus.org/drop/asndrop.json"},
	iplist.Apple:      {"mask-api.icloud.com/egress-ip-ranges.csv"},
}

var networkIDs = []string{iplist.Tor, iplist.AWS, iplist.Google, iplist.Oracle, iplist.Cloudflare}

func urlsOf(ids ...string) (out []string) {
	for _, id := range ids {
		out = append(out, listURLs[id]...)
	}
	slices.Sort(out)
	return out
}

// publishers plays the publishers of the lists for the clients that lead to
// it. AWS and Spamhaus have the /24 of ipA.
type publishers struct {
	mu   sync.Mutex
	seen []string // "via" or "direct", and host and path
	same []string // the URLs answered with 304
	body map[string]string
	fail map[string]error                 // by "via" or "direct": the whole client; by URL: that file
	hold func(url string) <-chan struct{} // the answer waits for it, nil = at once
	code map[string]int                   // by URL: answered with this status
}

func fill(n int, line func(i int) string) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(line(i))
	}
	return b.String()
}

func newPublishers() *publishers {
	v4 := func(i int) string { return fmt.Sprintf("60.%d.%d", i>>8, i&255) }
	drop := func(lines string) string {
		return lines + fmt.Sprintf(`{"type":"metadata","timestamp":1798005404,"size":1,"records":%d,"copyright":"(c) Test Project"}`+"\n", strings.Count(lines, "\n"))
	}
	return &publishers{fail: map[string]error{}, body: map[string]string{
		listURLs[iplist.Tor][0]: fill(400, func(i int) string { return v4(i) + ".1\n" }),
		listURLs[iplist.AWS][0]: `{"syncToken":"1797995225","prefixes":[{"ip_prefix":"45.76.211.0/24","region":"us-east-1","service":"EC2"}` +
			fill(8100, func(i int) string { return `,{"ip_prefix":"` + v4(i) + `.0/24","region":"us-east-1","service":"EC2"}` }) + `],"ipv6_prefixes":[]}`,
		listURLs[iplist.Google][0]: `{"syncToken":"1797991458575","prefixes":[{"ipv6Prefix":"2600:1900:4280::/44","service":"Google Cloud","scope":"us-west8"}` +
			fill(600, func(i int) string {
				return `,{"ipv4Prefix":"` + v4(i) + `.0/24","service":"Google Cloud","scope":"us-west8"}`
			}) + `]}`,
		listURLs[iplist.Oracle][0]: `{"last_updated_timestamp":"2026-11-26T11:11:43.865595","regions":[{"region":"us-ashburn-1","cidrs":[{"cidr":"40.233.0.0/19","tags":["OCI"]}` +
			fill(600, func(i int) string { return `,{"cidr":"` + v4(i) + `.0/24","tags":["OCI"]}` }) + `]}]}`,
		listURLs[iplist.Cloudflare][0]: "173.245.48.0/20\n103.21.244.0/22\n103.22.200.0/22\n103.31.4.0/22\n141.101.64.0/18\n108.162.192.0/18\n190.93.240.0/20\n104.16.0.0/13",
		listURLs[iplist.Cloudflare][1]: "2400:cb00::/32\n2606:4700::/32\n2803:f800::/32",
		listURLs[iplist.DROP][0]:       drop(`{"cidr":"45.76.211.0/24","sblid":"SBL1","rir":"arin"}` + "\n" + fill(600, func(i int) string { return `{"cidr":"` + v4(i) + `.0/24","sblid":"SBL2","rir":"apnic"}` + "\n" })),
		listURLs[iplist.DROP][1]: drop(fill(30, func(i int) string {
			return fmt.Sprintf(`{"cidr":"2a14:c380:%x::/48","sblid":"SBL3","rir":"ripencc"}`+"\n", i)
		})),
		listURLs[iplist.DROP][2]: drop(fill(120, func(i int) string { return fmt.Sprintf(`{"asn":%d,"rir":"arin"}`+"\n", 400000+i) })),
		listURLs[iplist.Apple][0]: "45.76.211.32/27,US,US-CA,Los Angeles,\n" +
			fill(100000, func(i int) string { return fmt.Sprintf("2a02:26f7:%x:%x::/64,US,US-CA,City,\n", i>>8, i&255) }),
	}}
}

// line is one way to the publishers.
type line struct {
	p    *publishers
	name string
}

func (l line) RoundTrip(r *http.Request) (*http.Response, error) {
	url := r.URL.Host + r.URL.Path
	l.p.mu.Lock()
	if r.URL.Path != "/cdn-cgi/trace" { // the leak check
		l.p.seen = append(l.p.seen, l.name+" "+url)
	}
	body, ok := l.p.body[url]
	err := errors.Join(l.p.fail[l.name], l.p.fail[url])
	hold, code := l.p.hold, l.p.code[url]
	l.p.mu.Unlock()
	if hold != nil {
		if gate := hold(url); gate != nil {
			select {
			case <-gate:
			case <-r.Context().Done():
			}
		}
	}
	if err := errors.Join(err, r.Context().Err()); err != nil {
		return nil, err
	}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(body)),
		TLS: &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{{}}}}}
	tag := fmt.Sprintf(`"%08x"`, crc32.ChecksumIEEE([]byte(body)))
	resp.Header.Set("ETag", tag)
	switch {
	case code != 0:
		resp.StatusCode = code
		resp.Header.Set("Retry-After", "1800")
	case !ok:
		resp.StatusCode = http.StatusNotFound
	case r.Header.Get("If-None-Match") == tag:
		resp.StatusCode, resp.Body = http.StatusNotModified, http.NoBody
		l.p.set(func() { l.p.same = append(l.p.same, url) })
	}
	return resp, nil
}

func (p *publishers) set(fn func()) { p.mu.Lock(); fn(); p.mu.Unlock() }

// asked returns what was asked for since the last call, sorted.
func (p *publishers) asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := slices.Sorted(slices.Values(p.seen))
	p.seen = nil
	return out
}

func (p *publishers) askedDirectly(ids ...string) bool {
	var want []string
	for _, u := range urlsOf(ids...) {
		want = append(want, "direct "+u)
	}
	return slices.Equal(p.asked(), want)
}

// listHarness is a probeHarness whose downloads lead to pub, through the
// core's proxy or directly; clock moves the service's time on.
func listHarness(t *testing.T, st *sites, pub *publishers) (h *harness, clock *atomic.Int64) {
	t.Helper()
	h = probeHarness(t, st)
	return h, wireLists(h, st, pub)
}

// wireLists leads the downloads of h to pub.
func wireLists(h *harness, st *sites, pub *publishers) (clock *atomic.Int64) {
	clock = new(atomic.Int64)
	h.s.d.now = func() time.Time { return time.Now().Add(time.Duration(clock.Load())) }
	probe := h.s.d.httpVia
	h.s.d.httpVia = func(port int, timeout time.Duration) *http.Client {
		if port == h.s.Settings().MixedPort {
			return &http.Client{Transport: line{pub, "via"}}
		}
		return probe(port, timeout)
	}
	h.s.d.httpDirect = func(time.Duration) *http.Client { return &http.Client{Transport: line{pub, "direct"}} }
	h.s.d.directProbe = directSites(st)
	return clock
}

func changeProbe(t *testing.T, h *harness, fn func(set *model.ProbeSettings)) {
	t.Helper()
	base := h.s.Settings()
	next := h.s.Settings()
	fn(&next.Probe)
	if err := h.s.UpdateSettings(base, next); err != nil {
		t.Fatal(err)
	}
}

func network(set *model.ProbeSettings) { set.NetworkLists = true }

// waitLists waits until no list is on its way and returns them by ID.
func waitLists(t *testing.T, h *harness) map[string]model.ProbeList {
	t.Helper()
	out := map[string]model.ProbeList{}
	if !waitFor(func() bool {
		for _, l := range h.s.ProbeLists() {
			out[l.ID] = l
			if l.Updating {
				return false
			}
		}
		return true
	}) {
		t.Fatalf("still updating: %+v", out)
	}
	return out
}

// refreshed waits for the refresh a check has started.
func refreshed(t *testing.T, h *harness, pub *publishers, requests int) map[string]model.ProbeList {
	t.Helper()
	if !waitFor(func() bool {
		pub.mu.Lock()
		defer pub.mu.Unlock()
		return len(pub.seen) >= requests
	}) {
		t.Fatalf("asked only %q", pub.asked())
	}
	return waitLists(t, h)
}

func listFiles(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.dir, ipIntelDir))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// unknownNetwork leaves nothing that tells the kind of ipA's network.
func unknownNetwork(st *sites, h *harness) {
	st.set(func(s *sites) {
		s.ok[hostQuery] = func(string) string {
			return `{"ip":"` + ipA + `","location":{"country_code":"JP"},"risk":{"is_datacenter":false,"risk_score":0}}`
		}
	})
	h.loc.known = map[string]model.EndpointInfo{ipA: {ASN: "AS400000", ISP: "Example"}}
}

func hitLists(a model.ExitAddress) (out []string) {
	for _, h := range a.Lists {
		out = append(out, h.List)
	}
	return out
}

// With the lists off no check asks for one or compares with one.
func TestProbeListsOff(t *testing.T) {
	st, pub := newSites(), newPublishers()
	h, _ := listHarness(t, st, pub)
	startCore(t, h)
	pub.asked()
	for _, target := range []string{node, model.ProbeDirect} {
		rep, _ := probeAll(t, h, target)
		if a := rep.Addresses[0]; len(a.Lists) != 0 || len(a.ListsChecked) != 0 || rep.Planned != 11 {
			t.Errorf("%s: %+v, planned %d", target, a, rep.Planned)
		}
	}
	if err := h.s.UpdateProbeLists(nil); !errors.Is(err, errNoLists) {
		t.Errorf("update with every list off: %v", err)
	}
	if err := h.s.UpdateProbeLists([]string{iplist.AWS}); !errors.Is(err, errNoLists) {
		t.Errorf("update of a list that is off: %v", err)
	}
	h.s.Shutdown() // whatever was started in the background is over
	seen := append(pub.asked(), st.asked(false)...)
	for id, urls := range listURLs {
		for _, u := range urls {
			host, _, _ := strings.Cut(u, "/")
			if host != hostCF && slices.ContainsFunc(seen, func(s string) bool { return strings.Contains(s, host) }) || slices.Contains(seen, "via "+u) || slices.Contains(seen, "direct "+u) {
				t.Errorf("%s was asked for: %q", id, seen)
			}
		}
	}
	for _, l := range h.s.ProbeLists() {
		if l != (model.ProbeList{ID: l.ID, Group: l.Group}) {
			t.Errorf("%+v", l)
		}
	}
}

// Each group is downloaded when it is turned on, by itself, and the core
// need not run for it.
func TestProbeListsGroups(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	for _, c := range []struct {
		name string
		on   func(*model.ProbeSettings)
		ids  []string
	}{
		{"network", network, networkIDs},
		{"Spamhaus", func(set *model.ProbeSettings) { set.SpamhausDROP = true }, []string{iplist.DROP}},
		{"Apple", func(set *model.ProbeSettings) { set.AppleRelay = true }, []string{iplist.Apple}},
	} {
		changeProbe(t, h, c.on)
		lists := waitLists(t, h)
		if !pub.askedDirectly(c.ids...) {
			t.Errorf("%s: other requests than for its lists", c.name)
		}
		for _, id := range c.ids {
			if l := lists[id]; !l.Enabled || l.Entries == 0 || l.Size == 0 || l.UpdatedAt.IsZero() || l.Error != "" || l.Expired {
				t.Errorf("%s: %+v", c.name, l)
			}
		}
		if c.name == "network" && (lists[iplist.DROP].Enabled || lists[iplist.DROP].Entries != 0 || lists[iplist.Apple].Enabled || lists[iplist.Apple].Entries != 0) {
			t.Errorf("came with the network lists: %+v", lists)
		}
	}
	if got := waitLists(t, h)[iplist.DROP].Copyright; got != "(c) Test Project" {
		t.Errorf("copyright %q", got)
	}
	// Another setting downloads nothing; the user can at any time.
	changeProbe(t, h, func(set *model.ProbeSettings) { set.IPPure = false })
	if got := pub.asked(); len(got) != 0 {
		t.Errorf("asked %q", got)
	}
	if err := h.s.UpdateProbeLists([]string{iplist.Tor, iplist.DROP}); err != nil {
		t.Fatal(err)
	}
	waitLists(t, h)
	if !pub.askedDirectly(iplist.Tor, iplist.DROP) {
		t.Error("other requests than for the two lists")
	}
}

// Whoever sees that a download is over sees what it brought: never the state
// from before it as if nothing were on its way.
func TestProbeListsOverMeansNew(t *testing.T) {
	h, clock := listHarness(t, newSites(), newPublishers())
	changeProbe(t, h, network)
	waitLists(t, h)
	for range 200 {
		clock.Add(int64(time.Minute)) // later than all that was read or stored
		asked := h.s.d.now().Add(-time.Second)
		if err := h.s.UpdateProbeLists([]string{iplist.Tor}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
					lists := h.s.ProbeLists()
					l := lists[slices.IndexFunc(lists, func(l model.ProbeList) bool { return l.ID == iplist.Tor })]
					if l.Updating {
						continue
					}
					if l.UpdatedAt.Before(asked) {
						t.Errorf("over, but still of %v, asked for at %v", l.UpdatedAt, asked)
					}
					return
				}
				t.Error("still updating")
			})
		}
		if wg.Wait(); t.Failed() {
			return
		}
	}
}

// With the core running its proxy comes first.
func TestProbeListsThroughProxy(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	startCore(t, h)
	pub.asked()
	tor := listURLs[iplist.Tor][0]
	changeProbe(t, h, network)
	waitLists(t, h)
	if got := pub.asked(); len(got) != 6 || !slices.Contains(got, "via "+tor) || slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "direct") }) {
		t.Errorf("asked %q", got)
	}
	pub.set(func() { pub.fail["via"] = errors.New("refused") })
	if err := h.s.UpdateProbeLists([]string{iplist.Tor}); err != nil {
		t.Fatal(err)
	}
	if l := waitLists(t, h)[iplist.Tor]; l.Error != "" {
		t.Errorf("%+v", l)
	}
	if got := pub.asked(); !slices.Equal(got, []string{"direct " + tor, "via " + tor}) {
		t.Errorf("asked %q", got)
	}
}

// The results that are there are compared when a list arrives and again when
// it goes; a cloud's block tells the kind of the network.
func TestProbeListsCompareAgain(t *testing.T) {
	st, pub := newSites(), newPublishers()
	withRegistry(st)
	h, _ := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	before, _ := probeAll(t, h, node)
	if a := before.Addresses[0]; a.Kind != model.IPKindUnknown || before.Planned != 11 {
		t.Fatalf("before: %+v, planned %d", a, before.Planned)
	}
	published := make(chan struct{}, 1)
	defer h.s.OnChange(func(topic Topic) {
		if topic == TopicProbe && len(h.s.Probe().IP[node].Addresses[0].Lists) > 0 {
			select {
			case published <- struct{}{}:
			default:
			}
		}
	})()
	changeProbe(t, h, network)
	waitLists(t, h)
	select {
	case <-published:
	case <-time.After(5 * time.Second):
		t.Error("the new conclusions were not announced")
	}
	check := func(when string, rep model.IPReport) {
		t.Helper()
		a := rep.Addresses[0]
		if a.Kind != model.IPKindDatacenter || !slices.Equal(a.KindFrom, []string{iplist.AWS}) || !slices.Equal(hitLists(a), []string{iplist.AWS}) ||
			a.Lists[0].Prefix != "45.76.211.0/24" || !slices.Equal(a.ListsChecked, networkIDs) || rep.Planned != 16 || rep.Valid != 16 {
			t.Errorf("%s: %+v, %d / %d", when, a, rep.Valid, rep.Planned)
		}
	}
	rep := h.s.Probe().IP[node]
	check("after the download", rep)
	if a, b := rep.Addresses[0], before.Addresses[0]; a.Registry != b.Registry || !slices.Equal(a.SeenBy, b.SeenBy) || a.Region != b.Region || a.Local != b.Local {
		t.Errorf("more than the lists changed: %+v, before %+v", a, b)
	}
	if len(before.Addresses[0].Lists) != 0 {
		t.Error("what was handed out has changed")
	}
	rep, _ = probeAll(t, h, node)
	check("in a new run", rep)

	changeProbe(t, h, func(set *model.ProbeSettings) { set.SpamhausDROP = true })
	waitLists(t, h)
	// AS400000 is in ASN-DROP, the address in DROP.
	if a := h.s.Probe().IP[node].Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.AWS, iplist.DROP, iplist.DROP}) || a.Lists[1].Tags[0] != "SBL1" || a.Lists[2].Prefix != "" {
		t.Errorf("with DROP: %+v", a.Lists)
	}

	pub.asked()
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists = false })
	if !waitFor(func() bool { return h.s.Probe().IP[node].Addresses[0].Kind == model.IPKindUnknown }) {
		t.Errorf("still used after it was turned off: %+v", h.s.Probe().IP[node].Addresses[0])
	}
	rep = h.s.Probe().IP[node]
	if a := rep.Addresses[0]; !slices.Equal(a.ListsChecked, []string{iplist.DROP}) || rep.Planned != 12 {
		t.Errorf("only DROP is left: %+v, planned %d", a, rep.Planned)
	}
	files := listFiles(t, h)
	for _, f := range files {
		if !strings.HasPrefix(f, "drop-") && !strings.HasPrefix(f, "rdap-") {
			t.Errorf("not deleted: %s", f)
		}
	}
	if len(files) != 4 {
		t.Errorf("files %q", files)
	}
	if got := pub.asked(); len(got) != 0 {
		t.Errorf("asked %q", got)
	}
}

// When the download fails the version there is goes on being used until it
// expires.
func TestProbeListsUpdateFails(t *testing.T) {
	st, pub := newSites(), newPublishers()
	h, clock := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	changeProbe(t, h, network)
	waitLists(t, h)
	pub.asked()

	// Nothing is due yet.
	probeAll(t, h, node)
	time.Sleep(20 * time.Millisecond)
	if got := pub.asked(); len(got) != 0 {
		t.Errorf("asked %q", got)
	}

	pub.set(func() { pub.fail["via"], pub.fail["direct"] = errors.New("refused"), errors.New("refused") })
	clock.Store(int64(23 * time.Hour)) // only Tor's is due
	rep, _ := probeAll(t, h, node)
	lists := refreshed(t, h, pub, 2)
	tor := listURLs[iplist.Tor][0]
	if got := pub.asked(); !slices.Equal(got, []string{"direct " + tor, "via " + tor}) {
		t.Errorf("asked %q", got)
	}
	if l := lists[iplist.Tor]; l.Error != model.SourceFailed || l.Expired || l.Entries != 400 {
		t.Errorf("Tor = %+v", l)
	}
	for _, rep := range []model.IPReport{rep, h.s.Probe().IP[node]} {
		if a := rep.Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.AWS}) || !slices.Equal(a.ListsChecked, networkIDs) {
			t.Errorf("the old version was not used: %+v", a)
		}
	}

	clock.Store(int64(3 * 24 * time.Hour)) // Tor's is expired, the others are due
	rep, _ = probeAll(t, h, node)
	lists = refreshed(t, h, pub, 12)
	if a := rep.Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.AWS}) || slices.Contains(a.ListsChecked, iplist.Tor) || len(a.ListsChecked) != 4 || rep.Planned-rep.Valid < 1 {
		t.Errorf("Tor's expired: %+v", a)
	}
	if !lists[iplist.Tor].Expired || lists[iplist.AWS].Expired || lists[iplist.AWS].Error != model.SourceFailed {
		t.Errorf("%+v", lists)
	}

	// The next check that can brings them up to date, once they were left
	// alone long enough: Tor's has failed twice, the others once.
	pub.set(func() { clear(pub.fail) })
	clock.Add(int64(time.Hour))
	pub.asked()
	probeAll(t, h, node)
	lists = refreshed(t, h, pub, 6)
	if a := h.s.Probe().IP[node].Addresses[0]; !slices.Equal(a.ListsChecked, networkIDs) || lists[iplist.Tor].Expired || lists[iplist.Tor].Error != "" {
		t.Errorf("after the refresh: %+v, %+v", a, lists[iplist.Tor])
	}
}

// A list of several files of which only some could be updated is compared
// with what it has now.
func TestProbeListsPartlyUpdated(t *testing.T) {
	setup := func(t *testing.T) (*harness, *atomic.Int64, *sites, *publishers) {
		st, pub := newSites(), newPublishers()
		h, clock := listHarness(t, st, pub)
		unknownNetwork(st, h)
		startCore(t, h)
		return h, clock, st, pub
	}
	cloudflare := listURLs[iplist.Cloudflare]
	update := func(t *testing.T, h *harness, id string) {
		t.Helper()
		if err := h.s.UpdateProbeLists([]string{id}); err != nil {
			t.Fatal(err)
		}
		if l := waitLists(t, h)[id]; l.Error != model.SourceFailed || l.Entries == 0 {
			t.Fatalf("not updated in part: %+v", l)
		}
	}

	t.Run("first download", func(t *testing.T) {
		h, _, _, pub := setup(t)
		probeAll(t, h, node)
		pub.set(func() { pub.fail[listURLs[iplist.DROP][2]] = errors.New("refused") })
		changeProbe(t, h, func(set *model.ProbeSettings) { set.SpamhausDROP = true })
		if l := waitLists(t, h)[iplist.DROP]; l.Error != model.SourceFailed || l.Entries != 631 {
			t.Fatalf("DROP = %+v", l)
		}
		rep := h.s.Probe().IP[node]
		if a := rep.Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.DROP}) || !slices.Equal(a.ListsChecked, []string{iplist.DROP}) || rep.Planned != 12 {
			t.Errorf("not compared again: %+v, planned %d", a, rep.Planned)
		}
	})
	t.Run("new version", func(t *testing.T) {
		h, _, _, pub := setup(t)
		pub.set(func() { pub.body[listURLs[iplist.AWS][0]] = "" }) // only Cloudflare's tells the kind
		changeProbe(t, h, network)
		waitLists(t, h)
		if rep, _ := probeAll(t, h, node); !slices.Contains(rep.Addresses[0].ListsChecked, iplist.Cloudflare) || len(rep.Addresses[0].Lists) != 0 {
			t.Fatalf("before: %+v", rep.Addresses[0])
		}
		pub.set(func() {
			pub.body[cloudflare[0]] += "\n45.76.208.0/20"
			pub.fail[cloudflare[1]] = errors.New("refused")
		})
		update(t, h, iplist.Cloudflare)
		if a := h.s.Probe().IP[node].Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.Cloudflare}) || a.Kind != model.IPKindDatacenter {
			t.Errorf("not compared again: %+v", a)
		}
	})
	t.Run("still valid", func(t *testing.T) {
		h, clock, _, pub := setup(t)
		changeProbe(t, h, network)
		waitLists(t, h)
		pub.asked()
		pub.set(func() { pub.fail["via"], pub.fail["direct"] = errors.New("refused"), errors.New("refused") })
		clock.Store(int64(8 * 24 * time.Hour)) // all are expired
		probeAll(t, h, node)
		refreshed(t, h, pub, 12)
		if a := h.s.Probe().IP[node].Addresses[0]; len(a.ListsChecked) != 0 {
			t.Fatalf("before: %+v", a)
		}
		pub.set(func() { clear(pub.fail); pub.fail[cloudflare[1]] = errors.New("refused"); pub.same = nil })
		update(t, h, iplist.Cloudflare)
		pub.set(func() {
			if !slices.Equal(pub.same, cloudflare[:1]) {
				t.Errorf("confirmed %q", pub.same)
			}
		})
		if a := h.s.Probe().IP[node].Addresses[0]; !slices.Equal(a.ListsChecked, []string{iplist.Cloudflare}) {
			t.Errorf("not compared again: %+v", a)
		}
	})
	t.Run("during a run", func(t *testing.T) {
		h, _, st, pub := setup(t)
		services := make(chan struct{})
		st.set(func(s *sites) {
			s.hold = func(r *http.Request) {
				if !slices.Contains(addressHosts, r.URL.Host) {
					select {
					case <-services:
					case <-r.Context().Done():
					}
				}
			}
		})
		if err := h.s.ProbeAll(node, ""); err != nil {
			t.Fatal(err)
		}
		waitProbe(t, h.s, func(p model.ProbeState) bool { return len(p.IP[node].Addresses) == 1 })
		pub.set(func() { pub.fail[listURLs[iplist.DROP][2]] = errors.New("refused") })
		changeProbe(t, h, func(set *model.ProbeSettings) { set.SpamhausDROP = true })
		waitLists(t, h)
		if p := h.s.Probe(); !p.Run.Running || !slices.Equal(hitLists(p.IP[node].Addresses[0]), []string{iplist.DROP}) {
			t.Errorf("while it runs: %+v", p.IP[node])
		}
		close(services)
		if a := waitRuns(t, h).IP[node].Addresses[0]; !slices.Equal(hitLists(a), []string{iplist.DROP}) {
			t.Errorf("when it is over: %+v", a)
		}
	})
}

// A check does not wait for a list, the probe group is free meanwhile, and
// its results are compared when the list arrives, also while it runs.
func TestProbeListsInBackground(t *testing.T) {
	st, pub := newSites(), newPublishers()
	h, _ := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	gate := make(chan struct{})
	held := urlsOf(iplist.AWS, iplist.Cloudflare)
	pub.set(func() {
		pub.hold = func(url string) <-chan struct{} {
			if slices.Contains(held, url) {
				return gate
			}
			return nil
		}
	})
	changeProbe(t, h, network)
	probeAll(t, h, node) // waits for the group to be free
	var updating []string
	for _, l := range h.s.ProbeLists() {
		if l.Updating {
			updating = append(updating, l.ID)
		}
	}
	if !slices.Contains(updating, iplist.AWS) || !slices.Contains(updating, iplist.Cloudflare) {
		t.Fatalf("updating %q", updating)
	}

	// A second run is held at the services, stopped, and the download goes on.
	started, release := holdSites(st, false)
	defer release()
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := h.s.StopProbe(); err != nil {
		t.Fatal(err)
	}
	release()
	st.set(func(s *sites) { s.hold = nil })
	waitRuns(t, h)

	// A third one has its address when the list arrives.
	services := make(chan struct{})
	st.set(func(s *sites) {
		s.hold = func(r *http.Request) {
			if !slices.Contains(addressHosts, r.URL.Host) {
				select {
				case <-services:
				case <-r.Context().Done():
				}
			}
		}
	})
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	waitProbe(t, h.s, func(p model.ProbeState) bool {
		rep := p.IP[node]
		return len(rep.Addresses) == 1 && factOf(rep, model.SourceIPPure).Status == model.SourceOK && factOf(rep, model.SourceIPQuery).Status == model.SourceOK
	})
	close(gate)
	waitLists(t, h)
	p := h.s.Probe()
	if a := p.IP[node].Addresses[0]; !p.Run.Running || !p.IP[node].Running || a.Kind != model.IPKindDatacenter || !slices.Equal(a.ListsChecked, networkIDs) {
		t.Errorf("while it runs: %+v", p.IP[node])
	}
	close(services)
	if a := waitRuns(t, h).IP[node].Addresses[0]; a.Kind != model.IPKindDatacenter || !slices.Equal(hitLists(a), []string{iplist.AWS}) {
		t.Errorf("when it is over: %+v", a)
	}
}

// A list that cannot be downloaded is not asked for again with every check,
// only once a while has passed or when the user asks for it.
func TestProbeListsBackOff(t *testing.T) {
	pub := newPublishers()
	h, clock := listHarness(t, newSites(), pub)
	startCore(t, h)
	pub.set(func() { pub.fail["via"], pub.fail["direct"] = errors.New("refused"), errors.New("refused") })
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists, set.SpamhausDROP, set.AppleRelay = true, true, true })
	waitLists(t, h)
	if got := pub.asked(); len(got) != 20 {
		t.Fatalf("%d requests for 10 files, two ways each: %q", len(got), got)
	}
	quiet := func(when string) {
		t.Helper()
		for range 3 {
			probeAll(t, h, node)
			probeIP(t, h, node, true)
		}
		time.Sleep(20 * time.Millisecond)
		waitLists(t, h)
		if got := pub.asked(); len(got) != 0 {
			t.Errorf("%s: asked %q", when, got)
		}
	}
	quiet("at once")
	if err := h.s.UpdateProbeLists(nil); err != nil {
		t.Fatal(err)
	}
	waitLists(t, h)
	if got := pub.asked(); len(got) != 20 {
		t.Errorf("on request: %d requests", len(got))
	}
	clock.Add(int64(59 * time.Minute)) // the second failure in a row
	quiet("within the hour")
	clock.Add(int64(time.Minute))
	probeAll(t, h, node)
	refreshed(t, h, pub, 20)
	pub.asked()
	quiet("after the third")
}

// A publisher that limits the requests is not asked the other way; one that
// refuses is.
func TestProbeListsLimited(t *testing.T) {
	pub := newPublishers()
	h, clock := listHarness(t, newSites(), pub)
	startCore(t, h)
	tor, aws := listURLs[iplist.Tor][0], listURLs[iplist.AWS][0]
	pub.set(func() { pub.code = map[string]int{tor: 429, aws: 403} })
	changeProbe(t, h, network)
	lists := waitLists(t, h)
	if lists[iplist.Tor].Error != model.SourceLimited || lists[iplist.AWS].Error != model.SourceRefused {
		t.Errorf("%+v", lists)
	}
	got := pub.asked()
	if slices.Contains(got, "direct "+tor) || !slices.Contains(got, "via "+tor) || !slices.Contains(got, "direct "+aws) {
		t.Errorf("asked %q", got)
	}
	// It said for how long: half an hour, not the ten minutes of the other.
	clock.Store(int64(11 * time.Minute))
	probeAll(t, h, node)
	refreshed(t, h, pub, 2)
	if got := pub.asked(); !slices.Equal(got, []string{"direct " + aws, "via " + aws}) {
		t.Errorf("after 11 minutes: asked %q", got)
	}
	clock.Store(int64(31 * time.Minute))
	probeAll(t, h, node)
	refreshed(t, h, pub, 1)
	if got := pub.asked(); !slices.Equal(got, []string{"via " + tor}) {
		t.Errorf("after 31 minutes: asked %q", got)
	}
}

// Three lists at a time, and Apple's when the others are over: one that
// takes long does not keep the others.
func TestProbeListsSideBySide(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	gate := make(chan struct{})
	var mu sync.Mutex
	now, most := 0, 0
	tor, apple := listURLs[iplist.Tor][0], listURLs[iplist.Apple][0]
	pub.set(func() {
		pub.hold = func(url string) <-chan struct{} {
			mu.Lock()
			now++
			most = max(most, now)
			mu.Unlock()
			if url != tor {
				time.Sleep(5 * time.Millisecond)
			} else {
				<-gate
			}
			mu.Lock()
			now--
			mu.Unlock()
			return nil
		}
	})
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists, set.SpamhausDROP, set.AppleRelay = true, true, true })
	left := func() (out []string) {
		for _, l := range h.s.ProbeLists() {
			if l.Updating {
				out = append(out, l.ID)
			}
		}
		return out
	}
	if !waitFor(func() bool { return slices.Equal(left(), []string{iplist.Tor, iplist.Apple}) }) {
		t.Fatalf("still on their way: %q", left())
	}
	if got := pub.asked(); slices.Contains(got, "direct "+apple) {
		t.Error("Apple's did not wait for the others")
	}
	close(gate)
	waitLists(t, h)
	if got := pub.asked(); !slices.Equal(got, []string{"direct " + apple}) {
		t.Errorf("last asked for %q", got)
	}
	if mu.Lock(); most != listParallel {
		t.Errorf("%d at a time, want %d", most, listParallel)
	}
	mu.Unlock()
}

// While a list is on its way the report says that it is still to come, not
// for one that failed or does not apply.
func TestProbeListsPending(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	startCore(t, h)
	gate := make(chan struct{})
	aws, tor := listURLs[iplist.AWS][0], listURLs[iplist.Tor][0]
	pub.set(func() {
		pub.fail[tor] = errors.New("refused")
		pub.hold = func(url string) <-chan struct{} {
			if url == aws {
				return gate
			}
			return nil
		}
	})
	h.s.mu.Lock()
	h.s.state.settings.Probe.NetworkLists = true // as on a new installation: nothing is downloaded yet
	h.s.mu.Unlock()
	probeAll(t, h, node)
	if !waitFor(func() bool { return slices.Equal(h.s.Probe().IP[node].ListsPending, []string{iplist.AWS}) }) {
		t.Fatalf("pending %q", h.s.Probe().IP[node].ListsPending)
	}
	if rep := h.s.Probe().IP[node]; rep.Running || len(rep.Addresses[0].Lists) != 0 {
		t.Errorf("report = %+v", rep)
	}
	close(gate)
	waitLists(t, h)
	rep := h.s.Probe().IP[node]
	if len(rep.ListsPending) != 0 || !slices.Equal(hitLists(rep.Addresses[0]), []string{iplist.AWS}) {
		t.Errorf("when it is there: %+v", rep)
	}
	// An update of a list the address was compared with changes nothing.
	pub.set(func() { pub.hold = func(string) <-chan struct{} { return make(chan struct{}) } })
	if err := h.s.UpdateProbeLists([]string{iplist.AWS}); err != nil {
		t.Fatal(err)
	}
	if got := h.s.Probe().IP[node].ListsPending; len(got) != 0 {
		t.Errorf("pending %q", got)
	}
}

// Checking the exit alone downloads the lists there are none of, and leaves
// the refresh of the others to a whole check.
func TestProbeListsWithProbeIP(t *testing.T) {
	pub := newPublishers()
	h, clock := listHarness(t, newSites(), pub)
	startCore(t, h)
	changeProbe(t, h, network)
	waitLists(t, h)
	pub.asked()
	if err := h.s.lists.Remove([]string{iplist.Oracle}); err != nil {
		t.Fatal(err)
	}
	clock.Store(int64(25 * time.Hour)) // all are due
	probeIP(t, h, node, true)
	refreshed(t, h, pub, 1)
	if got := pub.asked(); !slices.Equal(got, []string{"via " + listURLs[iplist.Oracle][0]}) {
		t.Errorf("asked %q", got)
	}
}

// Turning the lists off ends the download: nothing more is asked for or
// kept. Turned on again they are downloaded anew.
func TestProbeListsOffDuringDownload(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	pub.set(func() { pub.hold = func(string) <-chan struct{} { return make(chan struct{}) } })
	changeProbe(t, h, network)
	if !waitFor(func() bool { pub.mu.Lock(); defer pub.mu.Unlock(); return len(pub.seen) == listParallel }) {
		t.Fatal("no request")
	}
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists = false })
	for _, l := range h.s.ProbeLists() {
		if l != (model.ProbeList{ID: l.ID, Group: l.Group}) {
			t.Errorf("%+v", l)
		}
	}
	pub.set(func() { pub.hold = nil })
	h.s.updateLists(networkIDs) // by a check that found them due just before
	time.Sleep(20 * time.Millisecond)
	if got := pub.asked(); len(got) != listParallel {
		t.Errorf("asked %q", got)
	}
	if got := listFiles(t, h); len(got) != 0 {
		t.Errorf("files %q", got)
	}
	changeProbe(t, h, network)
	for id, l := range waitLists(t, h) {
		if l.Enabled != slices.Contains(networkIDs, id) || l.Enabled != (l.Entries > 0) {
			t.Errorf("%+v", l)
		}
	}
	if !pub.askedDirectly(networkIDs...) {
		t.Error("not every list was asked for once")
	}
}

// 清理缓存 lists the lists and the registries' tables, and empties the memory
// with the files. An update in progress writes nothing any more.
func TestProbeListsCleanCaches(t *testing.T) {
	st, pub := newSites(), newPublishers()
	withRegistry(st)
	h, _ := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	changeProbe(t, h, network)
	waitLists(t, h)
	probeAll(t, h, node)
	used := func() CacheItem {
		for _, it := range h.s.CacheUsage() {
			if it.Path == filepath.Join(h.dir, ipIntelDir) {
				return it
			}
		}
		t.Fatal("not among the caches")
		return CacheItem{}
	}
	it := used()
	if files := listFiles(t, h); it.Files != 7 || it.Files != len(files) || it.Bytes == 0 || !slices.Contains(files, "rdap-bootstrap-ipv4.json") {
		t.Errorf("usage %+v, files %q", it, files)
	}

	gate := make(chan struct{})
	pub.set(func() { pub.hold = func(string) <-chan struct{} { return gate } })
	pub.asked()
	if err := h.s.UpdateProbeLists(nil); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { pub.mu.Lock(); defer pub.mu.Unlock(); return len(pub.seen) == listParallel }) {
		t.Fatal("no request")
	}
	freed, err := h.s.CleanCaches()
	if err != nil || freed < it.Bytes {
		t.Errorf("freed %d of %d, %v", freed, it.Bytes, err)
	}
	close(gate)
	for _, l := range waitLists(t, h) {
		if l != (model.ProbeList{ID: l.ID, Group: l.Group, Enabled: slices.Contains(networkIDs, l.ID)}) {
			t.Errorf("%+v", l)
		}
	}
	time.Sleep(20 * time.Millisecond)
	if files, got := listFiles(t, h), pub.asked(); len(files) != 0 || len(got) != listParallel || used().Bytes != 0 {
		t.Errorf("files %q, asked %q", files, got)
	}
	rep := h.s.Probe().IP[node]
	if a := rep.Addresses[0]; len(a.Lists) != 0 || len(a.ListsChecked) != 0 || a.Kind != model.IPKindUnknown || rep.Planned != 16 {
		t.Errorf("still in memory: %+v, planned %d", a, rep.Planned)
	}
	// They come back with the next check.
	probeAll(t, h, node)
	refreshed(t, h, pub, 6)
	if a := h.s.Probe().IP[node].Addresses[0]; !slices.Equal(a.ListsChecked, networkIDs) {
		t.Errorf("after the next check: %+v", a)
	}
}

// A temporary file that will not go, as one being written on Windows, is no
// failure of 清理缓存. Any other file is.
func TestProbeListsCleanCachesFails(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a directory whose files cannot be deleted")
	}
	h, _ := listHarness(t, newSites(), newPublishers())
	dir := filepath.Join(h.dir, ipIntelDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	icon := filepath.Join(h.dir, iconsDir, "icon")
	if err := os.MkdirAll(filepath.Dir(icon), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, failed string }{
		{".drop-v4.bin.tmp-123", ""},
		{".rdap-bootstrap-ipv4.json.tmp-123", ""},
		{"rdap-bootstrap-ipv4.json", "rdap-bootstrap-ipv4.json"},
		{"tor.bin", "tor.bin"},
	} {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(dir, c.file))
		write(icon)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		freed, err := h.s.CleanCaches()
		if c.failed == "" && err != nil || c.failed != "" && (err == nil || !strings.Contains(err.Error(), c.failed)) {
			t.Errorf("%s: %v", c.file, err)
		}
		if _, serr := os.Stat(icon); freed != 5 || !os.IsNotExist(serr) {
			t.Errorf("%s: freed %d, icon %v", c.file, freed, serr)
		}
		if c.failed != "" {
			_ = os.Chmod(dir, 0o700)
			_ = os.Remove(filepath.Join(dir, c.file))
		}
	}
}

// Which lists an address counts as compared with, and as to be compared with.
func TestProbeListsChecked(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	asndrop := listURLs[iplist.DROP][2]
	pub.set(func() { pub.fail[asndrop] = errors.New("refused") })
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists, set.SpamhausDROP = true, true })
	if l := waitLists(t, h)[iplist.DROP]; l.Error != model.SourceFailed {
		t.Fatalf("DROP = %+v", l)
	}
	match := func(ip, asn string, hits, checked, planned []string) {
		t.Helper()
		found, got := h.s.matchLists(ip, asn)
		if a := (model.ExitAddress{Lists: found}); !slices.Equal(hitLists(a), hits) || !slices.Equal(got, checked) || !slices.Equal(h.s.plannedLists(ip), planned) {
			t.Errorf("%s %s: hits %v, checked %q, planned %q", ip, asn, found, got, h.s.plannedLists(ip))
		}
	}
	all := append(slices.Clone(networkIDs), iplist.DROP)
	// Without ASN-DROP a network is not clear of Spamhaus, a hit is one.
	match("9.9.9.9", "AS64500", nil, networkIDs, all)
	match("9.9.9.9", "", nil, networkIDs, all)
	match(ipA, "", []string{iplist.AWS, iplist.DROP}, all, all)
	match(ipA, "AS64500", []string{iplist.AWS, iplist.DROP}, all, all)
	pub.set(func() { clear(pub.fail) })
	if err := h.s.UpdateProbeLists([]string{iplist.DROP}); err != nil {
		t.Fatal(err)
	}
	waitLists(t, h)
	match("9.9.9.9", "AS64500", nil, all, all)
	// Nor is an address whose network the local database does not know.
	match("9.9.9.9", "", nil, networkIDs, all)
	match("9.9.9.9", "AS400000", []string{iplist.DROP}, all, all)
	// Tor, AWS and Oracle have no IPv6 here: they do not apply.
	v6 := []string{iplist.Google, iplist.Cloudflare, iplist.DROP}
	match(ipD, "AS64500", nil, v6, v6)
	match("not an address", "", nil, nil, nil)
}

// The address a node had last is compared too.
func TestProbeListsLastKnown(t *testing.T) {
	st, pub := newSites(), newPublishers()
	for _, host := range addressHosts {
		st.fail[host] = errors.New("connection refused")
	}
	h, _ := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	h.s.mu.Lock()
	h.s.state.exits[node] = model.ExitInfo{Node: node, Source: model.LocateProbe, Exit: model.EndpointInfo{IP: ipA}, MeasuredAt: time.Now()}
	h.s.mu.Unlock()
	if rep, _ := probeAll(t, h, node); rep.LastKnown == nil || len(rep.LastKnown.ListsChecked) != 0 {
		t.Fatalf("%+v", rep)
	}
	changeProbe(t, h, network)
	waitLists(t, h)
	rep := h.s.Probe().IP[node]
	if a := rep.LastKnown; !slices.Equal(hitLists(*a), []string{iplist.AWS}) || a.Kind != model.IPKindDatacenter || len(a.SeenBy) != 0 || rep.Error == "" {
		t.Errorf("last known = %+v", a)
	}
}

// Out of sight, the lists leave the memory and are read again when needed.
func TestProbeListsReleased(t *testing.T) {
	pub := newPublishers()
	h, _ := listHarness(t, newSites(), pub)
	changeProbe(t, h, network)
	waitLists(t, h)
	hit := func() bool { hits, _ := h.s.matchLists(ipA, ""); return len(hits) > 0 }
	if !hit() {
		t.Fatal("no hit")
	}
	dir := filepath.Join(h.dir, ipIntelDir)
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	h.s.releaseIdleData(time.Hour)
	if !hit() {
		t.Error("released although just used")
	}
	h.s.SetBackground(true)
	if !waitFor(func() bool { return !h.s.trimming.Load() }) || hit() {
		t.Error("still in memory")
	}
	if err := os.Rename(dir+".away", dir); err != nil {
		t.Fatal(err)
	}
	if !hit() {
		t.Error("not read again")
	}
}
