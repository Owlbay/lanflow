package app

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/locate"
	"lanflow/internal/model"
	"lanflow/internal/netx"
)

// The requests that find the exit's address. At most five: Cloudflare, ipify when
// Cloudflare fails, the two risk sources side by side, and one retry that
// those two share.

const (
	echoTimeout = 8 * time.Second // Cloudflare trace, ipify
	riskTimeout = 6 * time.Second

	ipifyURL   = "https://api.ipify.org?format=json"
	ipQueryURL = "https://api.ipquery.io/?format=json"
	ipPureURL  = "https://my.ippure.com/v1/info"

	maxSameHostRedirects = 2
)

// firstFacts are the sources r will ask, pending, and those turned off.
func (s *Service) firstFacts(r *probeRun) []model.SourceFact {
	facts := []model.SourceFact{s.sourceFact(model.SourceCloudflare, model.SourcePending)}
	if !r.online {
		return facts
	}
	add := func(source string, on bool) {
		status := model.SourcePending
		if !on {
			status = model.SourceOff
		}
		facts = append(facts, s.sourceFact(source, status))
	}
	add(model.SourceIPQuery, r.set.IPQuery)
	add(model.SourceIPPure, r.set.IPPure)
	add(model.SourceCloudflare4, r.set.DualStack)
	add(model.SourceCloudflare6, r.set.DualStack)
	add(model.SourceRegistry, r.set.Registry)
	add(model.SourceRIPEstat, r.set.Registry)
	add(model.SourcePTR, r.set.Registry)
	return facts
}

// sourceFact is a fact without an answer.
func (s *Service) sourceFact(source, status string) model.SourceFact {
	f := model.SourceFact{Source: source, Status: status}
	f.RecentOK, f.RecentTotal = s.pauses.Recent(source)
	return f
}

// probeAddress asks the sources, publishes each answer with the conclusions
// so far, and reports whether any of them saw an address. It closes the
// report when there is nothing to look further into.
func (s *Service) probeAddress(r *probeRun, client *http.Client) bool {
	start := s.d.now()
	begin := time.Now()
	trace, _ := s.ask(r, client, model.SourceCloudflare, s.traceURL(), echoTimeout)
	if trace.Status == model.SourceOK {
		s.recordProbedExit(r, locate.TraceResult{IP: trace.IP, Loc: trace.Country, Colo: trace.Colo}, start, time.Since(begin))
	}
	s.addFact(r, trace)

	if r.online {
		if trace.Status != model.SourceOK {
			s.addFact(r, s.sourceFact(model.SourceIpify, model.SourcePending))
			s.askSource(r, client, model.SourceIpify, ipifyURL, echoTimeout, false)
		}
		var wg sync.WaitGroup
		for _, src := range []struct {
			name, url string
			on        bool
		}{{model.SourceIPQuery, ipQueryURL, r.set.IPQuery}, {model.SourceIPPure, ipPureURL, r.set.IPPure}} {
			if src.on {
				wg.Go(func() { s.askSource(r, client, src.name, src.url, riskTimeout, true) })
			}
		}
		wg.Wait()
	}
	if found := len(r.addresses()) > 0; found && r.online {
		return true
	}
	return s.finishIP(r)
}

// traceURL is Cloudflare's trace.
func (s *Service) traceURL() string {
	if s.d.traceURL != "" {
		return s.d.traceURL
	}
	return locate.TraceURL
}

// askSource asks source and adds the outcome.
func (s *Service) askSource(r *probeRun, client *http.Client, source, url string, timeout time.Duration, mayRetry bool) {
	if r.ctx.Err() == nil {
		s.addFact(r, s.askUnpaused(r, client, source, url, timeout, mayRetry))
	}
}

// askUnpaused asks source unless it is paused, once more after a timeout or
// a 5xx when it may retry and the retry is not spent.
func (s *Service) askUnpaused(r *probeRun, client *http.Client, source, url string, timeout time.Duration, mayRetry bool) model.SourceFact {
	if until, paused := s.pauses.Paused(source); paused {
		f := s.sourceFact(source, model.SourcePaused)
		f.RetryAt = until
		return f
	}
	f, again := s.ask(r, client, source, url, timeout)
	if again && mayRetry && r.ctx.Err() == nil && r.retried.CompareAndSwap(false, true) {
		f, _ = s.ask(r, client, source, url, timeout)
	}
	return f
}

