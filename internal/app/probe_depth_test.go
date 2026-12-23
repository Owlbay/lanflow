package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/model"
)

const (
	ipC = "2a09:bac1:19c0:28::1f:3"
	ipD = "2606:54c0:7680:8::2a:4"

	hostCF4  = "1.1.1.1"
	hostCF6  = "[2606:4700:4700::1111]"
	hostIANA = "data.iana.org"
	hostRDAP = "rdap.arin.net"
	hostStat = "stat.ripe.net"
)

var (
	familyHosts   = []string{hostCF4, hostCF6}
	registryHosts = []string{hostIANA, hostRDAP, hostStat}
)

func traceOf(ip string) func(string) string {
	return func(string) string { return "ip=" + ip + "\nloc=JP\ncolo=NRT\n" }
}

// lookedUp is what was asked about: addresses of the registry and RIPEstat,
// names of the reverse DNS, and the hosts of the dual-stack test.
type lookedUp struct {
	rdap, stat, ptr, families []string
	dns                       func(name string) string // the answer about a name, nil = ptrAnswer
}

// withRegistry makes st answer for the registries, RIPEstat and the reverse
// DNS too, about any address.
func withRegistry(st *sites) *lookedUp {
	asked := &lookedUp{}
	st.ok[hostCF4] = traceOf(ipA)
	st.answer = func(r *http.Request) string {
		q := r.URL.Query()
		switch {
		case r.URL.Host == hostCF4 && r.URL.Path == "/dns-query" && q.Get("type") == "PTR" && r.Header.Get("Accept") == "application/dns-json":
			name, dns := q.Get("name"), ptrAnswer
			st.set(func(*sites) {
				asked.ptr = append(asked.ptr, name)
				if asked.dns != nil {
					dns = asked.dns
				}
			})
			return dns(name)
		case slices.Contains(familyHosts, r.URL.Host):
			st.set(func(*sites) { asked.families = append(asked.families, r.URL.Host) })
		case r.URL.Host == hostIANA:
			prefix := "0.0.0.0/0"
			if strings.HasSuffix(r.URL.Path, "ipv6.json") {
				prefix = "2000::/3"
			}
			return `{"services":[[["` + prefix + `"],["https://` + hostRDAP + `/registry/"]]]}`
		case r.URL.Host == hostRDAP:
			ip := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			st.set(func(*sites) { asked.rdap = append(asked.rdap, ip) })
			return `{"name":"NET-TEST","handle":"H-1","startAddress":"` + ip + `","endAddress":"` + ip + `"}`
		case strings.Contains(r.URL.Path, "network-info"):
			ip := q.Get("resource")
			st.set(func(*sites) { asked.stat = append(asked.stat, ip) })
			return fmt.Sprintf(`{"status":"ok","data":{"prefix":"%s","asns":["20473","64500"]}}`, hostPrefix(ip))
		case strings.Contains(r.URL.Path, "rpki-validation"):
			status := "valid"
			if q.Get("resource") == "64500" {
				status = "unknown"
			}
			return `{"status":"ok","data":{"status":"` + status + `","prefix":"` + q.Get("prefix") + `"}}`
		}
		return ""
	}
	return asked
}

func hostPrefix(ip string) netip.Prefix {
	a := netip.MustParseAddr(ip)
	return netip.PrefixFrom(a, a.BitLen())
}

// directSites is deps.directProbe with a client that leads to st.
func directSites(st *sites) func(context.Context, time.Duration) (*http.Client, error) {
	return func(context.Context, time.Duration) (*http.Client, error) { return st.client(), nil }
}

// dnsJSON is an answer of DNS over HTTPS; each record is "owner type data".
func dnsJSON(status int, name string, records ...string) string {
	var answer []string
	for _, r := range records {
		f := strings.SplitN(r, " ", 3)
		answer = append(answer, fmt.Sprintf(`{"name":%q,"type":%s,"TTL":300,"data":%q}`, f[0], f[1], f[2]))
	}
	out := fmt.Sprintf(`{"Status":%d,"TC":false,"RD":true,"RA":true,"AD":false,"CD":false,"Question":[{"name":%q,"type":12}]`, status, name)
	if len(answer) > 0 {
		out += `,"Answer":[` + strings.Join(answer, ",") + `]`
	}
	return out + "}"
}

