package ipregistry

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"lanflow/internal/ipquality"
	"lanflow/internal/model"
)

const userAgent = "Lanflow/0.1 ip-registry"

// request is one query: a GET, plus the redirects follow allows.
type request struct {
	url     string
	accept  string
	timeout time.Duration // of each request, body included
	limit   int           // bytes of body; a longer one is rejected, not cut
	// allow says whether u may be asked: "" or the Detail to stop with.
	allow func(u *url.URL) string
}

// sameHost allows HTTPS on one host only.
func sameHost(host string) func(*url.URL) string {
	return func(u *url.URL) string {
		if !plainHTTPS(u) || u.Hostname() != host {
			return DetailRedirect
		}
		return ""
	}
}

// plainHTTPS reports whether u is HTTPS on the default port without
// credentials.
func plainHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}

// fetch runs r through a copy of hc that neither follows redirects by
// itself nor keeps cookies. On success it returns the body of the 200
// answer and the URL that gave it; otherwise it fills in q. The body of a
// redirect is never read.
func (c *Client) fetch(ctx context.Context, hc *http.Client, r request, q *query) ([]byte, *url.URL, bool) {
	fail := func(status, detail string) ([]byte, *url.URL, bool) {
		q.status, q.detail = status, detail
		return nil, nil, false
	}
	cl := *hc
	cl.Jar = nil
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	u, err := url.Parse(r.url)
	if err != nil {
		return fail(model.SourceFailed, "")
	}
	for hop := 0; ; hop++ {
		if detail := r.allow(u); detail != "" {
			return fail(model.SourceFailed, detail)
		}
		if hop > maxRedirects {
			return fail(model.SourceFailed, DetailRedirect)
		}
		if ctx.Err() != nil {
			return fail(ctxStatus(ctx), "")
		}
		res, err := once(ctx, &cl, u, r, q)
		if err != nil {
			switch {
			case ctx.Err() == context.Canceled:
				return fail(model.SourceCanceled, "")
			case errors.Is(err, errTooLong):
				return fail(model.SourceInvalid, "")
			case isTimeout(err):
				q.temporary = true
				return fail(model.SourceTimeout, "")
			}
			q.temporary = true
			return fail(model.SourceFailed, "")
		}
		if res.next != nil {
			u = res.next
			continue
		}
		if res.code != http.StatusOK {
			q.temporary = res.code >= 500
			if res.code == http.StatusTooManyRequests {
				q.retryAt = ipquality.RetryAt(res.retryAfter, c.now())
			}
			return fail(codeStatus(res.code), "")
		}
		return res.body, u, true
	}
}

type response struct {
	code       int
	body       []byte   // of a 200 only
	next       *url.URL // where a redirect points
	retryAfter string
}

var errTooLong = errors.New("response too long")

// once sends a single request and counts it in q.
func once(ctx context.Context, cl *http.Client, u *url.URL, r request, q *query) (response, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return response{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", r.accept)
	q.requests++
	start := time.Now()
	defer func() { q.millis += int(time.Since(start).Milliseconds()) }()
	resp, err := cl.Do(req)
	if err != nil {
		return response{}, err
	}
	defer resp.Body.Close()
	res := response{code: resp.StatusCode, retryAfter: resp.Header.Get("Retry-After")}
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		if next, err := resp.Location(); err == nil {
			res.next = next
		}
	case http.StatusOK:
		res.body, err = io.ReadAll(io.LimitReader(resp.Body, int64(r.limit)+1))
		if err != nil {
			return response{}, err
		}
		if len(res.body) > r.limit {
			return response{}, errTooLong
		}
	}
	return res, nil
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout()
}

// codeStatus is the source status of an HTTP status other than 200.
func codeStatus(code int) string {
	switch code {
	case http.StatusTooManyRequests:
		return model.SourceLimited
	case http.StatusUnauthorized, http.StatusForbidden:
		return model.SourceRefused
	}
	return model.SourceFailed
}
