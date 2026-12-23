package iplist

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/model"
)

// The monotonic clock stands still while the computer sleeps: a time that
// carries its reading would make a list look younger than it is.
func TestListUpdateWallClock(t *testing.T) {
	p := newPublisher(t)
	p.s = New(Options{Dir: p.dir, URL: p.s.url}) // the real clock
	for _, step := range []string{"downloaded", "confirmed"} {
		p.update(model.SourceOK, Oracle)
		if at := p.status(Oracle).UpdatedAt; at.IsZero() || at != at.Round(0) {
			t.Errorf("%s: %v has a monotonic reading", step, at)
		}
	}
	if now := p.s.now(); now != now.Round(0) {
		t.Errorf("the clock of the store: %v has a monotonic reading", now)
	}
}

// waitCtx tells when somebody waits for its end.
type waitCtx struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func (c *waitCtx) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

// Remove ends the whole Update call, not only the list being downloaded,
// and also the calls waiting for that list.
func TestListUpdateClearedRest(t *testing.T) {
	p := newPublisher(t)
	ids := IDs(GroupNetwork)
	gate := make(chan struct{})
	a := p.files["tor"]
	a.wait = gate
	p.set("tor", a)

	results := make(chan map[string]string, 2)
	go func() { results <- p.s.Update(t.Context(), p.clients(), ids) }()
	for len(p.requests("tor")) == 0 {
		time.Sleep(time.Millisecond)
	}
	second := &waitCtx{Context: t.Context(), waiting: make(chan struct{})}
	go func() { results <- p.s.Update(second, p.clients(), []string{Tor, Google}) }()
	<-second.waiting
	if err := p.clear(); err != nil {
		t.Fatal(err)
	}
	close(gate)
	for range 2 {
		for id, got := range <-results {
			if got != model.SourceCanceled {
				t.Errorf("%s: %s after the clear", id, got)
			}
		}
	}
	if entries, _ := os.ReadDir(p.dir); len(entries) != 0 {
		t.Errorf("came back after the clear: %v", entries)
	}
	for _, st := range p.s.Status() {
		if st.Error != "" || st.Updating {
			t.Errorf("status after the clear: %+v", st)
		}
	}
	// A call made after the clear is not affected.
	p.update(model.SourceOK, ids...)
}

// An update begun while Remove is at work must not lose its temp file to it
// and fail: it is either canceled or writes after the clear.
func TestListUpdateDuringClear(t *testing.T) {
	p := newPublisher(t)
	first, google := p.s.lists[0].parts[0], p.s.lists[2]
	first.mu.Lock() // stops Remove before the first file
	cleared := make(chan error, 1)
	go func() { cleared <- p.clear() }()
	time.Sleep(20 * time.Millisecond)
	p.s.mu.Lock()
	gen := google.gen
	p.s.mu.Unlock()

	h := &header{}
	b := newBuilder()
	b.finish(h)
	err := p.s.install(google, google.parts[0], gen, h, true, func(w io.Writer) error {
		first.mu.Unlock()
		if err := <-cleared; err != nil {
			t.Error(err)
		}
		return b.writeBody(w)
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("install: %v", err)
	}
	if entries, _ := os.ReadDir(p.dir); err != nil && len(entries) != 0 {
		t.Errorf("left: %v", entries)
	}
}

// atEOF calls f when the body of the named file was read to its end.
func (p *publisher) atEOF(name string, f func()) []*http.Client {
	return []*http.Client{{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		resp, err := p.srv.Client().Transport.RoundTrip(r)
		if err == nil && r.URL.Path == "/"+name {
			resp.Body = &eofBody{resp.Body, f}
		}
		return resp, err
	})}}
}

type eofBody struct {
	io.ReadCloser
	f func()
}

func (b *eofBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.f()
	}
	return n, err
}

