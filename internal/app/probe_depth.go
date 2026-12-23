package app

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/ipquality"
	"lanflow/internal/ipregistry"
	"lanflow/internal/model"
)

// What a run looks into after it asked for the exit's address, side by side
// with the services: which address the exit has over IPv4 and over IPv6, and what
// the registry, the routing and the reverse DNS say about it. All requests
// take the run's one path: asked past the exit, a registry would see this
// machine's address together with the one it is asked about. The same goes
// for the reverse DNS, which the core's resolver would ask from here; it is
// asked of Cloudflare instead, over HTTPS.
//
// Registration, routing and reverse DNS are asked about two addresses at
// most: the primary one and the first one of the other family. All of it
// takes probeDepthTimeout at most.

const (
	// Cloudflare by address, so that the client has no choice of family. Its
	// certificate names the addresses.
	trace4URL = "https://1.1.1.1/cdn-cgi/trace"
	trace6URL = "https://[2606:4700:4700::1111]/cdn-cgi/trace"
	dnsURL    = "https://1.1.1.1/dns-query"

	// ipIntelDir, in the cache directory, holds what is downloaded about
	// networks: the registries' bootstrap tables, the lists of
	// probe_lists.go.
	ipIntelDir = "ipintel"

	dnsTypeCNAME  = 5
	dnsTypePTR    = 12
	dnsNoSuchName = 3
	maxPTRNames   = 16
)

// publicAddr reports whether addr may be sent to an outside lookup.
func (s *Service) publicAddr(addr netip.Addr) bool {
	if s.probePublic != nil {
		return s.probePublic(addr)
	}
	return ipquality.IsPublic(addr)
}

// probeDepth runs all of it and returns when the last request is over. The
// dual-stack test needs no part in the time limit: its two requests start at
// once and have a shorter one each.
func (s *Service) probeDepth(r *probeRun, client *http.Client) {
	ctx, cancel := context.WithTimeout(r.ctx, probeDepthTimeout)
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	families := make(chan struct{})
	wg.Go(func() {
		defer close(families)
		if r.set.DualStack {
			s.probeFamilies(r, client)
		}
	})
	if r.set.Registry {
		s.probeRegistry(ctx, r, client, families)
	}
}

// probeFamilies asks Cloudflare over IPv4 and over IPv6.
func (s *Service) probeFamilies(r *probeRun, client *http.Client) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for source, url := range map[string]string{model.SourceCloudflare4: trace4URL, model.SourceCloudflare6: trace6URL} {
		wg.Go(func() {
			if r.ctx.Err() != nil {
				return
			}
			f, _ := s.ask(r, client, source, url, echoTimeout)
			s.addFact(r, f)
		})
	}
}

// ---- registration, routing, reverse DNS ----

// lookup is one source that is asked about addresses.
type lookup struct {
	source string
	ask    func(addr netip.Addr, got *model.Registry) ipregistry.Outcome
	take   func(to *model.Registry, got model.Registry) // copies the source's own fields
}

// probeRegistry asks the three sources side by side, each about one address
// after the other, until ctx ends. families is closed once the addresses are
// all known.
func (s *Service) probeRegistry(ctx context.Context, r *probeRun, client *http.Client, families <-chan struct{}) {
	ips := r.addresses()
	if len(ips) == 0 {
		<-families // may find what the other sources did not
		if ips = r.addresses(); len(ips) == 0 {
			return
		}
	}
	first, err := netip.ParseAddr(ips[0])
	if err != nil {
		return
	}
	s.updateRegistry(r, first, openRegistry)
	second := sync.OnceValue(func() netip.Addr {
		a := r.otherFamily(first)
		if !a.IsValid() {
			<-families
			a = r.otherFamily(first)
		}
		if a.IsValid() {
			s.updateRegistry(r, a, openRegistry)
		}
		return a
	})
	addrs := func(yield func(netip.Addr) bool) {
		if yield(first) {
			if a := second(); a.IsValid() {
				yield(a)
			}
		}
	}

	var wg sync.WaitGroup
	defer wg.Wait()
	for _, l := range []lookup{
		{model.SourceRegistry, func(addr netip.Addr, got *model.Registry) ipregistry.Outcome {
			return s.registry.RDAP(ctx, client, addr, got)
		}, takeRDAP},
		{model.SourceRIPEstat, func(addr netip.Addr, got *model.Registry) ipregistry.Outcome {
			return s.registry.Routing(ctx, client, addr, got)
		}, takeRouting},
		{model.SourcePTR, func(addr netip.Addr, got *model.Registry) ipregistry.Outcome {
			return s.reverseDNS(ctx, client, addr, got)
		}, takePTR},
	} {
		wg.Go(func() { s.runLookup(ctx, r, l, addrs) })
	}
}