func ptrAnswer(name string) string { return dnsJSON(0, name, name+" 12 a.static.example.com.") }

func addressOf(t *testing.T, rep model.IPReport, ip string) model.ExitAddress {
	t.Helper()
	for _, a := range rep.Addresses {
		if a.IP == ip {
			return a
		}
	}
	t.Fatalf("no address %s in %+v", ip, rep.Addresses)
	return model.ExitAddress{}
}

// Every lookup takes the run's own path (any other client fails), and all
// of it lands in the report.
func TestProbeDepth(t *testing.T) {
	for _, target := range []string{node, model.ProbeDirect} {
		t.Run(target, func(t *testing.T) {
			st := newSites()
			asked := withRegistry(st)
			h := probeHarness(t, st)
			if target == model.ProbeDirect {
				h.s.d.httpVia = func(int, time.Duration) *http.Client { return failingClient() }
				h.s.d.directProbe = directSites(st)
			}
			startCore(t, h)
			rep, _ := probeAll(t, h, target)
			for _, host := range slices.Concat(familyHosts, registryHosts) {
				if len(st.asked(false, host)) == 0 {
					t.Errorf("%s was not asked over the run's path", host)
				}
			}
			if !slices.Equal(asked.rdap, []string{ipA}) || !slices.Equal(asked.stat, []string{ipA}) {
				t.Errorf("looked up %+v", asked)
			}
			reg := addressOf(t, rep, ipA).Registry
			if reg == nil {
				t.Fatal("no registry data")
			}
			if reg.RDAPStatus != model.SourceOK || reg.RIR != "ARIN" || reg.Name != "NET-TEST" || reg.Range != ipA+"/32" || reg.RDAPAt.IsZero() {
				t.Errorf("registration = %+v", reg)
			}
			if want := []model.Origin{{ASN: "AS20473", RPKI: "valid"}, {ASN: "AS64500", RPKI: "unknown"}}; reg.RoutingStatus != model.SourceOK || reg.RPKIStatus != model.SourceOK || reg.Prefix != ipA+"/32" || !slices.Equal(reg.Origins, want) || reg.RoutingAt.IsZero() {
				t.Errorf("routing = %+v", reg)
			}
			if reg.PTRStatus != model.SourceOK || !slices.Equal(reg.PTR, []string{"a.static.example.com"}) || !slices.Contains(rep.Addresses[0].Hints, model.HintStatic) {
				t.Errorf("reverse DNS = %+v, hints %q", reg, rep.Addresses[0].Hints)
			}
			if !slices.Equal(asked.ptr, []string{"38.211.76.45.in-addr.arpa"}) {
				t.Errorf("PTR asked %q", asked.ptr)
			}
			for _, source := range []string{model.SourceCloudflare4, model.SourceRegistry, model.SourceRIPEstat, model.SourcePTR} {
				if f := factOf(rep, source); f.Status != model.SourceOK || f.Millis == 0 || f.RecentOK == 0 || f.RecentOK != f.RecentTotal {
					t.Errorf("%s = %+v", source, f)
				}
			}
			// address, place, ASN, kind, region, two scores, RDAP, routing, RPKI, PTR
			if rep.Valid != 11 || rep.Planned != 11 {
				t.Errorf("completeness = %d / %d", rep.Valid, rep.Planned)
			}

			// Asked again, the registry and RIPEstat answer from memory.
			at := reg.RDAPAt
			st.asked(true)
			rep, _ = probeAll(t, h, target)
			if got := st.asked(false, registryHosts...); len(got) != 0 {
				t.Errorf("asked again: %q", got)
			}
			if f, reg := factOf(rep, model.SourceRegistry), rep.Addresses[0].Registry; f.Status != model.SourceOK || f.Millis != 0 || f.RecentTotal != 1 || !reg.RDAPAt.Equal(at) || len(reg.Origins) != 2 {
				t.Errorf("from memory: %+v, %+v", f, reg)
			}
		})
	}
}

