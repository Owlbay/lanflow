package netx

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
)

// slow is a delay the tests put into one phase; no local step takes as long.
const slow = 300 * time.Millisecond

const slowMs = int(slow / time.Millisecond)

// timedGet reads url with client and returns the timing.
func timedGet(t *testing.T, client *http.Client, url string, viaNode bool) *model.Timing {
	t.Helper()
	ctx, timer := WithTimer(context.Background(), viaNode)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	tm := timer.Timing()
	if tm == nil {
		t.Fatal("Timing = nil after a response")
	}
	return tm
}

func trustAll(c *http.Client) *http.Client {
	c.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	return c
}

func tlsServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	ts := httptest.NewTLSServer(h)
	t.Cleanup(ts.Close)
	return ts
}

// connectProxy answers CONNECT at once and reaches the target only after
// slow, as the core does with a distant node.
func connectProxy(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				time.Sleep(slow)
				up, err := net.Dial("tcp", req.Host)
				if err != nil {
					return
				}
				defer up.Close()
				go io.Copy(up, br)
				io.Copy(c, up)
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// Through the local proxy the connect to this machine's own port is not
// reported as the target's, and Setup includes reaching the node.
func TestTimingViaNode(t *testing.T) {
	ts := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	tm := timedGet(t, trustAll(ViaPort(connectProxy(t), 10*time.Second)), ts.URL, true)
	if !tm.ViaNode || tm.TCP != 0 || tm.TLS != 0 {
		t.Errorf("timing = %+v, want no TCP or TLS via a node", tm)
	}
	if tm.Setup < slowMs || tm.FirstByte < 1 || tm.Total < tm.Setup {
		t.Errorf("timing = %+v, want Setup >= %d", tm, slowMs)
	}
}

// slowDNS relays to a fakeDNS after slow.
func slowDNS(t *testing.T, ip string) netip.AddrPort {
	t.Helper()
	up := net.UDPAddrFromAddrPort(fakeDNS(t, ip))
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		for {
			buf := make([]byte, 1500)
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			go func() {
				time.Sleep(slow)
				c, err := net.DialUDP("udp4", nil, up)
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				c.Write(buf[:n])
				out := make([]byte, 1500)
				if n, err := c.Read(out); err == nil {
					pc.WriteTo(out[:n], from)
				}
			}()
		}
	}()
	return netip.MustParseAddrPort(pc.LocalAddr().String())
}

// The bound client's DNS queries fire the connect hooks as well; they
// count in Setup and not in TCP.
func TestTimingDirectExcludesDNS(t *testing.T) {
	stubBind(t, func(string, string, uintptr, int) error { return nil })
	ts := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	b := newBound(netinfo.Physical{Index: 3}, []netip.AddrPort{slowDNS(t, "203.0.113.7")})
	var udp atomic.Int32
	c := trustAll(DirectFresh(10 * time.Second))
	c.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{ConnectStart: func(network, _ string) {
			if strings.HasPrefix(network, "udp") {
				udp.Add(1)
			}
		}})
		if _, err := b.lookup(ctx, "trace.example.test"); err != nil {
			return nil, err
		}
		return b.dialer.DialContext(ctx, network, ts.Listener.Addr().String())
	}
	tm := timedGet(t, c, ts.URL, false)
	if udp.Load() == 0 {
		t.Fatal("the DNS query fired no connect hook: the test proves nothing")
	}
	if tm.ViaNode || tm.TCP < 1 || tm.TCP >= slowMs || tm.TLS < 1 {
		t.Errorf("timing = %+v, want TCP without the %d ms of DNS", tm, slowMs)
	}
	if tm.Setup < slowMs || tm.Total < tm.Setup {
		t.Errorf("timing = %+v, want DNS in Setup", tm)
	}
}

func TestTimingFirstByte(t *testing.T) {
	ts := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			time.Sleep(slow)
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if r.URL.Path == "/late" {
			time.Sleep(slow)
		}
		io.WriteString(w, "ok")
	})
	if tm := timedGet(t, trustAll(DirectFresh(10*time.Second)), ts.URL+"/late", false); tm.FirstByte < slowMs || tm.Setup >= slowMs {
		t.Errorf("late answer: %+v", tm)
	}
	if tm := timedGet(t, trustAll(DirectFresh(10*time.Second)), ts.URL+"/moved", false); tm.FirstByte >= slowMs || tm.Total < slowMs {
		t.Errorf("redirect: %+v, want the last request's phases and the whole Total", tm)
	}
}

// A kept-alive connection was not set up by this request.
func TestTimingReused(t *testing.T) {
	ts := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	c := ts.Client()
	if tm := timedGet(t, c, ts.URL, false); tm.TCP < 1 || tm.TLS < 1 || tm.Setup < 1 {
		t.Errorf("first = %+v", tm)
	}
	if tm := timedGet(t, c, ts.URL, false); tm.TCP != 0 || tm.TLS != 0 || tm.Setup != 0 || tm.FirstByte < 1 || tm.Total < 1 {
		t.Errorf("reused = %+v", tm)
	}
}

// A part that took no time by the clock, which stands still here as it does
// for milliseconds on Windows, was still measured.
func TestTimingClockStill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, timer := WithTimer(t.Context(), false)
		const addr = "192.0.2.1:443"
		timer.getConn(addr)
		timer.connectStart("tcp", addr)
		timer.connectDone("tcp", addr, nil)
		timer.tlsHandshakeStart()
		timer.tlsHandshakeDone()
		timer.gotConn(httptrace.GotConnInfo{})
		timer.hop.remote = addr
		timer.gotFirstByte()
		if tm := timer.Timing(); tm == nil || *tm != (model.Timing{TCP: 1, TLS: 1, Setup: 1, FirstByte: 1, Total: 1}) {
			t.Errorf("Timing = %+v, want 1 for each part", tm)
		}
	})
}

func TestTimingWithoutResponse(t *testing.T) {
	ts := httptest.NewServer(nil)
	url := ts.URL
	ts.Close()
	ctx, timer := WithTimer(context.Background(), false)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if _, err := DirectFresh(3 * time.Second).Do(req); err == nil {
		t.Fatal("the server is closed")
	}
	if tm := timer.Timing(); tm != nil {
		t.Errorf("Timing = %+v, want nil", tm)
	}
}

func TestDirectFreshOpensNewConnections(t *testing.T) {
	seen := map[string]bool{}
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen[r.RemoteAddr] = true }))
	defer ts.Close()
	c := DirectFresh(3 * time.Second)
	for range 2 {
		resp, err := c.Get(ts.URL)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if len(seen) != 2 {
		t.Errorf("connections = %d, want 2", len(seen))
	}
}
