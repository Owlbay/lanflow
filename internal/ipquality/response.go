package ipquality

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"lanflow/internal/model"
)

// MaxBody is the largest response body that is read; a longer one makes
// the source SourceInvalid.
const MaxBody = 64 << 10

// How long a source that answered 429 is left alone.
const (
	limitedPause = 15 * time.Minute // without a usable Retry-After
	maxPause     = time.Hour
)

// Response is the outcome of one request to a source.
type Response struct {
	Code   int // HTTP status, 0 when no response arrived
	Header http.Header
	Body   []byte    // from ReadBody
	Err    error     // the request or reading the body failed
	At     time.Time // when the response arrived; Retry-After counts from here
	Millis int
	Timing *model.Timing // nil when not measured
}

// ReadBody reads a body for Response.Body. It stops one byte after
// MaxBody, which is how Parser.Fact knows that the body was too long.
func ReadBody(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, MaxBody+1))
}

// Status is the Source* status of the exchange before the body is looked
// at: SourceOK means that there is a body to parse.
func (r Response) Status() string {
	switch {
	case r.Code == http.StatusTooManyRequests:
		return model.SourceLimited
	case r.Code == http.StatusUnauthorized, r.Code == http.StatusForbidden:
		return model.SourceRefused
	case r.Code != 0 && r.Code != http.StatusOK:
		return model.SourceFailed
	case r.Err != nil:
		return errStatus(r.Err)
	case r.Code == 0:
		return model.SourceFailed
	}
	return model.SourceOK
}

// Temporary reports whether the exchange failed in a way that may pass (a
// timeout, a 5xx or a network error): only these count towards pausing the
// source.
func (r Response) Temporary() bool {
	switch r.Status() {
	case model.SourceTimeout:
		return true
	case model.SourceFailed:
		return r.Code == 0 || r.Code == http.StatusOK || r.Code >= 500
	}
	return false
}

// Retryable reports whether the request may be repeated within the run:
// after a timeout or a 5xx only.
func (r Response) Retryable() bool {
	return r.Status() == model.SourceTimeout || r.Code >= 500
}

// Attempt is the exchange as Pauses counts it. status is the final status
// (Parser.Fact), which also covers the body.
func (r Response) Attempt(source, status string) Attempt {
	return Attempt{Source: source, Status: status, Temporary: r.Temporary(), RetryAt: r.retryAt()}
}

// retryAt is when a source that answered 429 may be asked again, zero for
// any other response.
func (r Response) retryAt() time.Time {
	if r.Code != http.StatusTooManyRequests {
		return time.Time{}
	}
	return RetryAt(r.Header.Get("Retry-After"), r.At)
}

// RetryAt is when a source whose 429 arrived at the given time may be asked
// again (Attempt.RetryAt), from its Retry-After header: 15 minutes later
// without a usable value, at most an hour later.
func RetryAt(header string, at time.Time) time.Time {
	return at.Round(0).Add(retryAfter(header, at))
}

// retryAfter reads a Retry-After value (seconds or an HTTP date) as a
// duration from now, at most maxPause. Without a usable value it is
// limitedPause.
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return limitedPause
	}
	if strings.Trim(v, "0123456789") == "" {
		n, err := strconv.Atoi(v)
		if err != nil || n > int(maxPause/time.Second) {
			return maxPause // more than fits an int, or than is waited for
		}
		return time.Duration(n) * time.Second
	}
	t, err := http.ParseTime(v)
	if err != nil {
		return limitedPause
	}
	return min(max(t.Sub(now.Round(0)), 0), maxPause)
}

func errStatus(err error) string {
	var t interface{ Timeout() bool }
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &t) && t.Timeout():
		return model.SourceTimeout
	case errors.Is(err, context.Canceled):
		return model.SourceCanceled
	}
	return model.SourceFailed
}