// The direct exit is looked up in full without the core too.
func TestProbeDepthWithoutCore(t *testing.T) {
	st := newSites()
	asked := withRegistry(st)
	h := probeHarness(t, st)
	h.s.d.directProbe = directSites(st)
	rep, _ := probeAll(t, h, model.ProbeDirect)
	reg := addressOf(t, rep, ipA).Registry
	if reg == nil || reg.PTRStatus != model.SourceOK || len(reg.PTR) != 1 || reg.RDAPStatus != model.SourceOK || factOf(rep, model.SourcePTR).Status != model.SourceOK || len(asked.ptr) != 1 {
		t.Errorf("registry = %+v, asked %+v", reg, asked)
	}
	if rep.Valid != 11 || rep.Planned != 11 {
		t.Errorf("completeness = %d / %d", rep.Valid, rep.Planned)
	}
}

// What the reverse DNS can answer. Only names of the address asked about are
// taken, and only what can be a host name.
func TestProbeDepthReverseDNS(t *testing.T) {
	const name = "38.211.76.45.in-addr.arpa"
	long := strings.Repeat("a", 63) + "."
	for _, c := range []struct {
		name   string
		answer string // "" = HTTP 403
		status string
		want   []string
	}{
		{"names", dnsJSON(0, name, name+" 12 a.example.com.", name+". 12 b_1.example.com", name+" 12 a.example.com."), model.SourceOK, []string{"a.example.com", "b_1.example.com"}},
		{"no record", dnsJSON(0, name), model.SourceOK, nil},
		{"no such name", dnsJSON(3, name), model.SourceOK, nil},
		{"a delegated block", dnsJSON(0, name, name+" 5 38.32-63.211.76.45.in-addr.arpa.", "38.32-63.211.76.45.IN-ADDR.arpa 12 a.example.com."), model.SourceOK, []string{"a.example.com"}},
		{"about another name", dnsJSON(0, name, "1.0.0.127.in-addr.arpa 12 x.example.com.", "z.example 5 y.example.", "y.example 12 y.example.com."), model.SourceOK, nil},
		{"CNAMEs in a circle", dnsJSON(0, name, name+" 5 a.example.", "a.example 5 "+name+"."), model.SourceOK, nil},
		{"other types", dnsJSON(0, name, name+" 16 text.example.com", name+" 1 192.0.2.1"), model.SourceOK, nil},
		{"no host names", dnsJSON(0, name, name+" 12 bad\nname.", name+" 12 a b.example.", name+" 12 <b>.example.", name+" 12 例子.example.", name+" 12 a..example.", name+" 12 .",
			name+" 12 "+strings.Repeat("a", 64)+".example.", name+" 12 "+long+long+long+long+"com."), model.SourceOK, nil},
		{"the resolver failed", dnsJSON(2, name), model.SourceFailed, nil},
		{"no status", `{"Answer":[]}`, model.SourceInvalid, nil},
		{"a web page", "<html>", model.SourceInvalid, nil},
		{"too long", dnsJSON(0, name, name+" 12 a.example.com.") + strings.Repeat(" ", 64<<10), model.SourceInvalid, nil},
		{"refused", "", model.SourceRefused, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			asked := withRegistry(st)
			asked.dns = func(string) string { return c.answer }
			st.ok[hostCF4] = nil
			h := probeHarness(t, st)
			startCore(t, h)
			rep, _ := probeAll(t, h, node)
			reg := addressOf(t, rep, ipA).Registry
			if reg.PTRStatus != c.status || !slices.Equal(reg.PTR, c.want) || factOf(rep, model.SourcePTR).Status != c.status || len(asked.ptr) != 1 {
				t.Errorf("PTR %s %q, source %+v, asked %q", reg.PTRStatus, reg.PTR, factOf(rep, model.SourcePTR), asked.ptr)
			}
		})
	}
}

