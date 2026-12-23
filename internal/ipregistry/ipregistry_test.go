package ipregistry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

const (
	ianaV4 = "https://data.iana.org/rdap/ipv4.json"
	ianaV6 = "https://data.iana.org/rdap/ipv6.json"
	arin8  = "https://rdap.arin.net/registry/ip/8.8.8.8"

	bootV4 = `{"version":"1.0","publication":"2019-06-07T19:00:02Z","services":[
		[["8.0.0.0/8"],["http://rdap.arin.net/registry/","https://rdap.arin.net/registry/"]],
		[["8.8.0.0/16","1.0.0.0/8"],["https://rdap.apnic.net"]],
		[["9.0.0.0/8"],["https://rdap.example.net/"]],
		[["8.8.8.0/24"],["https://rdap.arin.net/registry/"]]]}`
	bootV6 = `{"version":"1.0","services":[
		[["2001:4800::/23","2600::/12"],["https://rdap.arin.net/registry/"]],
		[["2a00::/12"],["https://rdap.db.ripe.net/"]]]}`

	// Cut down from a real answer; the contact is made up.
	rdap8 = `{"objectClassName":"ip network","handle":"NET-8-8-8-0-2","name":"GOGL",
		"startAddress":"8.8.8.0","endAddress":"8.8.8.255",
		"cidr0_cidrs":[{"v4prefix":"8.8.8.0","length":24}],
		"events":[{"eventAction":"last changed","eventDate":"2023-12-28T17:24:56-05:00"},
			{"eventAction":"registration","eventDate":"2023-12-28T17:24:33-05:00"}],
		"entities":[
			{"roles":["abuse"],"vcardArray":["vcard",[["fn",{},"text","Contact Person"],["org",{},"text","Contact Org"],["kind",{},"text","org"],["email",{},"text","contact@example.com"]]]},
			{"roles":["registrant"],"vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","Google LLC"],["kind",{},"text","org"]]],
			 "entities":[{"roles":["registrant"],"vcardArray":["vcard",[["fn",{},"text","Nested Person"],["kind",{},"text","org"]]]}]}]}`
)

var ip8 = netip.MustParseAddr("8.8.8.8")

type reply struct {
	code   int
	body   string
	header map[string]string
	err    error
	hang   bool // until the request is canceled
}

// server answers from a table and records what was asked; anything not in
// the table fails the test, so nothing reaches the network.
type server struct {
	t *testing.T

	mu      sync.Mutex
	replies map[string]reply
	asked   []string
	active  map[string]int // by host
}

func newServer(t *testing.T, replies map[string]reply) *server {
	return &server{t: t, replies: replies, active: map[string]int{}}
}

func (s *server) set(url string, r reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies[url] = r
}

func (s *server) log() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.asked...)
}

func (s *server) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL.String()
	s.mu.Lock()
	s.asked = append(s.asked, u)
	r, ok := s.replies[u]
	s.active[req.URL.Host]++
	if n := s.active[req.URL.Host]; n > 1 {
		s.t.Errorf("%d requests to %s at once", n, req.URL.Host)
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active[req.URL.Host]--
		s.mu.Unlock()
	}()
	if !ok {
		s.t.Errorf("unexpected request: %s", u)
		return nil, errors.New("unexpected request")
	}
	if r.hang {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	if r.err != nil {
		return nil, r.err
	}
	if r.code == 0 {
		r.code = 200
	}
	h := http.Header{}
	for k, v := range r.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: r.code, Header: h, Body: io.NopCloser(strings.NewReader(r.body)), Request: req}, nil
}

func (s *server) client() *http.Client { return &http.Client{Transport: s} }

func redirect(to string) reply {
	// Registries send a body along; it must not be taken for the answer.
	return reply{code: 301, body: rdap8, header: map[string]string{"Location": to}}
}

func body(s string) reply { return reply{body: s} }

// clock is a settable Options.Now.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)} }

func TestRDAPFields(t *testing.T) {
	s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(rdap8)})
	ck := newClock()
	reg := model.Registry{RoutingStatus: "kept", Prefix: "kept"}
	hc := s.client()
	out := New(Options{Now: ck.now}).RDAP(context.Background(), hc, netip.MustParseAddr("::ffff:8.8.8.8"), &reg)
	want := model.Registry{
		RDAPStatus: model.SourceOK, RDAPAt: ck.now(), RIR: "ARIN", Name: "GOGL", Handle: "NET-8-8-8-0-2", Org: "Google LLC", Range: "8.8.8.0/24",
		Registered: reg.Registered, Updated: reg.Updated, RoutingStatus: "kept", Prefix: "kept",
	}
	if !reflect.DeepEqual(reg, want) {
		t.Errorf("registry = %+v", reg)
	}
	if reg.Registered.Unix() != 1703802273 || reg.Updated.Unix() != 1703802296 {
		t.Errorf("times = %v, %v", reg.Registered, reg.Updated)
	}
	if out.Status != model.SourceOK || out.Requests != 2 || !out.At.Equal(ck.now()) {
		t.Errorf("outcome = %+v", out)
	}
	if hc.CheckRedirect != nil || hc.Jar != nil {
		t.Error("the caller's client was modified")
	}
}