// A list of several files is not up to date when the update ended after
// the first of them.
func TestListUpdateInterrupted(t *testing.T) {
	for _, tc := range []struct{ list, first, next, want, wantErr string }{
		{DROP, "drop-v4", "drop-v6", model.SourceCanceled, model.SourceLimited}, // the older error stays
		{DROP, "drop-v4", "drop-v6", model.SourceTimeout, model.SourceTimeout},
		{Cloudflare, "cloudflare-v4", "cloudflare-v6", model.SourceCanceled, model.SourceLimited},
	} {
		t.Run(tc.list+" "+tc.want, func(t *testing.T) {
			p := newPublisher(t)
			good := p.files[tc.next]
			p.set(tc.next, answer{status: http.StatusTooManyRequests})
			p.update(model.SourceLimited, tc.list)
			p.set(tc.next, good)
			before := len(p.requests(tc.next))
			// Something new, so that there is a body.
			a := p.files[tc.first]
			a.header = tag(`"next"`)
			p.set(tc.first, a)

			ctx, cancel := context.WithCancel(t.Context())
			if tc.want == model.SourceTimeout {
				ctx, cancel = context.WithTimeout(t.Context(), time.Second)
			}
			defer cancel()
			clients := p.atEOF(tc.first, func() {
				if tc.want == model.SourceCanceled {
					cancel()
				}
				<-ctx.Done()
			})
			if got := p.s.Update(ctx, clients, []string{tc.list})[tc.list]; got != tc.want {
				t.Errorf("update = %s, want %s", got, tc.want)
			}
			if n := len(p.requests(tc.next)) - before; n != 0 {
				t.Errorf("%d requests for %s after the end", n, tc.next)
			}
			if st := p.status(tc.list); st.Error != tc.wantErr {
				t.Errorf("error = %q, want %q", st.Error, tc.wantErr)
			}
			// Ending after the last file changes nothing: all is there.
			p.update(model.SourceOK, tc.list)
		})
	}
}

// An expired version is no measure for the next one: a publisher's big
// change must not keep the list from ever being updated again.
func TestListUpdateAfterExpiry(t *testing.T) {
	const day = 24 * time.Hour
	at := func(s string) http.Header { return http.Header{"Last-Modified": {s}} }
	for _, tc := range []struct {
		name string
		next answer
		ever bool // accepted once the old version expired
	}{
		{"half gone", answer{body: torSample(400), header: at("Wed, 23 Dec 2026 05:51:21 GMT")}, true},
		{"published earlier", answer{body: torSample(1000), header: at("Wed, 23 Dec 2026 05:51:19 GMT")}, true},
		{"too few", answer{body: torSample(299), header: at("Wed, 23 Dec 2026 05:51:21 GMT")}, false},
		{"private address", answer{body: torSample(1000) + "192.168.1.1\n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPublisher(t)
			p.set("tor", answer{body: torSample(1000), header: at("Wed, 23 Dec 2026 05:51:20 GMT")})
			p.update(model.SourceOK, Tor)
			p.set("tor", tc.next)
			p.pass(day - time.Second)
			p.update(model.SourceInvalid, Tor)
			p.pass(time.Second)
			if !tc.ever {
				p.update(model.SourceInvalid, Tor)
				if st := p.status(Tor); st.Entries != 1000 || !st.Expired {
					t.Errorf("the old version: %+v", st)
				}
				return
			}
			p.update(model.SourceOK, Tor)
			if st := p.status(Tor); st.Expired || st.Error != "" {
				t.Errorf("after the update: %+v", st)
			}
			p.lookup("185.220.101.7", []string{Tor}, []string{Tor}, "tor 185.220.101.7/32")
		})
	}
	// Each file of a list is measured by its own age.
	p := newPublisher(t)
	p.set("drop-v4", answer{body: drop4Sample(1200, dropAt)})
	p.update(model.SourceOK, DROP)
	p.pass(2 * day)
	p.set("drop-v4", answer{status: http.StatusServiceUnavailable})
	p.update(model.SourceFailed, DROP) // confirms the other two
	p.set("drop-v4", answer{body: drop4Sample(600, dropAt-1)})
	p.set("drop-v6", answer{body: strings.Replace(drop6Sample(30), fmt.Sprint(dropAt), fmt.Sprint(dropAt-1), 1)})
	p.update(model.SourceInvalid, DROP)
	if h := p.s.lists[5].parts[0].h; h.Entries != 600 {
		t.Errorf("drop-v4 has %d entries", h.Entries)
	}
	if h := p.s.lists[5].parts[1].h; !h.Published.Equal(time.Unix(dropAt, 0)) {
		t.Errorf("drop-v6, not expired, went back to %v", h.Published)
	}
}

