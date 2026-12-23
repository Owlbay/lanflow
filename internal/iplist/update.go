package iplist

import (
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"hash"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"lanflow/internal/model"
)

const (
	// A file is given up when stallTimeout passes without stallBytes more of
	// it: a server that sends a byte now and then would otherwise hold its
	// place until the client's own time limit.
	stallTimeout = 20 * time.Second
	stallBytes   = 1 << 10
	// maxRetryAfter bounds what a publisher can ask for with Retry-After.
	maxRetryAfter = 24 * time.Hour
)

// retrySteps is how long Due leaves a list alone after its first, second and
// every further failure in a row, unless the publisher says how long.
var retrySteps = []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour}

// errTooLarge ends a body over the size limit of its list.
var errTooLarge = errors.New("too large")

// Update downloads the lists named in ids, one after the other, whether
// they are due (Due) or not; one that did not change is not transferred
// again. Every file is asked for through the clients in turn until one
// delivers a version that passes the checks; a publisher that limits the
// requests (429) is not asked again through another. The result has a
// model.Source* status for each list.
//
// A list is only updated once at a time: a second call waits for the first
// and returns its result. Remove cancels the lists it names, whether their
// turn has come or not. The time limit is that of ctx and the clients.
func (s *Store) Update(ctx context.Context, clients []*http.Client, ids []string) map[string]string {
	s.mu.Lock()
	gens := make([]int, len(s.lists))
	for i, l := range s.lists {
		gens[i] = l.gen
	}
	s.mu.Unlock()
	res := map[string]string{}
	for i, l := range s.lists {
		if slices.Contains(ids, l.id) {
			res[l.id] = s.updateList(ctx, clients, l, gens[i])
		}
	}
	return res
}

// updateList updates l unless it was removed since gen.
func (s *Store) updateList(ctx context.Context, clients []*http.Client, l *list, gen int) (status string) {
	for {
		if ctx.Err() != nil {
			return netStatus(ctx, ctx.Err())
		}
		s.mu.Lock()
		if l.gen != gen {
			s.mu.Unlock()
			return model.SourceCanceled
		}
		other := l.running
		if other == nil {
			break // still locked
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return netStatus(ctx, ctx.Err())
		case <-other.done:
		}
		if other.status != model.SourceCanceled {
			return other.status
		}
		// Whoever started it gave up; this caller has not.
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := &run{cancel: cancel, done: make(chan struct{})}
	l.running = r
	s.mu.Unlock()

	var retryAfter time.Duration
	defer func() {
		s.mu.Lock()
		l.running = nil
		if l.gen != gen { // removed, perhaps right after the last file
			status = model.SourceCanceled
		}
		r.status = status
		switch status {
		case model.SourceCanceled: // says nothing about the list
		case model.SourceOK:
			l.err, l.failures = "", 0
		default:
			l.err = status
			l.retryIn = retrySteps[min(l.failures, len(retrySteps)-1)]
			if retryAfter > 0 {
				l.retryIn = retryAfter
			}
			l.failures++
			l.failedAt = s.now()
		}
		s.mu.Unlock()
		close(r.done)
	}()
	status = model.SourceOK
	for _, p := range l.parts {
		if ctx.Err() != nil { // the files still to come were not asked for
			status = worst(status, netStatus(ctx, ctx.Err()))
			break
		}
		got, wait := s.updatePart(ctx, clients, l, p, gen)
		status, retryAfter = worst(status, got), max(retryAfter, wait)
		if got == model.SourceLimited { // the other files are the same publisher's
			break
		}
	}
	return status
}

// updatePart asks for p, a file of l, through each client until one
// succeeds or the publisher limits the requests; retryAfter is then what it
// asks for, 0 = it does not say.
func (s *Store) updatePart(ctx context.Context, clients []*http.Client, l *list, p *part, gen int) (status string, retryAfter time.Duration) {
	// Reading the data too makes sure that the version whose validators
	// are sent can really be used. Only this update can change it.
	p.mu.Lock()
	s.load(p, true)
	old := p.h
	p.mu.Unlock()
	status = model.SourceFailed
	for _, c := range clients {
		status, retryAfter = s.fetch(ctx, c, l, p, old, gen)
		if status == model.SourceOK || status == model.SourceLimited || ctx.Err() != nil {
			break
		}
	}
	return status, retryAfter
}

// fetch is one request for p and the replacement of old when the answer
// is good. retryAfter is that of a 429.
func (s *Store) fetch(ctx context.Context, client *http.Client, l *list, p *part, old *header, gen int) (status string, retryAfter time.Duration) {
	reqCtx, cancel := context.WithCancel(ctx) // by the body when it stalls
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.url(p.url), nil)
	if err != nil || req.URL.Scheme != "https" {
		return model.SourceFailed, 0
	}
	req.Header.Set("User-Agent", "Lanflow")
	if old != nil && old.ETag != "" {
		req.Header.Set("If-None-Match", old.ETag)
	}
	if old != nil && old.LastModified != "" {
		req.Header.Set("If-Modified-Since", old.LastModified)
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 3 || next.URL.Scheme != "https" || next.URL.Host != via[0].URL.Host {
			return errors.New("redirect to another place")
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return netStatus(ctx, err), 0
	}
	defer resp.Body.Close()
	if !verified(resp.TLS) {
		return model.SourceFailed, 0
	}

	switch code := resp.StatusCode; {
	case code == http.StatusNotModified && old != nil && (old.ETag != "" || old.LastModified != ""):
		return s.confirm(ctx, l, p, old, gen), 0
	case code == http.StatusTooManyRequests:
		return model.SourceLimited, readRetryAfter(resp.Header.Get("Retry-After"), s.now())
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return model.SourceRefused, 0
	case code != http.StatusOK:
		return model.SourceFailed, 0
	}

	// The old index is not needed to build the new one: without it in
	// memory the peak is lower. A lookup meanwhile reads it back.
	p.mu.Lock()
	p.ix = nil
	p.mu.Unlock()

	body := newBodyReader(resp.Body, p.max, s.stall, cancel)
	defer body.stop()
	if p.md5 != "" && resp.Header.Get(p.md5) != "" {
		body.sum = md5.New()
	}
	b := newBuilder()
	if err := p.parse(body, b); err != nil {
		if body.stalled.Load() && ctx.Err() == nil {
			return model.SourceTimeout, 0
		}
		if body.err != nil && body.err != errTooLarge {
			return netStatus(ctx, body.err), 0
		}
		return model.SourceInvalid, 0
	}
	if body.sum != nil && base64.StdEncoding.EncodeToString(body.sum.Sum(nil)) != resp.Header.Get(p.md5) {
		return model.SourceInvalid, 0
	}
	modified, err := http.ParseTime(resp.Header.Get("Last-Modified"))
	if p.modified && err == nil {
		b.published = modified.UTC()
	}

	h := &header{
		Checked:      s.now(),
		ETag:         validator(resp.Header.Get("ETag")),
		LastModified: validator(resp.Header.Get("Last-Modified")),
	}
	b.finish(h)
	// An expired version is no measure: a big change by the publisher
	// would keep the list from ever being updated again.
	if old != nil && older(h.Checked, old.Checked, l.expire) {
		old = nil
	}
	if !plausible(h, old, p.min) {
		return model.SourceInvalid, 0
	}
	return installStatus(ctx, s.install(l, p, gen, h, true, b.writeBody)), 0
}

// plausible decides whether a well-formed new version may replace old: it
// must not be nearly empty, have lost half of the entries or more, or be
// published before the one in use. old is nil when there is nothing to
// compare with.
func plausible(h, old *header, minEntries int) bool {
	if h.Entries < minEntries {
		return false
	}
	if old == nil {
		return true
	}
	if h.Entries*2 <= old.Entries {
		return false
	}
	return h.Published.IsZero() || old.Published.IsZero() || !h.Published.Before(old.Published)
}

// confirm records that old is still the publisher's version.
func (s *Store) confirm(ctx context.Context, l *list, p *part, old *header, gen int) string {
	h := *old
	h.Checked = s.now()
	p.mu.Lock()
	src := s.path(p)
	if p.fromPrev {
		src = s.prevPath(p)
	}
	p.mu.Unlock()
	return installStatus(ctx, s.install(l, p, gen, &h, false, func(w io.Writer) error {
		// Closed again before install replaces the file: Windows does not
		// rename over an open one.
		f, have, _, err := openFile(src)
		if err != nil {
			return err
		}
		defer f.Close()
		return copyBody(w, f, have)
	}))
}

func installStatus(ctx context.Context, err error) string {
	switch {
	case err == nil:
		return model.SourceOK
	case ctx.Err() != nil:
		return netStatus(ctx, err)
	case errors.Is(err, context.Canceled):
		return model.SourceCanceled
	}
	return model.SourceFailed
}

// readRetryAfter reads a Retry-After header (seconds or an HTTP date) as a
// duration from now; 0 without a usable one.
func readRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if n, err := strconv.ParseUint(v, 10, 32); err == nil {
		return min(time.Duration(n)*time.Second, maxRetryAfter)
	}
	at, err := http.ParseTime(v)
	if err != nil {
		return 0
	}
	return min(max(at.Sub(now), 0), maxRetryAfter)
}