// otherFamily is the first address of r that is not of first's family, the
// zero Addr when there is none.
func (r *probeRun) otherFamily(first netip.Addr) netip.Addr {
	for _, ip := range r.addresses() {
		if a, err := netip.ParseAddr(ip); err == nil && a.Is4() != first.Is4() {
			return a
		}
	}
	return netip.Addr{}
}

// runLookup asks l about addrs. What it says about an address is published
// at once, the source's own line when it is done. When the time of ctx is up
// the lookups that are left send nothing and are timeouts; only the end of
// the run itself leaves them open, for endProbe to close.
func (s *Service) runLookup(ctx context.Context, r *probeRun, l lookup, addrs iter.Seq[netip.Addr]) {
	f := s.sourceFact(l.source, model.SourceSkipped)
	var limited time.Time // answered 429 in this run: until when to leave it alone
	for addr := range addrs {
		if r.ctx.Err() != nil {
			return
		}
		var got model.Registry
		var out ipregistry.Outcome
		status, retryAt := model.SourcePaused, limited
		until, paused := s.pauses.Paused(l.source)
		switch {
		case paused:
			retryAt = until
		case limited.After(s.d.now()):
		default:
			out = l.ask(addr, &got)
			made := out.Attempts
			if n := len(made); n > 0 && made[n-1].Status == model.SourceTimeout && ctx.Err() != nil {
				made = made[:n-1] // cut by the limit of them all, not slow by itself
			}
			s.noteAttempts(r, made)
			status, retryAt = lookupStatus(out), time.Time{}
			for _, a := range out.Attempts {
				if a.Status == model.SourceLimited {
					limited, retryAt = a.RetryAt, a.RetryAt
				}
			}
		}
		if status == model.SourcePaused {
			got = model.Registry{RDAPStatus: status, RoutingStatus: status, RPKIStatus: model.SourceSkipped, PTRStatus: status}
		}
		s.updateRegistry(r, addr, func(reg *model.Registry) { l.take(reg, got) })

		// One line for both addresses: the first failure, else what worked.
		if out.Requests > 0 {
			f.Millis += max(out.Millis, 1) // 0 means that no request was made
		}
		if f.Status == model.SourceSkipped || f.Status == model.SourceOK && status != model.SourceSkipped {
			f.Status, f.Detail, f.RetryAt = status, lookupDetail(out.Detail), retryAt
		}
	}
	s.addFact(r, f)
}

// lookupStatus is how the source did. A validation (RPKI) that failed is a
// failure of the source although the routing is known.
func lookupStatus(out ipregistry.Outcome) string {
	if out.Status == model.SourceOK && out.RPKIStatus != "" && out.RPKIStatus != model.SourceSkipped {
		return out.RPKIStatus
	}
	return out.Status
}

// lookupDetail puts an ipregistry.Detail* into words.
func lookupDetail(detail string) string {
	switch detail {
	case ipregistry.DetailNoRegistry:
		return i18n.T("没有登记机构负责这个地址")
	case ipregistry.DetailUnlistedRegistry:
		return i18n.T("转到未收录的登记机构")
	case ipregistry.DetailRedirect:
		return i18n.T("跳转次数过多或目标不被允许")
	case ipregistry.DetailBootstrap:
		return i18n.T("没有取得登记机构目录")
	case ipregistry.DetailNonPublic:
		return i18n.T("不是公网地址，没有查询")
	}
	return ""
}

// noteAttempts keeps the requests a lookup made for the pauses.
func (s *Service) noteAttempts(r *probeRun, made []ipquality.Attempt) {
	r.work.Lock()
	defer r.work.Unlock()
	if s.probeLive(r) { // else a failure may be the end's doing
		r.attempts = append(r.attempts, made...)
	}
}

// updateRegistry changes what is known about addr with fn, draws the
// conclusions anew and publishes them. What was published before is not
// touched: readers hold it.
func (s *Service) updateRegistry(r *probeRun, addr netip.Addr, fn func(reg *model.Registry)) {
	r.work.Lock()
	defer r.work.Unlock()
	ev := r.evidence[addr.String()]
	var reg model.Registry
	if ev.Registry != nil {
		reg = *ev.Registry
	}
	fn(&reg)
	ev.Registry = &reg
	r.evidence[addr.String()] = ev
	s.conclude(r)
}