// The lookups end after 30 seconds however slow the sources are: what was
// found stays, what was out is a timeout, which is not held against the
// source.
func TestProbeDepthTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSites()
		asked := withRegistry(st)
		st.ok[hostCF6] = traceOf(ipD)
		st.hold = func(r *http.Request) {
			if r.URL.Host == hostStat {
				select {
				case <-time.After(9 * time.Second): // an answer within its own limit
				case <-r.Context().Done():
				}
			}
		}
		h := probeHarness(t, st)
		startCore(t, h)
		began := time.Now()
		if err := h.s.ProbeAll(node, ""); err != nil {
			t.Fatal(err)
		}
		for h.s.Probe().Run.Running && time.Since(began) < 2*time.Minute {
			time.Sleep(100 * time.Millisecond)
		}
		if took := time.Since(began); took < 30*time.Second || took > 31*time.Second {
			t.Errorf("the run took %v", took)
		}
		rep := h.s.Probe().IP[node]
		a, d := addressOf(t, rep, ipA).Registry, addressOf(t, rep, ipD).Registry
		// 9 s the prefix, 18 s and 27 s its two origins, then the next address.
		if a.RoutingStatus != model.SourceOK || a.RPKIStatus != model.SourceOK || len(a.Origins) != 2 || a.RDAPStatus != model.SourceOK || a.PTRStatus != model.SourceOK {
			t.Errorf("first address = %+v", a)
		}
		if d.RoutingStatus != model.SourceTimeout || d.RDAPStatus != model.SourceOK || d.PTRStatus != model.SourceOK {
			t.Errorf("second address = %+v", d)
		}
		if f := factOf(rep, model.SourceRIPEstat); f.Status != model.SourceTimeout || f.RecentOK != 3 || f.RecentTotal != 3 {
			t.Errorf("RIPEstat = %+v", f)
		}
		for _, f := range rep.Sources {
			if f.Status == model.SourcePending || f.Status == model.SourceCanceled {
				t.Errorf("%s = %s", f.Source, f.Status)
			}
		}
		if len(asked.stat) != 1 { // the second was cut before its answer
			t.Errorf("RIPEstat answered about %q", asked.stat)
		}
	})
}

// A source's own timeouts within the limit do count.
func TestProbeDepthOwnTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := newSites()
		withRegistry(st)
		st.hold = func(r *http.Request) {
			if r.URL.Host == hostStat {
				<-r.Context().Done()
			}
		}
		h := probeHarness(t, st)
		startCore(t, h)
		if err := h.s.ProbeAll(node, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Second)
		rep := h.s.Probe().IP[node]
		if f := factOf(rep, model.SourceRIPEstat); rep.Running || f.Status != model.SourceTimeout || f.RecentOK != 0 || f.RecentTotal != 1 {
			t.Errorf("RIPEstat = %+v", f)
		}
	})
}

// The certificate has to be the one of the address asked, which has no name.
func TestReverseDNSCertificate(t *testing.T) {
	for ip, want := range map[string]string{"1.1.1.1": model.SourceOK, "1.0.0.1": model.SourceFailed} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP(ip)}}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, ptrAnswer(r.URL.Query().Get("name")))
		}))
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
		srv.StartTLS()
		defer srv.Close()
		roots := x509.NewCertPool()
		roots.AddCert(cert)
		client := &http.Client{Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{RootCAs: roots},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
			},
		}}
		h := newHarness(t, nil)
		var reg model.Registry
		if out := h.s.reverseDNS(t.Context(), client, netip.MustParseAddr(ipA), &reg); out.Status != want || reg.PTRStatus != want {
			t.Errorf("certificate for %s: %+v, %+v", ip, out, reg)
		}
	}
}

