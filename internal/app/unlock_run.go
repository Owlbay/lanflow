package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"regexp"
	"sync"
	"time"

	"lanflow/internal/geo"
	"lanflow/internal/model"
)

// unlockMarkMax is the longest text a mark may match: a mark that spans two
// reads is found by looking that far back.
const unlockMarkMax = 2 << 10

// errRedirects ends a request that is sent around in circles.
var errRedirects = errors.New("too many redirects")

// runUnlockChecks is runServices for unlockChecks.
func runUnlockChecks(ctx context.Context, client *http.Client, checks []unlockCheck, public func(netip.Addr) bool, onResult func(i int, r model.UnlockResult)) []model.UnlockResult {
	return runServices(ctx, client, checks, unlockParallel, public, onResult)
}

// runServices runs checks through client, at most parallel at a time, and
// returns the verdicts in table order; onResult, when set, is called as each
// lands (from several goroutines). public decides which addresses of a trace
// are taken (Service.publicAddr). The requests are anonymous: cookies the
// client holds are not sent, nor those of an earlier check. Each service has
// unlockTimeout, whatever the client's own limit is.
func runServices(ctx context.Context, client *http.Client, checks []unlockCheck, parallel int, public func(netip.Addr) bool, onResult func(i int, r model.UnlockResult)) []model.UnlockResult {
	anonymous := *client
	anonymous.Jar, anonymous.Timeout = nil, 0
	out := make([]model.UnlockResult, len(checks))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, ck := range checks {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			start := time.Now()
			ctx, cancel := context.WithTimeout(ctx, unlockTimeout)
			defer cancel()
			rs := make([]unlockResp, len(ck.Reqs))
			var reqs sync.WaitGroup
			for j, r := range ck.Reqs {
				reqs.Go(func() { rs[j] = askUnlock(ctx, &anonymous, r) })
			}
			reqs.Wait()
			res := ck.Judge(rs)
			res.Region = geo.Alpha2(res.Region)
			res.Service = ck.Name
			res.Millis = millisSince(start)
			res.Evidence = requestEvidence(ck, rs, res, public)
			out[i] = res
			if onResult != nil {
				onResult(i, res)
			}
		})
	}
	wg.Wait()
	return out
}

func millisSince(start time.Time) int { return max(1, int(time.Since(start)/time.Millisecond)) }

// askUnlock makes one request, and once more when r.Retry says so.
func askUnlock(ctx context.Context, client *http.Client, r unlockReq) unlockResp {
	first := doUnlockReq(ctx, client, r)
	if r.Retry == nil || !r.Retry(first) {
		return first
	}
	select {
	case <-ctx.Done():
		return first
	case <-time.After(unlockRetryWait):
	}
	second := doUnlockReq(ctx, client, r)
	second.Prev = &first
	return second
}

func doUnlockReq(ctx context.Context, client *http.Client, r unlockReq) unlockResp {
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL, nil)
	if err != nil {
		return unlockResp{Err: err, FinalURL: r.URL}
	}
	req.Header.Set("User-Agent", "Lanflow/0.1 unlock-check")
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	c := *client
	if r.Cookies {
		c.Jar, _ = cookiejar.New(nil) // never fails
	}
	c.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		switch {
		case r.NoRedirect:
			return http.ErrUseLastResponse
		case len(via) >= 10:
			return errRedirects
		}
		return nil
	}
	sent, start := ctx.Err() == nil, time.Now()
	took := func() int {
		if !sent { // the time was up, or the run stopped, before
			return 0
		}
		return millisSince(start)
	}
	resp, err := c.Do(req)
	if err != nil {
		return unlockResp{Err: err, FinalURL: r.URL, Millis: took()}
	}
	defer resp.Body.Close() // closes the connection when there is more to come
	out := unlockResp{Status: resp.StatusCode, Header: resp.Header, FinalURL: r.URL}
	if resp.Request != nil && resp.Request.URL != nil {
		out.FinalURL = resp.Request.URL.String()
	}
	limit := r.Max
	if limit == 0 {
		limit = unlockBodyMax
	}
	out.Body, out.Truncated, out.BodyErr = readUntil(resp.Body, limit, r.Marks)
	out.Millis = took()
	return out
}

// readUntil reads body until each of marks was found, to its end, or up to
// limit; truncated reports the last. It looks at whatever has arrived, so
// that it need not wait for more than the marks.
func readUntil(body io.Reader, limit int, marks []*regexp.Regexp) (text string, truncated bool, err error) {
	missing := append([]*regexp.Regexp(nil), marks...)
	buf := make([]byte, 0, 32<<10)
	for {
		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}
		n, err := body.Read(buf[len(buf):cap(buf)])
		from := max(0, len(buf)-unlockMarkMax)
		buf = buf[:len(buf)+n]
		over := len(buf) > limit
		if over {
			buf = buf[:limit]
		}
		if n > 0 && len(marks) > 0 {
			left := missing[:0]
			for _, m := range missing {
				if !m.Match(buf[min(from, len(buf)):]) {
					left = append(left, m)
				}
			}
			if missing = left; len(missing) == 0 {
				return string(buf), false, nil
			}
		}
		switch {
		case over:
			return string(buf), true, nil
		case err == io.EOF:
			return string(buf), false, nil
		case err != nil:
			return string(buf), false, err
		}
	}
}