func TestRDAPMissingFields(t *testing.T) {
	for name, tc := range map[string]struct{ body, org, rng, country string }{
		"nothing but the block": {`{"startAddress":"8.8.0.0","endAddress":"8.8.9.255"}`, "", "8.8.0.0 - 8.8.9.255", ""},
		"wrong types":           {`{"startAddress":"8.8.8.8","endAddress":"8.8.8.8","name":1,"handle":[],"country":7,"events":"x","entities":{}}`, "", "8.8.8.8/32", ""},
		"cidr only":             {`{"cidr0_cidrs":[{"v4prefix":"8.8.4.0","length":24},{"v4prefix":"8.8.8.0","length":24}],"country":"us"}`, "", "8.8.8.0/24", "US"},
		"country name":          {`{"startAddress":"8.0.0.0","endAddress":"8.255.255.255","country":"United States"}`, "", "8.0.0.0/8", ""},
		"a person": {`{"startAddress":"8.0.0.0","endAddress":"8.255.255.255","entities":[{"roles":["registrant"],
			"vcardArray":["vcard",[["fn",{},"text","Some Person"],["kind",{},"text","individual"]]]}]}`, "", "8.0.0.0/8", ""},
		"organisation property": {`{"startAddress":"8.0.0.0","endAddress":"8.255.255.255","entities":[{"roles":["registrant"],
			"vcardArray":["vcard",[["fn",{},"text","Some Person"],["org",{},"text","Example\u202e  Org\n"]]]}]}`, "Example Org", "8.0.0.0/8", ""},
	} {
		r, status := parseRDAP([]byte(tc.body), ip8)
		if status != model.SourceOK || r.org != tc.org || r.rng != tc.rng || r.country != tc.country || r.name != "" || r.handle != "" || !r.registered.IsZero() {
			t.Errorf("%s: %q %+v", name, status, r)
		}
	}
}

func TestRDAPMismatch(t *testing.T) {
	for name, b := range map[string]string{
		"range": strings.NewReplacer("8.8.8.0", "8.8.4.0", "8.8.8.255", "8.8.4.255").Replace(rdap8),
		"cidr":  strings.Replace(rdap8, `"v4prefix":"8.8.8.0"`, `"v4prefix":"8.8.4.0"`, 1),
		"v6":    `{"startAddress":"2600::","endAddress":"2600::ffff"}`,
	} {
		s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(b)})
		c := New(Options{})
		var reg model.Registry
		out := c.RDAP(context.Background(), s.client(), ip8, &reg)
		if !reflect.DeepEqual(reg, model.Registry{RDAPStatus: model.SourceMismatch}) || !out.At.IsZero() {
			t.Errorf("%s: %+v, %+v", name, reg, out)
		}
		// Not remembered: asked again.
		c.RDAP(context.Background(), s.client(), ip8, &reg)
		if n := len(s.log()); n != 3 {
			t.Errorf("%s: %d requests, want 3", name, n)
		}
	}
}