// Of any number of addresses the primary one and the first one of the other
// family are looked up, also when only the dual-stack test sees that one,
// which then has a block of its own.
func TestProbeDepthTwoAddresses(t *testing.T) {
	for _, c := range []struct {
		name         string
		trace, query string // what Cloudflare and IPQuery see
		pure, v6     string // IPPure, Cloudflare over IPv6
		want         []string
	}{
		{"four addresses", ipA, ipB, ipC, ipD, []string{ipA, ipC}},
		{"the other family from the dual-stack test", ipA, ipB, ipA, ipD, []string{ipA, ipD}},
		{"IPv6 first", ipC, ipD, ipB, ipD, []string{ipC, ipB}}, // IPPure ranks before the dual-stack test
		{"one family", ipA, ipB, ipA, "", []string{ipA}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			asked := withRegistry(st)
			st.ok[hostCF] = traceOf(c.trace)
			st.ok[hostQuery] = func(string) string { return `{"ip":"` + c.query + `"}` }
			st.ok[hostIPPure] = func(string) string { return `{"ip":"` + c.pure + `"}` }
			st.ok[hostCF4] = traceOf(ipA)
			if c.v6 != "" {
				st.ok[hostCF6] = traceOf(c.v6)
			}
			h := probeHarness(t, st)
			startCore(t, h)
			rep, _ := probeAll(t, h, node)
			want := c.want
			if !slices.Equal(asked.rdap, want) || !slices.Equal(asked.stat, want) || len(asked.ptr) != len(want) {
				t.Errorf("looked up %+v, PTR %q, want %q", asked, asked.ptr, want)
			}
			for _, a := range rep.Addresses {
				if (a.Registry != nil) != slices.Contains(want, a.IP) {
					t.Errorf("%s: registry %+v", a.IP, a.Registry)
				}
			}
			if c.v6 != "" {
				if a := addressOf(t, rep, c.v6); !slices.Contains(a.SeenBy, model.SourceCloudflare6) {
					t.Errorf("IPv6 = %+v", a)
				}
			}
		})
	}
}

// What is turned off is not asked, and does not count as missing.
func TestProbeDepthOff(t *testing.T) {
	for _, c := range []struct{ registry, families bool }{{false, true}, {true, false}, {false, false}} {
		st := newSites()
		asked := withRegistry(st)
		h := probeHarness(t, st)
		set := h.s.Settings()
		set.Probe.Registry, set.Probe.DualStack = c.registry, c.families
		if err := h.s.SaveSettings(set); err != nil {
			t.Fatal(err)
		}
		startCore(t, h)
		rep, _ := probeAll(t, h, node)
		if got := st.asked(false, registryHosts...); (len(got) > 0) != c.registry || (len(asked.ptr) > 0) != c.registry {
			t.Errorf("%+v: asked %q, PTR %q", c, got, asked.ptr)
		}
		if (len(asked.families) > 0) != c.families || !c.registry && !c.families && len(st.asked(false, familyHosts...)) > 0 {
			t.Errorf("%+v: asked %q", c, asked.families)
		}
		for source, on := range map[string]bool{
			model.SourceRegistry: c.registry, model.SourceRIPEstat: c.registry, model.SourcePTR: c.registry,
			model.SourceCloudflare4: c.families, model.SourceCloudflare6: c.families,
		} {
			if f := factOf(rep, source); (f.Status == model.SourceOff) == on {
				t.Errorf("%+v: %s = %+v", c, source, f)
			}
		}
		planned := 7
		if c.registry {
			planned = 11
		}
		if (rep.Addresses[0].Registry != nil) != c.registry || rep.Planned != planned {
			t.Errorf("%+v: registry %+v, planned %d", c, rep.Addresses[0].Registry, rep.Planned)
		}
	}
}

