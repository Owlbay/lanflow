// Package locate finds where nodes really exit and analyses the path.
//
// Exported signatures are a stable contract; bodies live in the other
// files of this package. See docs/exit-map.md (§1, §3, §4A).
package locate

import (
	"context"
	"net/http"
	"time"

	"lanflow/internal/model"
)

// TraceURL is the Cloudflare trace endpoint used for probes.
const TraceURL = "https://www.cloudflare.com/cdn-cgi/trace"

// SelectFunc switches the hidden LANFLOW-PROBE group to node (via the controller).
type SelectFunc func(ctx context.Context, node string) error

// Locator caches probe results (24 h, their places for good) in a JSON file
// and looks IPs up in the core's GeoIP (MMDB, country) and ASN databases.
type Locator struct{ l *locator }

// New returns a Locator. cachePath is a JSON file; mmdbPath and asnPath are
// the core's geoip.metadb (or Country.mmdb) and GeoLite2-ASN.mmdb; missing
// databases degrade gracefully (fields left empty).
func New(cachePath, mmdbPath, asnPath string) *Locator {
	return &Locator{newLocator(cachePath, mmdbPath, asnPath)}
}

// Guess answers without network: a probe cached within 24 h, else the place an
// older one found or the node-name guess (Source LocateName), else
// LocateUnknown.
func (l *Locator) Guess(node string) model.ExitInfo { return l.l.guess(node) }

// Countries are the ISO codes of the countries that nodes were last measured
// to exit in, however long ago, by node.
func (l *Locator) Countries() map[string]string { return l.l.countries() }

// Probe measures node: selects it in LANFLOW-PROBE via sel, fetches
// TraceURL through 127.0.0.1:probePort (netx.ViaPort), parses ip/loc/colo,
// looks the IP up, caches and returns. One probe at a time (serialized).
func (l *Locator) Probe(ctx context.Context, sel SelectFunc, probePort int, node string) (model.ExitInfo, error) {
	return l.l.probe(ctx, sel, probePort, node)
}

// Record is the second half of Probe, for a caller that took the trace
// itself (Trace): it looks tr.IP up, caches the result for node as
// measured at measuredAt, with rtt, how long the trace took (Analyze
// checks it against the distance), and returns it. An error means only
// that the cache file was not written: the returned info is valid all the
// same. Its places are filled in from one another (Exit.Place from the
// trace, Place from the database), so do not compare them as evidence.
func (l *Locator) Record(node string, tr TraceResult, measuredAt time.Time, rtt time.Duration) (model.ExitInfo, error) {
	return l.l.record(node, tr, measuredAt, rtt)
}

// Direct fetches TraceURL over the physical interface (netx.PhysicalDirect,
// so a TUN cannot capture it) and returns the user's public endpoint with
// BoundIface set. It fails, never falling back to an unbound request, when
// there is no physical interface or the socket cannot be bound.
func (l *Locator) Direct(ctx context.Context) (model.EndpointInfo, error) { return l.l.direct(ctx) }

// MeasurePastVPN has Direct measure over the clients of client, on a phone,
// where no socket can be bound to an interface; the endpoint then has PastVPN
// set. client fails while the VPN takes the app's requests. It is asked again
// after the request, whose result is dropped when it fails then. Call it
// before the first Direct.
func (l *Locator) MeasurePastVPN(client func(ctx context.Context, timeout time.Duration) (*http.Client, error)) {
	l.l.pastVPN = client
}

// Reset forgets every cached probe (memory and file). Results are cached by
// node name: after a subscription update the same name may be a different
// server, which the old entry would still describe until it is probed again.
func (l *Locator) Reset() error { return l.l.reset() }

// Lookup resolves an IP offline (country place + ISP + ASN).
func (l *Locator) Lookup(ip string) model.EndpointInfo { return l.l.lookup(ip) }

// LookupCountry resolves only an IP's ISO country code offline without opening
// the ASN database.
func (l *Locator) LookupCountry(ip string) string { return l.l.lookupCountryCode(ip) }

// ReleaseIdle releases off-heap MMDB buffers that have been idle for at least
// maxIdle (or immediately when maxIdle <= 0). Databases reload lazily on next lookup.
func (l *Locator) ReleaseIdle(maxIdle time.Duration) { l.l.releaseIdle(maxIdle) }

// Analyze fills info.Entry (from entryIP = the connection's
// remoteDestination, looked up offline), info.Path and info.PathNote:
// PathChain when chainHops > 1; PathSuspicious when the exit IP's country
// differs from the colo's country or the name's country differs from the
// measured one (note e.g. "名称为台湾，实测出口在香港"); PathRelay when
// entry and exit cities differ; else PathDirect.
func (l *Locator) Analyze(info *model.ExitInfo, entryIP string, chainHops int) {
	l.l.analyze(info, entryIP, chainHops)
}