// ask makes one request and notes it for the pauses; again reports whether
// it may be repeated.
func (s *Service) ask(r *probeRun, client *http.Client, source, url string, timeout time.Duration) (f model.SourceFact, again bool) {
	ctx, timer := netx.WithTimer(r.ctx, r.target != model.ProbeDirect)
	resp := s.fetchSource(ctx, client, url, "application/json, text/plain", timeout)
	resp.Timing = timer.Timing()
	f = ipquality.Parser{Public: s.probePublic}.Fact(source, resp)
	f.RecentOK, f.RecentTotal = s.pauses.Recent(source)
	r.work.Lock()
	defer r.work.Unlock()
	if s.probeLive(r) { // else the failure may be the end's doing
		r.attempts = append(r.attempts, resp.Attempt(source, f.Status))
	}
	return f, resp.Retryable()
}

// fetchSource GETs url through client. Redirects are followed to the same
// host over HTTPS only.
func (s *Service) fetchSource(ctx context.Context, client *http.Client, url, accept string, timeout time.Duration) ipquality.Response {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	done := func(resp ipquality.Response) ipquality.Response {
		resp.At, resp.Millis = s.d.now(), int(time.Since(start)/time.Millisecond)
		return resp
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return done(ipquality.Response{Err: err})
	}
	req.Header.Set("User-Agent", "Lanflow/0.1 ip-check")
	req.Header.Set("Accept", accept)
	c := *client
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > maxSameHostRedirects || next.URL.Scheme != "https" || !strings.EqualFold(next.URL.Host, via[0].URL.Host) {
			return http.ErrUseLastResponse // reported as its 3xx
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return done(ipquality.Response{Err: err})
	}
	defer resp.Body.Close()
	body, err := ipquality.ReadBody(resp.Body)
	return done(ipquality.Response{Code: resp.StatusCode, Header: resp.Header, Body: body, Err: err})
}

// settleSources hands every request of r (of a round, for ProbeStability) to
// the pauses, all at once: only the whole run tells whether a source failed
// or the exit was down. The
// report's success counts then include this run.
func (s *Service) settleSources(r *probeRun) {
	r.work.Lock()
	defer r.work.Unlock()
	s.pauses.Settle(r.attempts)
	r.attempts = nil
	if !r.ip {
		return
	}
	s.updateIP(r, func(rep *model.IPReport) {
		for i := range rep.Sources {
			f := &rep.Sources[i]
			f.RecentOK, f.RecentTotal = s.pauses.Recent(f.Source)
		}
	})
}

// recordProbedExit puts a node's trace into the exit cache and on the exit
// map, as the background probe does (probeNodeLocked), with the path
// analysed, and the remark about the path into the report. Without a
// connection through the node now, the entry seen last is used, so that the
// map keeps what it says about the path.
func (s *Service) recordProbedExit(r *probeRun, tr locate.TraceResult, at time.Time, rtt time.Duration) {
	node := r.target
	if node == model.ProbeDirect || !s.probeLive(r) {
		return
	}
	info, err := s.d.loc.Record(node, tr, at, rtt)
	if err != nil {
		s.alog.Warnf("probe: the exit cache was not written") // the result is good all the same
	}
	info.Node = node
	s.mu.Lock()
	entry, hops := s.nodeEntryLocked(node)
	if entry == "" {
		entry, hops = s.state.exitEntry[node], max(s.state.exits[node].ChainHops, 1)
	}
	s.mu.Unlock()
	// The name can contradict the measurement without a known entry too: the
	// report says so, the map stays as the background probe leaves it.
	analyzed := info
	s.d.loc.Analyze(&analyzed, entry, hops)
	if entry != "" {
		info = analyzed
	}
	s.mu.Lock()
	live := s.state.probe.runs[r]
	if live {
		s.state.exits[node] = info
		s.state.exitEntry[node] = entry
	}
	s.mu.Unlock()
	if live {
		s.rebuildRoutes()
		s.updateIP(r, func(rep *model.IPReport) { rep.PathNote = analyzed.PathNote })
	}
}

// nodeEntryLocked finds a connection through node now: the address it
// enters the chain at and the number of hops; "" without one. Call with mu
// held.
func (s *Service) nodeEntryLocked(node string) (entry string, hops int) {
	snap, _ := s.probeNodesLocked()
	for _, c := range s.state.conns {
		if len(c.Chains) > 0 && c.Chains[len(c.Chains)-1] == node && c.RemoteDestination != "" && !c.IsInner() {
			entry, hops = c.RemoteDestination, chainHops(c.Chains, snap, s.state.dialers)
		}
	}
	return entry, hops
}