// A stop during the lookups: nothing more is asked, what was found stays,
// what was out is marked canceled.
func TestProbeDepthStop(t *testing.T) {
	st := newSites()
	withRegistry(st)
	h := probeHarness(t, st)
	startCore(t, h)
	st.hold = func(r *http.Request) {
		if !slices.Contains(addressHosts, r.URL.Host) && r.URL.Path != "/dns-query" {
			<-r.Context().Done()
		}
	}
	if err := h.s.ProbeAll(node, ""); err != nil {
		t.Fatal(err)
	}
	out := slices.Concat(familyHosts, []string{hostCF4, hostIANA, hostStat}) // Cloudflare's IPv4 address also for the reverse DNS
	if !waitFor(func() bool { return len(st.asked(false, out...)) == len(out) }) {
		t.Fatalf("asked %q", st.asked(false))
	}
	waitProbe(t, h.s, func(p model.ProbeState) bool {
		a := p.IP[node].Addresses
		return len(a) == 1 && a[0].Registry != nil && a[0].Registry.PTRStatus == model.SourceOK
	})
	held := h.s.Probe().IP[node].Addresses[0].Registry
	_ = h.s.StopProbe()
	rep := h.s.Probe().IP[node]
	reg := rep.Addresses[0].Registry
	if rep.Running || rep.Error != "" || reg.RDAPStatus != model.SourceCanceled || reg.RoutingStatus != model.SourceCanceled || reg.RPKIStatus != model.SourceCanceled || reg.PTRStatus != model.SourceOK {
		t.Errorf("stopped: %+v, registry %+v", rep, reg)
	}
	if held.RDAPStatus != model.SourcePending {
		t.Error("what a reader holds was changed")
	}
	for _, source := range []string{model.SourceCloudflare4, model.SourceCloudflare6, model.SourceRegistry, model.SourceRIPEstat} {
		if f := factOf(rep, source); f.Status != model.SourceCanceled {
			t.Errorf("%s = %+v", source, f)
		}
	}
	rep = waitRuns(t, h).IP[node]
	if got := st.asked(false, slices.Concat(familyHosts, registryHosts)...); len(got) != len(out) {
		t.Errorf("asked after the stop: %q", got)
	}
	if rep.Addresses[0].Registry.RDAPStatus != model.SourceCanceled {
		t.Errorf("a late answer was taken: %+v", rep.Addresses[0].Registry)
	}
	if _, total := h.s.pauses.Recent(model.SourceRegistry); total != 0 {
		t.Error("the canceled request counts")
	}
}

// A source that answers 429 is not asked about the second address, nor in
// the next run; a failed validation leaves the routing in place.
func TestProbeDepthFailures(t *testing.T) {
	st := newSites()
	asked := withRegistry(st)
	st.ok[hostCF6] = traceOf(ipD)
	st.fail[hostStat] = 429
	h := probeHarness(t, st)
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	if got := st.asked(true, hostStat); len(got) != 1 {
		t.Errorf("RIPEstat was asked %d times", len(got))
	}
	a, d := addressOf(t, rep, ipA).Registry, addressOf(t, rep, ipD).Registry
	if a.RoutingStatus != model.SourceLimited || d.RoutingStatus != model.SourcePaused || a.RDAPStatus != model.SourceOK || d.RDAPStatus != model.SourceOK || len(asked.rdap) != 2 {
		t.Errorf("registry = %+v, %+v", a, d)
	}
	if f := factOf(rep, model.SourceRIPEstat); f.Status != model.SourceLimited || f.RetryAt.IsZero() {
		t.Errorf("RIPEstat = %+v", f)
	}
	rep, _ = probeAll(t, h, node)
	if f := factOf(rep, model.SourceRIPEstat); f.Status != model.SourcePaused || f.RetryAt.IsZero() || f.Millis != 0 || len(st.asked(true, hostStat)) != 0 {
		t.Errorf("paused: %+v", f)
	}

	st = newSites()
	withRegistry(st).dns = func(name string) string { return dnsJSON(3, name) }
	ok := st.answer
	st.answer = func(r *http.Request) string {
		if strings.Contains(r.URL.Path, "rpki-validation") {
			return "<html>"
		}
		return ok(r)
	}
	h = probeHarness(t, st)
	startCore(t, h)
	rep, _ = probeAll(t, h, node)
	reg := addressOf(t, rep, ipA).Registry
	if reg.RoutingStatus != model.SourceOK || reg.Prefix == "" || reg.RPKIStatus != model.SourceInvalid || factOf(rep, model.SourceRIPEstat).Status != model.SourceInvalid {
		t.Errorf("registry = %+v", reg)
	}
	if reg.PTRStatus != model.SourceOK || len(reg.PTR) != 0 {
		t.Errorf("no such name: %+v", reg)
	}
}

