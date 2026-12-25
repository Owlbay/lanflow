package locate

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"lanflow/internal/geo"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// maxTraceBody bounds a trace response; a longer one is no trace.
const maxTraceBody = 64 << 10

// TraceResult is what a Cloudflare /cdn-cgi/trace response said, as it
// said it: nothing is filled in from the local databases, so an absent
// field is "".
type TraceResult struct {
	IP   string
	Loc  string // ISO country of the client IP, as seen by Cloudflare
	Colo string // IATA code of the responding data centre
}

// TraceStatusError is a trace answered with an HTTP status other than 200.
type TraceStatusError struct{ Code int }

func (e *TraceStatusError) Error() string { return i18n.Tf("Cloudflare 返回 HTTP %d", e.Code) }

// TraceBodyError is an HTTP 200 whose body is no trace.
type TraceBodyError struct{ reason string }

func (e *TraceBodyError) Error() string { return e.reason }

// probe selects node in the probe group, requests the trace through the
// probe port and caches the result. Probes are serialized.
func (l *locator) probe(ctx context.Context, sel SelectFunc, probePort int, node string) (model.ExitInfo, error) {
	l.probeMu.Lock()
	defer l.probeMu.Unlock()

	if sel == nil {
		return model.ExitInfo{}, errors.New(i18n.T("探测失败：没有可用的节点切换函数"))
	}
	if err := sel(ctx, node); err != nil {
		return model.ExitInfo{}, fmt.Errorf(i18n.T("切换探测节点「%s」失败：%w"), node, err)
	}

	start := l.now()
	tr, err := Trace(ctx, l.proxyClient(probePort, probeTimeout), l.traceURL)
	if err != nil {
		return model.ExitInfo{}, fmt.Errorf(i18n.T("经节点「%s」探测出口失败：%w"), node, err)
	}
	rtt := l.now().Sub(start)

	return l.record(node, tr, start, rtt)
}

// record builds node's exit info from a trace taken at measuredAt and
// caches it with the probe's duration. An empty field is filled in from
// the other evidence: the place from the local database and the other way
// round, so the result is for display and no independent evidence.
func (l *locator) record(node string, tr TraceResult, measuredAt time.Time, rtt time.Duration) (model.ExitInfo, error) {
	exit := l.resolve(tr.IP)
	info := model.ExitInfo{
		Node:       node,
		Source:     model.LocateProbe,
		Exit:       exit,
		Colo:       tr.Colo,
		MeasuredAt: measuredAt,
	}
	if p, ok := geo.FromTrace(tr.Loc, tr.Colo); ok {
		info.Place = &p
		if info.Exit.Place == nil {
			info.Exit.Place = &p
		}
	} else if exit.Place != nil {
		p := *exit.Place
		info.Place = &p
	}

	if err := l.store(cacheEntry{ExitInfo: info, ProbeRTT: rtt}); err != nil {
		// The measurement is still good; only persistence failed.
		return info, fmt.Errorf(i18n.T("保存出口缓存失败：%w"), err)
	}
	return info, nil
}

// Trace GETs the trace at url with client and returns what it said, raw.
// It neither caches nor looks anything up. Besides the client's own
// errors it fails with a *TraceStatusError or a *TraceBodyError.
func Trace(ctx context.Context, client *http.Client, url string) (TraceResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return TraceResult{}, err
	}
	req.Header.Set("User-Agent", "Lanflow/0.1 exit-probe")
	resp, err := client.Do(req)
	if err != nil {
		return TraceResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return TraceResult{}, &TraceStatusError{resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTraceBody+1))
	if err != nil {
		return TraceResult{}, err
	}
	if len(body) > maxTraceBody {
		return TraceResult{}, &TraceBodyError{i18n.T("响应超过 64 KB，可能被中间设备劫持")}
	}
	tr := parseTrace(string(body))
	if tr.IP == "" {
		return TraceResult{}, &TraceBodyError{i18n.T("响应中没有 ip 字段，可能被中间设备劫持")}
	}
	return tr, nil
}

// parseTrace reads "key=value" lines; unknown keys are ignored.
func parseTrace(body string) TraceResult {
	var tr TraceResult
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "ip":
			tr.IP = v
		case "loc":
			tr.Loc = strings.ToUpper(v)
		case "colo":
			tr.Colo = strings.ToUpper(v)
		}
	}
	return tr
}

// probeRTT returns the cached probe duration for node (0 when unknown).
func (l *locator) probeRTT(node string) time.Duration {
	if e, ok := l.cached(node); ok {
		return e.ProbeRTT
	}
	return 0
}