func TestRDAPRedirect(t *testing.T) {
	const ripe, apnic, afrinic = "https://rdap.db.ripe.net/ip/8.8.8.8", "https://rdap.apnic.net/ip/8.8.8.8", "https://rdap.afrinic.net/rdap/ip/8.8.8.8"
	for name, tc := range map[string]struct {
		replies        map[string]reply
		status, detail string
		rir            string
		requests       int // bootstrap included
	}{
		"to another registry": {map[string]reply{arin8: redirect(ripe), ripe: body(rdap8)}, model.SourceOK, "", "RIPE NCC", 3},
		"relative":            {map[string]reply{arin8: redirect("/x"), "https://rdap.arin.net/x": body(rdap8)}, model.SourceOK, "", "ARIN", 3},
		"twice":               {map[string]reply{arin8: redirect(ripe), ripe: redirect(apnic), apnic: body(rdap8)}, model.SourceOK, "", "APNIC", 4},
		"three times":         {map[string]reply{arin8: redirect(ripe), ripe: redirect(apnic), apnic: redirect(afrinic)}, model.SourceFailed, DetailRedirect, "", 4},
		"unlisted host":       {map[string]reply{arin8: redirect("https://rdap.registro.br/ip/8.8.8.8")}, model.SourceFailed, DetailUnlistedRegistry, "", 2},
		"lookalike host":      {map[string]reply{arin8: redirect("https://rdap.arin.net.example.com/")}, model.SourceFailed, DetailUnlistedRegistry, "", 2},
		"plain HTTP":          {map[string]reply{arin8: redirect("http://rdap.db.ripe.net/ip/8.8.8.8")}, model.SourceFailed, DetailRedirect, "", 2},
		"other port":          {map[string]reply{arin8: redirect("https://rdap.db.ripe.net:8443/ip/8.8.8.8")}, model.SourceFailed, DetailRedirect, "", 2},
		"no location":         {map[string]reply{arin8: {code: 302, body: rdap8}}, model.SourceFailed, "", "", 2},
		"300 with a body":     {map[string]reply{arin8: {code: 300, body: rdap8}}, model.SourceFailed, "", "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			tc.replies[ianaV4] = body(bootV4)
			s := newServer(t, tc.replies)
			var reg model.Registry
			out := New(Options{}).RDAP(context.Background(), s.client(), ip8, &reg)
			if out.Status != tc.status || reg.RDAPStatus != tc.status || out.Detail != tc.detail || reg.RIR != tc.rir || out.Requests != tc.requests {
				t.Errorf("%+v, %+v", out, reg)
			}
			// The bootstrap succeeded and is no attempt; the redirects belong
			// to the query.
			if !reflect.DeepEqual(out.Attempts, []ipquality.Attempt{{Source: model.SourceRegistry, Status: tc.status}}) {
				t.Errorf("attempts = %+v", out.Attempts)
			}
			if tc.status != model.SourceOK && reg.Name != "" {
				t.Errorf("a redirect's body was used: %+v", reg)
			}
		})
	}
}

func TestRDAPErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		r         reply
		status    string
		temporary bool
		retry     time.Duration // of the attempt's RetryAt from now, 0 = none
	}{
		"429":       {reply{code: 429, header: map[string]string{"Retry-After": "120"}}, model.SourceLimited, false, 2 * time.Minute},
		"bare 429":  {reply{code: 429}, model.SourceLimited, false, 15 * time.Minute},
		"403":       {reply{code: 403}, model.SourceRefused, false, 0},
		"404":       {reply{code: 404, body: rdap8}, model.SourceFailed, false, 0},
		"503":       {reply{code: 503}, model.SourceFailed, true, 0},
		"network":   {reply{err: errors.New("connection reset")}, model.SourceFailed, true, 0},
		"timeout":   {reply{hang: true}, model.SourceTimeout, true, 0},
		"empty":     {reply{}, model.SourceInvalid, false, 0},
		"HTML":      {body("<html></html>"), model.SourceInvalid, false, 0},
		"no block":  {body(`{"errorCode":404,"title":"Not Found"}`), model.SourceInvalid, false, 0},
		"too large": {body(rdap8 + strings.Repeat(" ", rdapLimit)), model.SourceInvalid, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: tc.r})
			ck := newClock()
			c := New(Options{Now: ck.now})
			c.rdapTimeout = 50 * time.Millisecond
			var reg model.Registry
			out := c.RDAP(context.Background(), s.client(), ip8, &reg)
			want := ipquality.Attempt{Source: model.SourceRegistry, Status: tc.status, Temporary: tc.temporary}
			if tc.retry > 0 {
				want.RetryAt = ck.now().Add(tc.retry)
			}
			if out.Status != tc.status || !reflect.DeepEqual(out.Attempts, []ipquality.Attempt{want}) {
				t.Errorf("outcome = %+v, want attempt %+v", out, want)
			}
			if !reflect.DeepEqual(reg, model.Registry{RDAPStatus: tc.status}) {
				t.Errorf("registry = %+v", reg)
			}
			// A failure is not remembered.
			s.set(arin8, body(rdap8))
			if out := c.RDAP(context.Background(), s.client(), ip8, &reg); out.Status != model.SourceOK || out.Requests != 1 {
				t.Errorf("second try = %+v", out)
			}
		})
	}
}

func TestRDAPLongestMatch(t *testing.T) {
	c := New(Options{})
	s := newServer(t, map[string]reply{ianaV4: body(bootV4), ianaV6: body(bootV6)})
	for ip, want := range map[string]string{
		"8.8.8.8":      "https://rdap.arin.net/registry/",
		"8.8.9.1":      "https://rdap.apnic.net/", // the missing slash is added
		"8.1.1.1":      "https://rdap.arin.net/registry/",
		"9.9.9.9":      "https://rdap.example.net/",
		"11.1.1.1":     "",
		"2600::1":      "https://rdap.arin.net/registry/",
		"2a00:1450::1": "https://rdap.db.ripe.net/",
		"2400::1":      "",
	} {
		a := netip.MustParseAddr(ip)
		tb := c.bootstrap(context.Background(), s.client(), a, &query{})
		if tb == nil {
			t.Fatalf("%s: no table", ip)
		}
		if got := tb.lookup(a); got != want {
			t.Errorf("%s: %q, want %q", ip, got, want)
		}
	}
	if n := len(s.log()); n != 2 {
		t.Errorf("%d downloads, want one per family", n)
	}

	var reg model.Registry
	if out := c.RDAP(context.Background(), s.client(), netip.MustParseAddr("9.9.9.9"), &reg); out.Status != model.SourceFailed || out.Detail != DetailUnlistedRegistry || out.Requests != 0 {
		t.Errorf("unlisted registry: %+v", out)
	}
	if out := c.RDAP(context.Background(), s.client(), netip.MustParseAddr("11.1.1.1"), &reg); out.Status != model.SourceSkipped || out.Detail != DetailNoRegistry || out.Requests != 0 || out.Attempts != nil {
		t.Errorf("no registry: %+v", out)
	}
}

func TestRDAPBootstrapCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ipintel")
	path := filepath.Join(dir, "rdap-bootstrap-ipv4.json")
	ck := newClock()
	s := newServer(t, map[string]reply{ianaV4: body(bootV4)})
	ask := func(c *Client) *table {
		return c.bootstrap(context.Background(), s.client(), ip8, &query{})
	}
	count := func(want int, what string) {
		t.Helper()
		if n := len(s.log()); n != want {
			t.Fatalf("%s: %d downloads, want %d", what, n, want)
		}
	}
	ask(New(Options{Dir: dir, Now: ck.now}))
	count(1, "first")
	if st, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v, %v", st, err)
	}
	ck.add(bootstrapTTL - time.Second)
	c := New(Options{Dir: dir, Now: ck.now})
	if ask(c).lookup(ip8) != "https://rdap.arin.net/registry/" {
		t.Error("table from disk")
	}
	count(1, "from disk")
	ck.add(time.Second)
	ask(c)
	count(2, "expired")

	if err := os.WriteFile(path, []byte(`{"fetched":`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask(New(Options{Dir: dir, Now: ck.now}))
	count(3, "damaged file")

	// A bad download is reported, and neither replaces the file nor is used.
	before, _ := os.ReadFile(path)
	ck.add(bootstrapTTL)
	for _, bad := range []string{"", "<html>", `{"services":[]}`, bootV6, strings.Replace(bootV4, "1.0.0.0/8", "1.0.0/8", 1)} {
		s.set(ianaV4, body(bad))
		var reg model.Registry
		out := New(Options{Dir: dir, Now: ck.now}).RDAP(context.Background(), s.client(), ip8, &reg)
		if out.Status != model.SourceInvalid || out.Detail != DetailBootstrap ||
			!reflect.DeepEqual(out.Attempts, []ipquality.Attempt{{Source: model.SourceRegistry, Status: model.SourceInvalid}}) {
			t.Errorf("%q: %+v", bad, out)
		}
	}
	s.set(ianaV4, redirect("https://example.com/ipv4.json"))
	if out := New(Options{Now: ck.now}).RDAP(context.Background(), s.client(), ip8, &model.Registry{}); out.Status != model.SourceFailed || out.Detail != DetailBootstrap {
		t.Errorf("redirected: %+v", out)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("a bad download replaced the file")
	}
}

func TestNonPublicNotAsked(t *testing.T) {
	s := newServer(t, nil)
	c := New(Options{})
	for _, ip := range []string{
		"0.0.0.0", "10.1.2.3", "100.64.0.1", "127.0.0.1", "169.254.1.1", "172.16.0.1", "192.168.1.1", "192.0.2.1",
		"198.18.0.1", "198.51.100.1", "203.0.113.10", "224.0.0.1", "255.255.255.255", "::ffff:10.0.0.1",
		"::", "::1", "fe80::1", "fe80::1%en0", "fc00::1", "ff02::1", "64:ff9b::808:808", "2001:db8::1", "2001::1", "2002:808:808::1", "3fff::1", "2600::1%en0",
	} {
		var reg model.Registry
		a := netip.MustParseAddr(ip)
		r, q := c.RDAP(context.Background(), s.client(), a, &reg), c.Routing(context.Background(), s.client(), a, &reg)
		if r.Status != model.SourceInvalid || q.Status != model.SourceInvalid || r.Detail != DetailNonPublic || q.Detail != DetailNonPublic ||
			!reflect.DeepEqual(reg, model.Registry{RDAPStatus: model.SourceInvalid, RoutingStatus: model.SourceInvalid, RPKIStatus: model.SourceSkipped}) ||
			r.Attempts != nil || q.Attempts != nil {
			t.Errorf("%s: %+v, %+v, %+v", ip, r, q, reg)
		}
	}
	if out := c.RDAP(context.Background(), s.client(), netip.Addr{}, &model.Registry{}); out.Status != model.SourceInvalid {
		t.Errorf("zero address: %+v", out)
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "2a00:1450::1"} {
		if !ipquality.IsPublic(netip.MustParseAddr(ip)) {
			t.Errorf("%s is public", ip)
		}
	}
	if len(s.log()) != 0 {
		t.Errorf("requests: %q", s.log())
	}
}

func niURL(ip string) string {
	return "https://stat.ripe.net/data/network-info/data.json?resource=" + ip + "&sourceapp=lanflow"
}

func rpkiURL(asn string) string {
	return "https://stat.ripe.net/data/rpki-validation/data.json?prefix=8.8.8.0%2F24&resource=" + asn + "&sourceapp=lanflow"
}

func stat(data string) reply { return body(`{"status":"ok","status_code":200,"data":` + data + `}`) }

func rpkiData(status string) reply {
	return stat(`{"validating_roas":[],"status":"` + status + `","prefix":"8.8.8.0/24"}`)
}

const ni8 = `{"asns":["15169"],"prefix":"8.8.8.0/24"}`

func TestRPKIStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		r            reply
		rpki, status string
		temporary    bool
	}{
		"valid":          {rpkiData("valid"), "valid", model.SourceOK, false},
		"invalid_asn":    {rpkiData("invalid_asn"), "invalid_asn", model.SourceOK, false},
		"invalid_length": {rpkiData("invalid_length"), "invalid_length", model.SourceOK, false},
		"unknown":        {rpkiData("unknown"), "unknown", model.SourceOK, false},
		"new value":      {rpkiData("surprise"), "", model.SourceInvalid, false},
		"no value":       {stat(`{}`), "", model.SourceInvalid, false},
		"other prefix":   {stat(`{"status":"valid","prefix":"8.8.4.0/24"}`), "", model.SourceMismatch, false},
		"outer error":    {body(`{"status":"error","status_code":500,"data":{"status":"valid"}}`), "", model.SourceFailed, true},
		"outer 400":      {body(`{"status":"error","status_code":400,"data":{"status":"valid"}}`), "", model.SourceFailed, false},
		"no envelope":    {body(`{"data":{"status":"valid"}}`), "", model.SourceInvalid, false},
		"timeout":        {reply{hang: true}, "", model.SourceTimeout, true},
		"limited":        {reply{code: 429}, "", model.SourceLimited, false},
		"too large":      {stat(`{"status":"valid","x":"` + strings.Repeat("x", statLimit) + `"}`), "", model.SourceInvalid, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, map[string]reply{niURL("8.8.8.8"): stat(ni8), rpkiURL("15169"): tc.r})
			ck := newClock()
			c := New(Options{Now: ck.now})
			c.statTimeout = 50 * time.Millisecond
			reg := model.Registry{RDAPStatus: "kept"}
			out := c.Routing(context.Background(), s.client(), ip8, &reg)
			want := model.Registry{RDAPStatus: "kept", RoutingStatus: model.SourceOK, RPKIStatus: tc.status, RoutingAt: ck.now(), Prefix: "8.8.8.0/24", Origins: []model.Origin{{ASN: "AS15169", RPKI: tc.rpki}}}
			if !reflect.DeepEqual(reg, want) {
				t.Errorf("registry = %+v", reg)
			}
			if out.Status != model.SourceOK || out.RPKIStatus != tc.status || out.Requests != 2 {
				t.Errorf("outcome = %+v", out)
			}
			validation := ipquality.Attempt{Source: model.SourceRIPEstat, Status: tc.status, Temporary: tc.temporary}
			if tc.status == model.SourceLimited {
				validation.RetryAt = ck.now().Add(15 * time.Minute)
			}
			if !reflect.DeepEqual(out.Attempts, []ipquality.Attempt{{Source: model.SourceRIPEstat, Status: model.SourceOK}, validation}) {
				t.Errorf("attempts = %+v", out.Attempts)
			}
			// The announcement is remembered, a failed validation is not.
			again := 1
			if tc.status == model.SourceOK {
				again = 0
			}
			if out := c.Routing(context.Background(), s.client(), ip8, &reg); out.Requests != again || len(out.Attempts) != again || out.RPKIStatus != tc.status {
				t.Errorf("second time = %+v", out)
			}
		})
	}
}