// The primary address is compared with the other exits checked in this run
// of the program, whichever was checked first.
func TestProbeComparesExits(t *testing.T) {
	st := newSites()
	h := probeHarness(t, st)
	h.loc.note = "名称为日本，实测出口在香港"
	h.s.d.directProbe = directSites(st)
	startCore(t, h)
	rep, _ := probeAll(t, h, node)
	if len(rep.SameExit) != 0 || rep.DirectSame != nil || rep.PathNote != h.loc.note {
		t.Errorf("alone: same as %q, direct %v, path %q", rep.SameExit, rep.DirectSame, rep.PathNote)
	}
	probeAll(t, h, "香港 01")
	st.set(func(st *sites) {
		for _, host := range []string{hostCF, hostQuery, hostIPPure} {
			st.ok[host] = nil
		}
		st.ok[hostCF] = traceOf(ipB)
	})
	probeAll(t, h, "美国 05")
	probeAll(t, h, model.ProbeDirect)
	p := h.s.Probe()
	for exit, want := range map[string]struct {
		same   []string
		direct *bool
	}{
		node:              {[]string{"香港 01"}, new(false)},
		"香港 01":           {[]string{node}, new(false)},
		"美国 05":           {nil, new(true)},
		model.ProbeDirect: {[]string{"美国 05"}, nil},
	} {
		rep := p.IP[exit]
		if !slices.Equal(rep.SameExit, want.same) || (rep.DirectSame == nil) != (want.direct == nil) || rep.DirectSame != nil && *rep.DirectSame != *want.direct {
			t.Errorf("%s: same as %q, direct %v", exit, rep.SameExit, rep.DirectSame)
		}
	}
	if p.IP[model.ProbeDirect].PathNote != "" {
		t.Error("the direct exit has a path")
	}
}

// The primary address differs from the direct one only when the direct
// connection was seen from an address of the same family: one that was not
// obtained proves nothing.
func TestProbeDirectSameFamily(t *testing.T) {
	const v6, v6b = "2606:54c0:7680:8::2a:4", "2606:54c0:7680:8::2a:5"
	for _, c := range []struct {
		name   string
		direct []string
		ip     string
		want   *bool
	}{
		{"the same", []string{ipA}, ipA, new(true)},
		{"the same, not the first", []string{v6, ipA}, ipA, new(true)},
		{"another of the family", []string{ipB}, ipA, new(false)},
		{"another of the family, not the first", []string{v6, ipB}, ipA, new(false)},
		{"another IPv6", []string{v6b, ipA}, v6, new(false)},
		{"no IPv4 seen", []string{v6}, ipA, nil},
		{"no IPv6 seen", []string{ipA}, v6, nil},
		{"not checked", nil, ipA, nil},
	} {
		p := probeState{addrs: map[string][]string{model.ProbeDirect: c.direct}}
		rep := model.IPReport{Target: node, Addresses: []model.ExitAddress{{IP: c.ip}}}
		p.compare(&rep)
		if got := rep.DirectSame; (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: direct %q, exit %s: got %v", c.name, c.direct, c.ip, got)
		}
	}
}