// verified reports whether the certificate was checked, whatever the
// client the caller handed over is set to.
func verified(cs *tls.ConnectionState) bool {
	return cs != nil && len(cs.VerifiedChains) > 0
}

// validator drops an ETag or date too long to be one.
func validator(s string) string {
	if len(s) > 512 {
		return ""
	}
	return s
}

// netStatus is the status of a failed request.
func netStatus(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return model.SourceCanceled
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return model.SourceTimeout
	}
	return model.SourceFailed
}

// bodyReader limits a response body and remembers why it ended early,
// which tells a broken connection from a broken file. When next to nothing
// arrives for a while it ends the request.
type bodyReader struct {
	r    io.Reader
	left int64
	sum  hash.Hash // nil = not needed
	err  error     // other than io.EOF

	wait    time.Duration
	timer   *time.Timer // ends the request after wait
	fresh   int         // bytes since the timer was set
	stalled atomic.Bool
}

// newBodyReader reads at most limit bytes of r and calls cancel, which must
// end its reads, when it stalls for wait. Call stop when done with it.
func newBodyReader(r io.Reader, limit int64, wait time.Duration, cancel func()) *bodyReader {
	b := &bodyReader{r: r, left: limit, wait: wait}
	b.timer = time.AfterFunc(wait, func() { b.stalled.Store(true); cancel() })
	return b
}

func (b *bodyReader) stop() { b.timer.Stop() }

func (b *bodyReader) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	// One byte more than allowed is asked for: only then is it too large.
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.r.Read(p)
	if b.fresh += n; b.fresh >= stallBytes {
		b.fresh = 0
		b.timer.Reset(b.wait)
	}
	if b.left -= int64(n); b.left < 0 {
		b.err = errTooLarge
		return 0, b.err
	}
	if b.sum != nil {
		b.sum.Write(p[:n])
	}
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}
