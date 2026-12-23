package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"lanflow/internal/iplist"
	"lanflow/internal/model"
)

// Of a list of several files some may never arrive. That is still told
// after a restart, when the error of the download is not; checking the exit
// alone downloads nothing, and the next whole check gets the rest.
func TestProbeListsPartialAfterRestart(t *testing.T) {
	st, pub := newSites(), newPublishers()
	h, _ := listHarness(t, st, pub)
	unknownNetwork(st, h)
	startCore(t, h)
	missing := []string{listURLs[iplist.Cloudflare][1], listURLs[iplist.DROP][2]}
	pub.set(func() {
		for _, u := range missing {
			pub.fail[u] = errors.New("refused")
		}
	})
	changeProbe(t, h, func(set *model.ProbeSettings) { set.NetworkLists, set.SpamhausDROP = true, true })
	check := func(when, err string, partial bool) {
		t.Helper()
		lists := waitLists(t, h)
		for _, id := range []string{iplist.Cloudflare, iplist.DROP} {
			if l := lists[id]; l.Partial != partial || l.Error != err || l.IPv4 == 0 || (l.IPv6 == 0) != (partial && id == iplist.Cloudflare) {
				t.Errorf("%s: %+v", when, l)
			}
		}
		if l := lists[iplist.Tor]; l.Partial || l.IPv4 != 400 || l.IPv6 != 0 {
			t.Errorf("%s: %+v", when, l)
		}
	}
	check("downloaded", model.SourceFailed, true)

	// As a restart leaves it: the files, and nothing in memory.
	h.s.lists = iplist.New(iplist.Options{Dir: filepath.Join(h.dir, ipIntelDir), Now: h.s.d.now})
	h.s.listsChanged()
	pub.asked()
	probeIP(t, h, node, false)
	check("restarted", "", true)
	if asked := pub.asked(); len(asked) != 0 {
		t.Errorf("checking without the online sources asked for %q", asked)
	}

	pub.set(func() { clear(pub.fail) })
	probeIP(t, h, node, true)
	refreshed(t, h, pub, 5)
	check("checked", "", false)
	asked := pub.asked()
	for _, u := range missing {
		if !slices.Contains(asked, "via "+u) {
			t.Errorf("%s was not asked for: %q", u, asked)
		}
	}
}