// The direct address belongs to the network it was measured in: after a
// change or a wake there is nothing to compare with until the direct
// connection is checked again and answers.
func TestProbeForgetsDirectAddress(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(n *netHarness)
		kept bool
	}{
		{"another network", func(n *netHarness) {
			n.set(func(n *netHarness) { n.info.Gateway, n.ifaces = "10.0.0.1", map[string]string{"en0": "10.0.0.7/24"} })
			n.s.NetworkChanged()
			n.s.runPendingRecheck()
		}, false},
		{"wake", func(n *netHarness) { n.s.recheckFor([]string{srcWake}) }, false},
		{"an event without a change", func(n *netHarness) { n.s.NetworkChanged(); n.s.runPendingRecheck() }, true},
		{"another mode", func(n *netHarness) { _ = n.s.SetMode(model.ModeGlobal) }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newSites()
			n, from := newNetHarness(t), probeHarness(t, st)
			n.s.d.httpVia, n.s.d.httpDirect, n.s.d.httpDirect6 = from.s.d.httpVia, from.s.d.httpDirect, from.s.d.httpDirect6
			n.s.d.appDNS, n.s.d.stun, n.s.d.directProbe = from.s.d.appDNS, from.s.d.stun, directSites(st)
			startCore(t, n.harness)
			probeAll(t, n.harness, model.ProbeDirect)
			if rep, _ := probeAll(t, n.harness, node); rep.DirectSame == nil || !*rep.DirectSame {
				t.Fatalf("before: %v", rep.DirectSame)
			}
			c.do(n)
			same := func() *bool { return n.s.Probe().IP[node].DirectSame }
			if got := same(); (got != nil) != c.kept {
				t.Fatalf("after: %v", got)
			}
			if c.kept {
				return
			}
			if rep, _ := probeAll(t, n.harness, node); rep.DirectSame != nil {
				t.Errorf("a node checked in the new network: %v", *rep.DirectSame)
			}
			st.set(func(st *sites) {
				for _, host := range addressHosts {
					st.fail[host] = errors.New("down")
				}
			})
			probeAll(t, n.harness, model.ProbeDirect)
			if got := same(); got != nil {
				t.Errorf("the direct check failed: %v", *got)
			}
			st.set(func(st *sites) {
				clear(st.fail)
				st.ok[hostCF], st.ok[hostQuery], st.ok[hostIPPure] = traceOf(ipB), nil, nil
			})
			probeAll(t, n.harness, model.ProbeDirect)
			if got := same(); got == nil || *got {
				t.Errorf("the direct check answered: %v", got)
			}
		})
	}
}

// The requests are timed, and say whether they went through a node.
func TestProbeTiming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, traceOK("")) }))
	defer srv.Close()
	h := newHarness(t, nil)
	for _, target := range []string{node, model.ProbeDirect} {
		r := &probeRun{target: target, ctx: t.Context()}
		f, _ := h.s.ask(r, &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, model.SourceCloudflare, srv.URL, time.Second)
		if tm := f.Timing; f.Status != model.SourceOK || tm == nil || tm.ViaNode != (target == node) || tm.Setup == 0 || tm.FirstByte == 0 || tm.Total == 0 {
			t.Errorf("%s: %+v, timing %+v", target, f, tm)
		}
	}
}

func TestReverseName(t *testing.T) {
	for ip, want := range map[string]string{
		"45.76.211.38":        "38.211.76.45.in-addr.arpa",
		"::ffff:45.76.211.38": "38.211.76.45.in-addr.arpa",
		"2001:db8::567:89ab":  "b.a.9.8.7.6.5.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2.ip6.arpa",
	} {
		if got := reverseName(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: %s", ip, got)
		}
	}
}

// The addresses a lookup is about never reach Lanflow's log.
func TestProbeDepthLog(t *testing.T) {
	st := newSites()
	withRegistry(st)
	st.fail[hostStat], st.fail[hostCF4] = errors.New("refused"), errors.New("refused")
	h := probeHarness(t, st)
	startCore(t, h)
	probeAll(t, h, node)
	for _, l := range h.s.AppLogs() {
		if strings.Contains(l.Payload, ipA) || strings.Contains(l.Payload, "in-addr.arpa") || strings.Contains(l.Payload, node) {
			t.Errorf("logged %q", l.Payload)
		}
	}
}
