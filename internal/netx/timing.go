package netx

import (
	"context"
	"crypto/tls"
	"net/http/httptrace"
	"sync"
	"time"

	"lanflow/internal/model"
)

// Timer measures the phases of one HTTPS request made with the context
// WithTimer returned.
type Timer struct {
	viaNode bool

	mu    sync.Mutex // the hooks run on the transport's goroutines
	begin time.Time  // the first request of a redirect chain
	hop   hopTimes   // the current one
}

// hopTimes are the moments of one round trip; zero = did not happen.
type hopTimes struct {
	start      time.Time
	dials      map[string]time.Time // when each TCP connect began, by address
	tcp        map[string]time.Duration
	tlsStart   time.Time
	tls        time.Duration // 0 = none
	conn       time.Time     // the connection was ready
	remote     string        // its address
	reused     bool
	firstBytes time.Time
}

// WithTimer returns a context that times the request made with it, and the
// Timer to read once the body has been read. viaNode says that the client
// goes through the core's local proxy (ViaPort): the TCP connection is then
// to this machine's own port, and the core answers CONNECT before it has
// reached the target, so neither TCP nor TLS says anything about the target
// and both are left out.
func WithTimer(ctx context.Context, viaNode bool) (context.Context, *Timer) {
	t := &Timer{viaNode: viaNode}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GetConn:              t.getConn,
		ConnectStart:         t.connectStart,
		ConnectDone:          t.connectDone,
		TLSHandshakeStart:    t.tlsHandshakeStart,
		TLSHandshakeDone:     func(tls.ConnectionState, error) { t.tlsHandshakeDone() },
		GotConn:              t.gotConn,
		GotFirstResponseByte: t.gotFirstByte,
	}), t
}

func (t *Timer) getConn(string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if t.begin.IsZero() {
		t.begin = now
	}
	t.hop = hopTimes{start: now, dials: map[string]time.Time{}, tcp: map[string]time.Duration{}}
}

func (t *Timer) connectStart(_, addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hop.dials != nil {
		t.hop.dials[addr] = time.Now()
	}
}

func (t *Timer) connectDone(_, addr string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if at, ok := t.hop.dials[addr]; ok && err == nil {
		t.hop.tcp[addr] = time.Since(at)
	}
}

func (t *Timer) tlsHandshakeStart() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hop.tlsStart = time.Now()
}

func (t *Timer) tlsHandshakeDone() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hop.tlsStart.IsZero() {
		t.hop.tls = max(1, time.Since(t.hop.tlsStart)) // Windows' clock may not have moved
	}
}

func (t *Timer) gotConn(info httptrace.GotConnInfo) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hop.conn, t.hop.reused = time.Now(), info.Reused
	if info.Conn != nil && info.Conn.RemoteAddr() != nil {
		t.hop.remote = info.Conn.RemoteAddr().String()
	}
}

func (t *Timer) gotFirstByte() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hop.firstBytes = time.Now()
}

// Timing returns the phases, with Total running until now, or nil when no
// response arrived. Setup is everything until the connection was ready
// (direct: DNS, TCP and TLS); FirstByte runs from there to the first byte
// of the response. After a redirect the phases are the last request's and
// Total covers them all. On a kept-alive connection nothing was set up:
// TCP, TLS and Setup are 0, as every part that was not measured; a part
// that was measured is at least 1.
func (t *Timer) Timing() *model.Timing {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := t.hop
	if h.conn.IsZero() || h.firstBytes.IsZero() {
		return nil
	}
	out := &model.Timing{ViaNode: t.viaNode, FirstByte: millis(h.firstBytes.Sub(h.conn)), Total: millis(time.Since(t.begin))}
	if h.reused {
		return out
	}
	out.Setup = millis(h.conn.Sub(h.start))
	if t.viaNode {
		return out
	}
	// A bound client's DNS queries go through the same dialer and fire the
	// connect hooks too, over UDP or TCP: only the connect to the address
	// the request went to counts.
	if d, ok := h.tcp[h.remote]; ok {
		out.TCP = millis(d)
	}
	if h.tls > 0 {
		out.TLS = millis(h.tls)
	}
	return out
}

// millis rounds up, so that what was measured is never 0.
func millis(d time.Duration) int {
	return max(1, int((d+time.Millisecond-1)/time.Millisecond))
}