// openRegistry marks an address that is about to be looked up.
func openRegistry(reg *model.Registry) {
	*reg = model.Registry{RDAPStatus: model.SourcePending, RoutingStatus: model.SourcePending, RPKIStatus: model.SourcePending, PTRStatus: model.SourcePending}
}

// canceledRegistry is reg with the lookups still out marked canceled.
func canceledRegistry(reg *model.Registry) *model.Registry {
	if reg == nil {
		return nil
	}
	out := *reg
	for _, status := range []*string{&out.RDAPStatus, &out.RoutingStatus, &out.RPKIStatus, &out.PTRStatus} {
		if *status == model.SourcePending {
			*status = model.SourceCanceled
		}
	}
	return &out
}

func takeRDAP(to *model.Registry, got model.Registry) {
	to.RDAPStatus, to.RDAPAt = got.RDAPStatus, got.RDAPAt
	to.RIR, to.Name, to.Handle, to.Org = got.RIR, got.Name, got.Handle, got.Org
	to.Country, to.Range = got.Country, got.Range
	to.Registered, to.Updated = got.Registered, got.Updated
}

func takeRouting(to *model.Registry, got model.Registry) {
	to.RoutingStatus, to.RPKIStatus, to.RoutingAt = got.RoutingStatus, got.RPKIStatus, got.RoutingAt
	to.Prefix, to.Origins = got.Prefix, got.Origins
}

func takePTR(to *model.Registry, got model.Registry) {
	to.PTRStatus, to.PTR = got.PTRStatus, got.PTR
}

// reverseDNS asks Cloudflare for the names of addr. No name is an answer
// (SourceOK).
func (s *Service) reverseDNS(ctx context.Context, client *http.Client, addr netip.Addr, reg *model.Registry) (out ipregistry.Outcome) {
	defer func() { reg.PTRStatus = out.Status }()
	if !s.publicAddr(addr) {
		out.Status = model.SourceSkipped
		return out
	}
	name := reverseName(addr)
	resp := s.fetchSource(ctx, client, dnsURL+"?name="+name+"&type=PTR", "application/dns-json", echoTimeout)
	out.Requests, out.Millis, out.Status = 1, max(resp.Millis, 1), resp.Status()
	if out.Status == model.SourceOK {
		reg.PTR, out.Status = parsePTR(name, resp.Body)
	}
	out.Attempts = []ipquality.Attempt{resp.Attempt(model.SourcePTR, out.Status)}
	return out
}

// parsePTR reads the host names of name, a reverse name, from an answer in
// the JSON format of DNS over HTTPS, and the source's status.
func parsePTR(name string, body []byte) ([]string, string) {
	var v struct {
		Status *int
		Answer []struct {
			Name string
			Type int
			Data string
		}
	}
	if len(body) > ipquality.MaxBody || json.Unmarshal(body, &v) != nil || v.Status == nil {
		return nil, model.SourceInvalid
	}
	switch *v.Status {
	case 0:
	case dnsNoSuchName:
		return nil, model.SourceOK
	default:
		return nil, model.SourceFailed
	}
	same := func(a, b string) bool {
		return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
	}
	// A block smaller than a /24 is delegated with CNAMEs (RFC 2317): the
	// records belong to the name they lead to. No more steps than records:
	// they may lead in a circle.
	for range v.Answer {
		for _, a := range v.Answer {
			if a.Type == dnsTypeCNAME && same(a.Name, name) {
				name = a.Data
				break
			}
		}
	}
	var names []string
	for _, a := range v.Answer {
		if a.Type != dnsTypePTR || !same(a.Name, name) {
			continue
		}
		if host := hostName(a.Data); host != "" && !slices.Contains(names, host) && len(names) < maxPTRNames {
			names = append(names, host)
		}
	}
	return names, model.SourceOK
}

// reverseName is the name whose PTR records name addr.
func reverseName(addr netip.Addr) string {
	addr = addr.Unmap()
	b := addr.AsSlice()
	var sb strings.Builder
	for _, x := range slices.Backward(b) {
		if addr.Is4() {
			fmt.Fprintf(&sb, "%d.", x)
		} else {
			fmt.Fprintf(&sb, "%x.%x.", x&0xf, x>>4)
		}
	}
	if addr.Is4() {
		return sb.String() + "in-addr.arpa"
	}
	return sb.String() + "ip6.arpa"
}

// hostName is a name from a DNS answer without its final dot, "" when it is
// no host name: whoever holds the address writes it. Underscores do occur.
func hostName(s string) string {
	s = strings.TrimSuffix(s, ".")
	if len(s) > 253 {
		return ""
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || strings.ContainsFunc(label, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_'
		}) {
			return ""
		}
	}
	return s
}