func TestRoutingAnnouncement(t *testing.T) {
	for name, tc := range map[string]struct {
		r       reply
		status  string
		prefix  string
		origins []string
	}{
		"not announced":   {stat(`{"asns":[],"prefix":""}`), model.SourceOK, "", nil},
		"null prefix":     {stat(`{"asns":[],"prefix":null}`), model.SourceOK, "", nil},
		"host bits":       {stat(`{"asns":[],"prefix":"8.8.8.8/24"}`), model.SourceOK, "8.8.8.0/24", nil},
		"other prefix":    {stat(`{"asns":["15169"],"prefix":"8.8.4.0/24"}`), model.SourceMismatch, "", nil},
		"bad prefix":      {stat(`{"asns":["15169"],"prefix":"x"}`), model.SourceInvalid, "", nil},
		"no fields":       {stat(`{}`), model.SourceInvalid, "", nil},
		"error envelope":  {body(`{"status":"error","status_code":200}`), model.SourceFailed, "", nil},
		"other host":      {redirect("https://example.com/"), model.SourceFailed, "", nil},
		"several origins": {stat(`{"asns":["15169",64500,"64500","AS64501","x",0,"64502"],"prefix":"8.8.8.0/24"}`), model.SourceOK, "8.8.8.0/24", []string{"AS15169:valid", "AS64500:unknown", "AS64501:invalid_asn", "AS64502:"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, map[string]reply{
				niURL("8.8.8.8"): tc.r, rpkiURL("15169"): rpkiData("valid"), rpkiURL("64500"): rpkiData("unknown"), rpkiURL("64501"): rpkiData("invalid_asn"),
			})
			var reg model.Registry
			out := New(Options{}).Routing(context.Background(), s.client(), ip8, &reg)
			var origins []string
			for _, o := range reg.Origins {
				origins = append(origins, o.ASN+":"+o.RPKI)
			}
			if out.Status != tc.status || reg.RoutingStatus != tc.status || reg.Prefix != tc.prefix || !reflect.DeepEqual(origins, tc.origins) {
				t.Errorf("%+v, %+v", out, reg)
			}
			want := model.SourceSkipped
			if tc.origins != nil {
				want = model.SourceOK
			}
			if out.RPKIStatus != want || reg.RPKIStatus != want {
				t.Errorf("RPKI status = %q, %q, want %q", out.RPKIStatus, reg.RPKIStatus, want)
			}
		})
	}
}

