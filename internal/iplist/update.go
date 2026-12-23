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

	"lanflow/internal/model"
)

// errTooLarge ends a body over the size limit of its list.
var errTooLarge = errors.New("too large")

// Update downloads the lists named in ids, one after the other, whether
// they are due (Due) or not; one that did not change is not transferred
// again. Every file is asked for through the clients in turn until one
// delivers a version that passes the checks. The result has a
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
			l.err = ""
		default:
			l.err = status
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
		status = worst(status, s.updatePart(ctx, clients, l, p, gen))
	}
	return status
}

// updatePart asks for p, a file of l, through each client until one
// succeeds.
func (s *Store) updatePart(ctx context.Context, clients []*http.Client, l *list, p *part, gen int) string {
	// Reading the data too makes sure that the version whose validators
	// are sent can really be used. Only this update can change it.
	p.mu.Lock()
	s.load(p, true)
	old := p.h
	p.mu.Unlock()
	status := model.SourceFailed
	for _, c := range clients {
		status = s.fetch(ctx, c, l, p, old, gen)
		if status == model.SourceOK || ctx.Err() != nil {
			break
		}
	}
	return status
}

// fetch is one request for p and the replacement of old when the answer
// is good.
func (s *Store) fetch(ctx context.Context, client *http.Client, l *list, p *part, old *header, gen int) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url(p.url), nil)
	if err != nil || req.URL.Scheme != "https" {
		return model.SourceFailed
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
		return netStatus(ctx, err)
	}
	defer resp.Body.Close()
	if !verified(resp.TLS) {
		return model.SourceFailed
	}

	switch code := resp.StatusCode; {
	case code == http.StatusNotModified && old != nil && (old.ETag != "" || old.LastModified != ""):
		return s.confirm(ctx, l, p, old, gen)
	case code == http.StatusTooManyRequests:
		return model.SourceLimited
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return model.SourceRefused
	case code != http.StatusOK:
		return model.SourceFailed
	}

	// The old index is not needed to build the new one: without it in
	// memory the peak is lower. A lookup meanwhile reads it back.
	p.mu.Lock()
	p.ix = nil
	p.mu.Unlock()

	body := &bodyReader{r: resp.Body, left: p.max}
	if p.md5 != "" && resp.Header.Get(p.md5) != "" {
		body.sum = md5.New()
	}
	b := newBuilder()
	if err := p.parse(body, b); err != nil {
		if body.err != nil && body.err != errTooLarge {
			return netStatus(ctx, body.err)
		}
		return model.SourceInvalid
	}
	if body.sum != nil && base64.StdEncoding.EncodeToString(body.sum.Sum(nil)) != resp.Header.Get(p.md5) {
		return model.SourceInvalid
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
		return model.SourceInvalid
	}
	return installStatus(ctx, s.install(l, p, gen, h, true, b.writeBody))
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
// which tells a broken connection from a broken file.
type bodyReader struct {
	r    io.Reader
	left int64
	sum  hash.Hash // nil = not needed
	err  error     // other than io.EOF
}

func (b *bodyReader) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	// One byte more than allowed is asked for: only then is it too large.
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.r.Read(p)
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
