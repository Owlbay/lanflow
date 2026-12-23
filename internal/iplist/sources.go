package iplist

import (
	"slices"
	"time"

	"lanflow/internal/model"
)

// List IDs (model.ProbeList.ID, model.ListHit.List).
const (
	Tor        = "tor"
	AWS        = "aws"
	Google     = "google"
	Oracle     = "oracle"
	Cloudflare = "cloudflare"
	Apple      = "apple"
	DROP       = "drop"
)

// Groups are what the user turns on (model.ProbeList.Group).
const (
	GroupNetwork = "network" // clouds, CDN and Tor
	GroupRelay   = "relay"   // iCloud Private Relay
	GroupDROP    = "drop"    // Spamhaus DROP
)

// source is one published file. Each is kept in a file of its own, so a
// list made of several can be asked for and replaced one by one.
type source struct {
	name  string // base name of the stored file
	url   string
	max   int64 // largest accepted body, decompressed
	min   int   // fewest entries of a plausible file
	parse parser
	// modified: Last-Modified is when the list was published. Not set for
	// Cloudflare, where it is when that edge cached the file and differs
	// between edges.
	modified bool
	// md5 names the response header with the base64 MD5 of the body.
	md5 string
}

// list is one network list and its state.
type list struct {
	id, group string
	refresh   time.Duration // due for an update after
	expire    time.Duration // no longer used after
	parts     []*part

	// Guarded by Store.mu.
	running *run   // the update in progress, nil when none
	err     string // status of the last failed update
	// failures counts the updates that failed since the last good one, the
	// last at failedAt: Due leaves the list alone for retryIn after it.
	failures int
	failedAt time.Time
	retryIn  time.Duration
	gen      int // counts the removals: an update begun before one must not write
}

// newLists is the table of spec §8, the big Apple file last.
func newLists() []*list {
	const (
		mb  = 1 << 20
		day = 24 * time.Hour
	)
	mk := func(id, group string, refresh, expire time.Duration, srcs ...source) *list {
		l := &list{id: id, group: group, refresh: refresh, expire: expire}
		for _, s := range srcs {
			l.parts = append(l.parts, &part{source: s})
		}
		return l
	}
	return []*list{
		mk(Tor, GroupNetwork, 6*time.Hour, day, source{
			name: "tor", url: "https://check.torproject.org/torbulkexitlist",
			max: mb, min: 300, parse: parseLines(v4Only), modified: true}),
		mk(AWS, GroupNetwork, day, 7*day, source{
			name: "aws", url: "https://ip-ranges.amazonaws.com/ip-ranges.json",
			max: 8 * mb, min: 8000, parse: parseAWS, md5: "X-Amz-Meta-Content-Md5"}),
		mk(Google, GroupNetwork, day, 7*day, source{
			name: "google", url: "https://www.gstatic.com/ipranges/cloud.json",
			max: mb, min: 500, parse: parseGoogle}),
		mk(Oracle, GroupNetwork, day, 7*day, source{
			name: "oracle", url: "https://docs.oracle.com/en-us/iaas/tools/public_ip_ranges.json",
			max: mb, min: 500, parse: parseOracle}),
		mk(Cloudflare, GroupNetwork, day, 7*day, source{
			name: "cloudflare-v4", url: "https://www.cloudflare.com/ips-v4",
			max: mb, min: 8, parse: parseLines(v4Only),
		}, source{
			name: "cloudflare-v6", url: "https://www.cloudflare.com/ips-v6",
			max: mb, min: 3, parse: parseLines(v6Only)}),
		mk(DROP, GroupDROP, day, 2*day, source{
			name: "drop-v4", url: "https://www.spamhaus.org/drop/drop_v4.json",
			max: mb, min: 500, parse: parseDROP(v4Only),
		}, source{
			name: "drop-v6", url: "https://www.spamhaus.org/drop/drop_v6.json",
			max: mb, min: 20, parse: parseDROP(v6Only),
		}, source{
			name: "drop-asn", url: "https://www.spamhaus.org/drop/asndrop.json",
			max: mb, min: 100, parse: parseASNDROP}),
		mk(Apple, GroupRelay, 3*day, 14*day, source{
			name: "apple", url: "https://mask-api.icloud.com/egress-ip-ranges.csv",
			max: 32 * mb, min: 100000, parse: parseApple}),
	}
}

// IDs are the lists of the given groups.
func IDs(groups ...string) []string {
	var ids []string
	for _, l := range newLists() {
		if slices.Contains(groups, l.group) {
			ids = append(ids, l.id)
		}
	}
	return ids
}

// worst keeps the first status that is not OK.
func worst(a, b string) string {
	if a == model.SourceOK {
		return b
	}
	return a
}