func TestMemory(t *testing.T) {
	ck := newClock()
	s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(rdap8), niURL("8.8.8.8"): stat(ni8), rpkiURL("15169"): rpkiData("valid")})
	c := New(Options{Now: ck.now})
	start := ck.now()
	var reg model.Registry
	step := func(what string, rdap, routing int) (Outcome, Outcome) {
		t.Helper()
		reg = model.Registry{}
		a, b := c.RDAP(context.Background(), s.client(), ip8, &reg), c.Routing(context.Background(), s.client(), ip8, &reg)
		if a.Requests != rdap || b.Requests != routing || reg.Name != "GOGL" || len(reg.Origins) != 1 || reg.Origins[0].RPKI != "valid" {
			t.Errorf("%s: %+v, %+v, %+v", what, a, b, reg)
		}
		return a, b
	}
	step("first", 2, 2)
	ck.add(routingTTL - time.Second)
	if a, b := step("remembered", 0, 0); !a.At.Equal(start) || !b.At.Equal(start) || !reg.RDAPAt.Equal(start) || !reg.RoutingAt.Equal(start) ||
		a.Attempts != nil || b.Attempts != nil {
		t.Errorf("from memory: %+v, %+v, %+v", a, b, reg)
	}
	ck.add(time.Second)
	step("after 6 hours", 0, 2)
	ck.add(rdapTTL - routingTTL)
	step("after 7 days", 2, 2) // the bootstrap table has expired as well
	ck.add(-30 * 24 * time.Hour)
	step("clock set back", 2, 2)
}

func TestMemoryLimit(t *testing.T) {
	replies := map[string]reply{}
	for i := range maxAddresses + 1 {
		ip := fmt.Sprintf("8.8.8.%d", i+1)
		replies[niURL(ip)] = stat(`{"asns":[],"prefix":"8.8.8.0/24"}`)
	}
	s := newServer(t, replies)
	c := New(Options{})
	ask := func(i int) int {
		return c.Routing(context.Background(), s.client(), netip.AddrFrom4([4]byte{8, 8, 8, byte(i + 1)}), &model.Registry{}).Requests
	}
	for i := range maxAddresses {
		ask(i)
	}
	ask(0) // now the most recently used
	ask(maxAddresses)
	if len(c.cache) != maxAddresses {
		t.Errorf("%d addresses kept", len(c.cache))
	}
	if ask(0) != 0 || ask(1) != 1 {
		t.Error("the least recently used address should have been dropped")
	}
}

func TestCancel(t *testing.T) {
	s := newServer(t, map[string]reply{ianaV4: {hang: true}, niURL("8.8.8.8"): {hang: true}})
	c := New(Options{})
	ctx, cancel := context.WithCancel(context.Background())
	// Four calls: two hold their source's slot, two wait for it.
	outs := make([]Outcome, 4)
	var wg sync.WaitGroup
	for i := range outs {
		wg.Go(func() {
			var reg model.Registry
			if i%2 == 0 {
				outs[i] = c.RDAP(ctx, s.client(), ip8, &reg)
			} else {
				outs[i] = c.Routing(ctx, s.client(), ip8, &reg)
			}
		})
	}
	for len(s.log()) < 2 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	wg.Wait()
	for i, out := range outs {
		if out.Status != model.SourceCanceled {
			t.Errorf("call %d: %+v", i, out)
		}
	}
	if out := c.RDAP(ctx, s.client(), ip8, &model.Registry{}); out.Status != model.SourceCanceled || out.Requests != 0 {
		t.Errorf("after the stop: %+v", out)
	}
	if n := len(s.log()); n != 2 {
		t.Errorf("%d requests, want 2", n)
	}
}

