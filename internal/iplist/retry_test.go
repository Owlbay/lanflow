package iplist

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/model"
)

// A list whose update failed is left alone for longer and longer; asking for
// it goes on being possible, and a good answer or its removal ends the wait.
func TestListRetrySteps(t *testing.T) {
	p := newPublisher(t)
	good := p.files["google"]
	p.set("google", answer{status: 503})
	due := func(want bool) {
		t.Helper()
		for name, got := range map[string][]string{"due": p.s.Due([]string{Google}), "missing": p.s.Missing([]string{Google})} {
			if (len(got) == 1) != want {
				t.Fatalf("%s = %q, want %v", name, got, want)
			}
		}
	}
	due(true)
	for _, wait := range []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour, 6 * time.Hour} {
		p.update(model.SourceFailed, Google)
		due(false)
		p.pass(wait - time.Second)
		due(false)
		p.pass(time.Second)
		due(true)
	}

	// The clock is set back: the wait must not last until it catches up.
	p.update(model.SourceFailed, Google)
	due(false)
	p.pass(-48 * time.Hour)
	due(true)

	p.update(model.SourceFailed, Google)
	due(false)
	if err := p.clear(); err != nil {
		t.Fatal(err)
	}
	due(true)

	p.set("google", good)
	p.update(model.SourceOK, Google)
	if got := p.s.Missing([]string{Google}); len(got) != 0 {
		t.Errorf("missing %q", got)
	}
}

// A good update starts the steps anew; the version from before is used
// meanwhile.
func TestListRetryAfterSuccess(t *testing.T) {
	p := newPublisher(t)
	good := p.files["google"]
	p.update(model.SourceOK, Google)
	p.pass(25 * time.Hour)
	for range 2 {
		p.set("google", answer{status: 503})
		p.update(model.SourceFailed, Google)
		p.lookup("34.1.208.1", []string{Google}, []string{Google}, "google 34.1.208.0/20 Google Cloud,africa-south1")
		p.pass(10 * time.Minute)
		if got := p.s.Due([]string{Google}); len(got) != 1 {
			t.Fatal("not due 10 minutes after the first failure")
		}
		if got := p.s.Missing([]string{Google}); len(got) != 0 {
			t.Fatal("an old version counts as none")
		}
		p.set("google", good)
		p.update(model.SourceOK, Google)
		p.pass(25 * time.Hour)
	}
}

// After a 429 no other way and no other file of the publisher is tried, and
// the list waits as long as it says. A refusal is tried the other way once.
func TestListLimited(t *testing.T) {
	for _, c := range []struct {
		name  string
		a     answer
		want  string
		asked int
		wait  time.Duration
	}{
		{"seconds", answer{status: 429, header: http.Header{"Retry-After": {"7200"}}}, model.SourceLimited, 1, 2 * time.Hour},
		{"date", answer{status: 429, header: http.Header{"Retry-After": {"Wed, 23 Dec 2026 08:30:00 GMT"}}}, model.SourceLimited, 1, 30 * time.Minute},
		{"far off", answer{status: 429, header: http.Header{"Retry-After": {"99999999"}}}, model.SourceLimited, 1, 24 * time.Hour},
		{"not said", answer{status: 429}, model.SourceLimited, 1, 10 * time.Minute},
		{"403", answer{status: 403}, model.SourceRefused, 2, 10 * time.Minute},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPublisher(t)
			p.set("cloudflare-v4", c.a)
			clients := append(p.clients(), p.srv.Client())
			if got := p.s.Update(t.Context(), clients, []string{Cloudflare})[Cloudflare]; got != c.want {
				t.Fatalf("update = %q, want %q", got, c.want)
			}
			if got := len(p.requests("cloudflare-v4")); got != c.asked {
				t.Errorf("%d requests, want %d", got, c.asked)
			}
			if got := len(p.requests("cloudflare-v6")); (got != 0) != (c.want != model.SourceLimited) {
				t.Errorf("%d requests for the other file", got)
			}
			p.pass(c.wait - time.Second)
			if got := p.s.Due([]string{Cloudflare}); len(got) != 0 {
				t.Error("due too early")
			}
			p.pass(time.Second)
			if got := p.s.Due([]string{Cloudflare}); len(got) != 1 {
				t.Errorf("not due after %v", c.wait)
			}
		})
	}
}

// A file that stops coming, or comes in drops, is given up; one that is
// merely slow is not. The clock is that of a synctest bubble: it moves on only
// while everything waits, so a busy machine makes no file look stalled.
func TestListStall(t *testing.T) {
	const stall = 200 * time.Millisecond
	body := torSample(400)
	for _, c := range []struct {
		name  string
		first int // sent at once
		chunk int // then every pause
		pause time.Duration
		want  string
	}{
		{"stops", 2000, 0, 0, model.SourceTimeout},
		{"never starts", 0, 0, 0, model.SourceTimeout},
		{"drops", 100, 1, 10 * time.Millisecond, model.SourceTimeout},
		{"slow", 0, stallBytes / 2, 30 * time.Millisecond, model.SourceOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				l := newPipeListener()
				srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusOK)
					send := func(s string) { _, _ = w.Write([]byte(s)); w.(http.Flusher).Flush() }
					send(body[:c.first])
					for rest := body[c.first:]; rest != ""; {
						if c.chunk == 0 {
							<-r.Context().Done()
							hangUp()
						}
						select {
						case <-r.Context().Done():
							hangUp()
						case <-time.After(c.pause):
						}
						n := min(c.chunk, len(rest))
						send(rest[:n])
						rest = rest[n:]
					}
				})}}
				srv.StartTLS()
				defer srv.Close()
				client := srv.Client()
				client.Transport.(*http.Transport).DialContext = l.dial
				s := New(Options{Dir: t.TempDir(), URL: func(string) string { return srv.URL }, Stall: stall})
				start := time.Now()
				if got := s.Update(t.Context(), []*http.Client{client}, []string{Tor})[Tor]; got != c.want {
					t.Errorf("update = %q, want %q", got, c.want)
				}
				if took := time.Since(start); c.want == model.SourceTimeout && took > 3*time.Second {
					t.Errorf("given up after %v", took)
				}
				if got := s.Due([]string{Tor}); slices.Contains(got, Tor) {
					t.Error("due right after")
				}
			})
		})
	}
}

// pipeListener is the listener of a server inside a synctest bubble: each
// dial is a net.Pipe. With a socket the clock of the bubble would never move,
// as nothing tells a read that waits for the network from one that is stuck.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

// Addr is an address the certificate of httptest is good for.
func (l *pipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443}
}

func (l *pipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