// Remove ends and deletes the lists it names, in the middle of an Update
// call too, and leaves the others alone.
func TestListUpdateRemoved(t *testing.T) {
	p := newPublisher(t)
	p.update(model.SourceOK, Tor, Google, DROP)
	gate := make(chan struct{})
	a := p.files["tor"]
	a.header, a.wait = nil, gate
	p.set("tor", a)
	results := make(chan map[string]string, 1)
	go func() { results <- p.s.Update(t.Context(), p.clients(), []string{Tor, Google, DROP}) }()
	for len(p.requests("tor")) < 2 {
		time.Sleep(time.Millisecond)
	}
	google := len(p.requests("google"))
	if err := p.s.Remove([]string{Tor, Google}); err != nil {
		t.Fatal(err)
	}
	close(gate)
	want := map[string]string{Tor: model.SourceCanceled, Google: model.SourceCanceled, DROP: model.SourceOK}
	if got := <-results; !maps.Equal(got, want) {
		t.Errorf("the update in progress: %v", got)
	}
	if n := len(p.requests("google")); n != google {
		t.Error("asked for a list removed before its turn")
	}
	p.lookup("45.9.1.1", []string{Tor, Google, DROP}, []string{DROP}, "drop 45.9.0.0/16 SBL2,SBL3", "drop 45.8.0.0/14 SBL1")
	if st := p.status(Google); st != (model.ProbeList{ID: Google, Group: GroupNetwork}) {
		t.Errorf("status of a removed list: %+v", st)
	}
	entries, _ := os.ReadDir(p.dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "drop-") {
			t.Errorf("left: %s", e.Name())
		}
	}
	if len(entries) < 3 {
		t.Errorf("only %d files of DROP are left", len(entries))
	}
}

// Covering leaves out only what is known not to have the address's family.
func TestListLookupCovering(t *testing.T) {
	p := newPublisher(t)
	ids := []string{Tor, Oracle, Cloudflare}
	covering := func(ip string, want ...string) {
		t.Helper()
		if got := p.s.Covering(netip.MustParseAddr(ip), ids); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", ip, got, want)
		}
	}
	covering("2606:4700::1", ids...) // nothing is known yet
	p.set("cloudflare-v6", answer{status: 500})
	p.update(model.SourceOK, Tor, Oracle)
	p.update(model.SourceFailed, Cloudflare)
	covering("2606:4700::1", Cloudflare) // its IPv6 file is missing
	covering("::ffff:104.16.0.1", ids...)
	p.pass(30 * 24 * time.Hour) // all expired
	covering("104.16.0.1", ids...)
	covering("2606:4700::1", Cloudflare)
}

// Which files of a list are missing, and which families it has, is read
// from the files: it is still known after a restart, when the error of the
// update is not.
func TestListStatusCoverage(t *testing.T) {
	p := newPublisher(t)
	type cover struct {
		partial   bool
		ip4, ip6  int
		err       string
		published bool
	}
	check := func(when, id string, want cover) {
		t.Helper()
		st := p.status(id)
		if got := (cover{st.Partial, st.IPv4, st.IPv6, st.Error, st.Entries > 0}); got != want {
			t.Errorf("%s, %s: %+v, want %+v", when, id, got, want)
		}
	}
	check("before", Cloudflare, cover{}) // nothing at all is not a part
	for _, name := range []string{"cloudflare-v6", "drop-asn"} {
		p.set(name, answer{status: 503})
	}
	p.update(model.SourceOK, Tor, Google)
	p.update(model.SourceFailed, Cloudflare, DROP)
	for _, when := range []string{"updated", "restarted"} {
		failed := model.SourceFailed
		if when == "restarted" {
			p.s, failed = p.open(), ""
		}
		check(when, Cloudflare, cover{true, 8, 0, failed, true})
		check(when, DROP, cover{true, 600, 30, failed, true})
		check(when, Tor, cover{false, 400, 0, "", true}) // whole, and without IPv6
		if st := p.status(Google); st.Partial || st.IPv4 == 0 || st.IPv4+st.IPv6 != st.Entries {
			t.Errorf("%s: %+v", when, st)
		}
		p.pass(retrySteps[0])
		if due := p.s.Due([]string{Tor, Cloudflare, DROP}); !slices.Equal(due, []string{Cloudflare, DROP}) {
			t.Errorf("%s: due %q", when, due)
		}
	}
	// The files that were missing arrive.
	p.set("cloudflare-v6", answer{body: cf6Sample})
	p.set("drop-asn", answer{body: asnSample(120)})
	p.update(model.SourceOK, Cloudflare, DROP)
	check("whole", Cloudflare, cover{false, 8, 3, "", true})
	check("whole", DROP, cover{false, 600, 30, "", true})
	if st := p.status(DROP); st.Entries != 750 {
		t.Errorf("DROP has %d entries", st.Entries)
	}
	// One file cannot be read any more.
	for _, name := range []string{"cloudflare-v6.bin", "cloudflare-v6.prev.bin"} {
		if err := os.WriteFile(filepath.Join(p.dir, name), []byte("damaged"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p.s = p.open()
	check("damaged", Cloudflare, cover{true, 8, 0, "", true})
}