// TestConcurrent runs both queries on one Registry from several callers;
// the server checks that a source is asked one request at a time.
func TestConcurrent(t *testing.T) {
	s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(rdap8), niURL("8.8.8.8"): stat(ni8), rpkiURL("15169"): rpkiData("valid")})
	c := New(Options{Dir: t.TempDir()})
	var wg sync.WaitGroup
	for range 8 {
		reg := &model.Registry{}
		var both sync.WaitGroup
		both.Go(func() { c.RDAP(context.Background(), s.client(), ip8, reg) })
		both.Go(func() { c.Routing(context.Background(), s.client(), ip8, reg) })
		wg.Go(func() {
			both.Wait()
			if reg.RIR != "ARIN" || reg.Prefix != "8.8.8.0/24" {
				t.Errorf("registry = %+v", reg)
			}
		})
	}
	wg.Wait()
	if n := len(s.log()); n != 4 {
		t.Errorf("%d requests, want 4", n)
	}
}

// TestRDAPContactsNotKept: nothing of a contact is in what is returned or
// remembered.
func TestRDAPContactsNotKept(t *testing.T) {
	s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(rdap8)})
	c := New(Options{})
	var reg model.Registry
	c.RDAP(context.Background(), s.client(), ip8, &reg)
	data, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	all := string(data) + fmt.Sprintf("%+v", *c.cache[ip8])
	for _, s := range []string{"Contact", "Nested", "example.com"} {
		if strings.Contains(all, s) {
			t.Errorf("%q kept: %s", s, all)
		}
	}
}

// sleepClock reads the real clock, monotonic reading included, as it is
// after the computer slept: the wall clock went on, the monotonic one did
// not.
type sleepClock struct{ slept time.Duration }

func (c *sleepClock) now() time.Time {
	t := time.Now()
	// The first word of a time.Time with a monotonic reading holds the wall
	// seconds above 30 bits of nanoseconds.
	*(*uint64)(unsafe.Pointer(&t)) += uint64(c.slept/time.Second) << 30
	return t
}

// TestMemoryAfterSleep: what was remembered expires by the wall clock.
func TestMemoryAfterSleep(t *testing.T) {
	ck := &sleepClock{}
	t0 := ck.now()
	ck.slept = rdapTTL
	if t1 := ck.now(); t1.Sub(t0) > time.Minute || t1.Round(0).Sub(t0.Round(0)) < rdapTTL {
		t.Fatal("the test clock does not behave like a sleep")
	}
	ck.slept = 0

	s := newServer(t, map[string]reply{ianaV4: body(bootV4), arin8: body(rdap8), niURL("8.8.8.8"): stat(ni8), rpkiURL("15169"): rpkiData("valid")})
	c := New(Options{Now: ck.now})
	ask := func(what string, rdap, routing int) {
		t.Helper()
		var reg model.Registry
		a, b := c.RDAP(context.Background(), s.client(), ip8, &reg), c.Routing(context.Background(), s.client(), ip8, &reg)
		if a.Requests != rdap || b.Requests != routing {
			t.Errorf("%s: %d and %d requests, want %d and %d", what, a.Requests, b.Requests, rdap, routing)
		}
	}
	ask("first", 2, 2)
	ask("remembered", 0, 0)
	ck.slept = routingTTL
	ask("6 hours asleep", 0, 2)
	ck.slept = rdapTTL
	ask("7 days asleep", 2, 2) // the bootstrap table has expired as well
}

// TestPauseWhileCached: an announcement from memory is no success of the
// source, so failing validations add up to a pause.
func TestPauseWhileCached(t *testing.T) {
	ck := newClock()
	s := newServer(t, map[string]reply{niURL("8.8.8.8"): stat(ni8), rpkiURL("15169"): {code: 503}})
	c, p := New(Options{Now: ck.now}), ipquality.NewPauses(ck.now)
	for i := 1; i <= 3; i++ {
		out := c.Routing(context.Background(), s.client(), ip8, &model.Registry{})
		p.Settle(append([]ipquality.Attempt{{Source: model.SourceCloudflare, Status: model.SourceOK}}, out.Attempts...))
		if _, paused := p.Paused(model.SourceRIPEstat); paused != (i == 3) {
			t.Errorf("round %d: paused = %v", i, paused)
		}
		ck.add(time.Minute)
	}
}

// TestRoutingUnknownOrigins: a missing or malformed origin list is not the
// same as an empty one. The prefix is kept, the gap shows in RPKIStatus and
// in the completeness, and nothing is remembered.
func TestRoutingUnknownOrigins(t *testing.T) {
	for name, tc := range map[string]struct {
		asns    string
		status  string
		again   int // requests of a second query
		planned int // pieces of evidence, 1 of them obtained
	}{
		"empty list":  {`"asns":[],`, model.SourceSkipped, 0, 1},
		"missing":     {``, model.SourceInvalid, 1, 2},
		"null":        {`"asns":null,`, model.SourceInvalid, 1, 2},
		"a string":    {`"asns":"15169",`, model.SourceInvalid, 1, 2},
		"none usable": {`"asns":["x",0],`, model.SourceInvalid, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, map[string]reply{niURL("8.8.8.8"): stat(`{` + tc.asns + `"prefix":"8.8.8.0/24"}`)})
			c := New(Options{})
			var reg model.Registry
			out := c.Routing(context.Background(), s.client(), ip8, &reg)
			if out.Status != model.SourceOK || reg.RoutingStatus != model.SourceOK || reg.Prefix != "8.8.8.0/24" || reg.Origins != nil {
				t.Errorf("%+v, %+v", out, reg)
			}
			if out.RPKIStatus != tc.status || reg.RPKIStatus != tc.status {
				t.Errorf("RPKI status = %q, %q, want %q", out.RPKIStatus, reg.RPKIStatus, tc.status)
			}
			count := func(r *model.Registry) (int, int) {
				return ipquality.Completeness(ipquality.Plan{Registry: true}, nil, []model.ExitAddress{{Registry: r}})
			}
			v0, p0 := count(&model.Registry{RDAPStatus: model.SourceSkipped, RoutingStatus: model.SourceSkipped})
			v, p := count(&reg)
			if v-v0 != 1 || p-p0 != tc.planned {
				t.Errorf("completeness %d / %d, want 1 / %d", v-v0, p-p0, tc.planned)
			}
			if out := c.Routing(context.Background(), s.client(), ip8, &reg); out.Requests != tc.again {
				t.Errorf("second query: %d requests, want %d", out.Requests, tc.again)
			}
		})
	}
}

// TestLongLists: an abnormal answer does not put thousands of entries into
// the result.
func TestLongLists(t *testing.T) {
	cidrs, asns := `{"v4prefix":"8.8.8.0","length":24}`, `15169`
	for i := range 5000 {
		cidrs = fmt.Sprintf(`{"v4prefix":"9.%d.%d.0","length":24},`, i/256, i%256) + cidrs
		asns += fmt.Sprintf(",%d", 64500+i)
	}
	r, status := parseRDAP([]byte(`{"cidr0_cidrs":[`+cidrs+`]}`), ip8)
	if status != model.SourceOK || r.rng != "8.8.8.0/24" {
		t.Errorf("RDAP: %s, range of %d bytes", status, len(r.rng))
	}
	s := newServer(t, map[string]reply{niURL("8.8.8.8"): stat(`{"asns":[` + asns + `],"prefix":"8.8.8.0/24"}`),
		rpkiURL("15169"): rpkiData("valid"), rpkiURL("64500"): rpkiData("valid"), rpkiURL("64501"): rpkiData("valid")})
	var reg model.Registry
	New(Options{}).Routing(context.Background(), s.client(), ip8, &reg)
	if reg.RoutingStatus != model.SourceOK || len(reg.Origins) != 16 || reg.Origins[0].ASN != "AS15169" {
		t.Errorf("routing: %s, %d origins", reg.RoutingStatus, len(reg.Origins))
	}
}

// TestRDAPAttempts: a bootstrap download that succeeded does not hide the
// failures of the registry, one that failed counts as a failure.
func TestRDAPAttempts(t *testing.T) {
	ck := newClock()
	s := newServer(t, map[string]reply{ianaV4: {code: 503}, arin8: {code: 503}})
	c, p := New(Options{Now: ck.now}), ipquality.NewPauses(ck.now)
	for i := 1; i <= 3; i++ {
		out := c.RDAP(context.Background(), s.client(), ip8, &model.Registry{})
		p.Settle(append([]ipquality.Attempt{{Source: model.SourceCloudflare, Status: model.SourceOK}}, out.Attempts...))
		if _, paused := p.Paused(model.SourceRegistry); paused != (i == 3) {
			t.Errorf("round %d: paused = %v", i, paused)
		}
		s.set(ianaV4, body(bootV4))
	}
	if ok, total := p.Recent(model.SourceRegistry); ok != 0 || total != 3 {
		t.Errorf("recent = %d / %d", ok, total)
	}
}
