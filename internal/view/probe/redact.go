package probe

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Reports are often pasted where others read them. redact is the one place
// that takes out of one what tells whose exit it is: it works on the whole
// finished text, so no line can be forgotten.

// secrets are what redact cannot tell from other words by its look.
type secrets struct {
	nodes []string     // become 节点
	hosts []string     // keep their registered domain
	exits []netip.Addr // the exit's addresses: parts of them, or their parts backwards, go too
}

// secrets collects what a report about s may hold.
func (s state) secrets() secrets {
	var out secrets
	if s.target != model.ProbeDirect {
		out.nodes = append(out.nodes, s.target, s.label)
	}
	out.nodes = append(out.nodes, s.ip.SameExit...)
	exit := func(ip string) {
		if a, err := netip.ParseAddr(ip); err == nil && !slices.Contains(out.exits, a.Unmap()) {
			out.exits = append(out.exits, a.Unmap())
		}
	}
	for _, a := range s.ip.Addresses {
		exit(a.IP)
		if a.Registry != nil {
			out.hosts = append(out.hosts, a.Registry.PTR...)
		}
	}
	for _, f := range s.ip.Sources {
		exit(f.IP)
	}
	if s.ip.LastKnown != nil {
		exit(s.ip.LastKnown.IP)
	}
	for _, res := range s.unlock.Results {
		for _, e := range res.Evidence {
			exit(e.IP) // as its website sees it
		}
	}
	for _, round := range s.stable.Samples {
		for _, ip := range round.IPs {
			exit(ip)
		}
	}
	return out
}

var (
	reURL = regexp.MustCompile(`https?://[^\s"'<>()[:^ascii:]]+`)
	// Three or more numbers in a row: an IPv4 address, or what names and
	// reverse zones make of one. maskNumbers decides.
	reNumbers = regexp.MustCompile(`\d{1,3}(?:(?:\.\d{1,3}){2,}|(?:-\d{1,3}){2,}|(?:_\d{1,3}){2,})`)
	// What may be an IPv6 address; netip decides. A time of day has the
	// same characters.
	reIPv6 = regexp.MustCompile(`[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*`)
	// ARIN's handles spell the start of the block: NET6-2001-DB8-1000-1.
	reNet6 = regexp.MustCompile(`(?i)(NET6-[0-9a-f]{1,4}-[0-9a-f]{1,4})(?:-[0-9a-f]+)+`)
)

// span is a part of a text and what a redacted one has in its place.
type span struct {
	from, to int
	with     string
}

// redact keeps the first two parts of public IPv4 addresses, the first 32
// bits of IPv6 ones, blocks alike, and the registered domain of reverse
// names; nodes become 节点 and request addresses go.
//
// Names and addresses may hold one another (a node named after its host, a
// reverse name made of the address), so all are looked for in the text as
// written, and where they overlap the longest is taken: replacing one after
// the other would leave parts the next no longer recognises.
func redact(text string, s secrets) string {
	var found []span
	add := func(from, to int, with string) {
		if text[from:to] != with {
			found = append(found, span{from, to, with})
		}
	}
	for _, n := range s.nodes {
		for _, at := range wholeNames(text, n) {
			add(at, at+len(n), i18n.T("节点"))
		}
	}
	for _, h := range s.hosts {
		// One that is an address is masked as such.
		if _, err := netip.ParseAddr(strings.TrimSuffix(h, ".")); err == nil || h == "" {
			continue
		}
		// The domain may have the name of a node, or numbers of the exit's.
		domain := redact(registeredDomain(h), secrets{nodes: s.nodes, exits: s.exits})
		for at := 0; ; at += len(h) {
			i := strings.Index(text[at:], h)
			if i < 0 {
				break
			}
			at += i
			add(at, at+len(h), domain)
		}
	}
	for _, m := range reURL.FindAllStringIndex(text, -1) {
		add(m[0], m[1], "…")
	}
	for _, m := range reNet6.FindAllStringSubmatchIndex(text, -1) {
		add(m[0], m[1], text[m[2]:m[3]]+"-x")
	}
	for _, m := range reIPv6.FindAllStringIndex(text, -1) {
		if from, to, with, ok := maskIPv6(text[m[0]:m[1]]); ok {
			add(m[0]+from, m[0]+to, with)
		}
	}
	for _, m := range reNumbers.FindAllStringIndex(text, -1) {
		add(m[0], m[1], maskNumbers(text[m[0]:m[1]], s.exits))
	}

	// The longest first; of two alike the node's name, which was found
	// first. taker[i] is one more than the index of the span that has byte
	// i, 0 for none.
	slices.SortStableFunc(found, func(a, b span) int { return (b.to - b.from) - (a.to - a.from) })
	taker := make([]int, len(text))
	for n, f := range found {
		for i := f.from; i < f.to; i++ {
			if taker[i] == 0 {
				taker[i] = n + 1
			}
		}
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		n, from := taker[i], i
		for i < len(text) && taker[i] == n {
			i++
		}
		switch {
		case n == 0:
			b.WriteString(text[from:i])
		case i-from == found[n-1].to-found[n-1].from:
			b.WriteString(found[n-1].with)
		default: // what a longer one left of it
			b.WriteString("…")
		}
	}
	return b.String()
}

// wholeNames finds name in text, but not inside a longer word: a node
// called "a" is no reason to spoil every word with an a.
func wholeNames(text, name string) (at []int) {
	if name == "" {
		return nil
	}
	wordy := func(r rune) bool { return r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	for from := 0; ; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return at
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(name):])
		if wordy(first) && wordy(before) || wordy(last) && wordy(after) {
			from = i + 1
			continue
		}
		at = append(at, i)
		from = i + len(name)
	}
}

// registeredDomain is the part of host that was registered, "…" when it is
// not under a public suffix: such a name is the machine's own. The suffixes
// companies list for their customers (compute-1.amazonaws.com) do not
// count: under them, the label before is the machine's.
func registeredDomain(host string) string {
	host = strings.TrimSuffix(host, ".")
	for {
		_, parent, ok := strings.Cut(host, ".")
		if !ok {
			return "…"
		}
		parent = strings.ToLower(parent)
		if s, icann := publicsuffix.PublicSuffix(parent); icann && s == parent {
			return host
		}
		host = parent
	}
}

// public reports whether a says whose connection it is. Fake-IPs
// (198.18.0.0/15) and the addresses of a local network do not.
func public(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !netip.MustParsePrefix("198.18.0.0/15").Contains(a)
}

// maskNumbers masks run, three or more numbers with one separator, when it
// is an IPv4 address or has parts of one of the exits.
func maskNumbers(run string, exits []netip.Addr) string {
	sep := run[strings.IndexAny(run, ".-_"):][:1]
	parts := strings.Split(run, sep)
	nums := make([]int, len(parts))
	for i, p := range parts {
		nums[i], _ = strconv.Atoi(p)
	}
	has := func(want ...int) bool {
		for i := range nums {
			if i+len(want) <= len(nums) && slices.Equal(nums[i:i+len(want)], want) {
				return true
			}
		}
		return false
	}
	keep := 2 // parts from the start; what follows them is x
	if len(parts) == 3 {
		keep = 3 // a version, a date
	}
	if len(parts) == 4 {
		if a, err := netip.ParseAddr(strings.Join(parts, ".")); err == nil && !public(a) {
			keep = 4
		}
	}
	for _, e := range exits {
		if !e.Is4() {
			continue
		}
		q := e.As4()
		a, b, c, d := int(q[0]), int(q[1]), int(q[2]), int(q[3])
		switch {
		case len(nums) == 4 && has(a, b, c, d):
		case has(d, c, b), has(c, b, a): // backwards, as reverse zones have it
			keep = 0
		case len(nums) == 3 && has(a, b, c):
			keep = min(keep, 2)
		case len(nums) == 3 && has(b, c, d):
			keep = 0
		}
	}
	for i := keep; i < len(parts); i++ {
		parts[i] = "x"
	}
	return strings.Join(parts, sep)
}

// maskIPv6 finds a public address in s, a run of an address's characters,
// and masks it.
func maskIPv6(s string) (from, to int, with string, ok bool) {
	// Punctuation may touch the address on either side.
	core := strings.TrimRight(s, ".")
	if strings.HasSuffix(core, ":") && !strings.HasSuffix(core, "::") {
		core = strings.TrimSuffix(core, ":")
	}
	for i := 0; i < len(core); {
		if a, err := netip.ParseAddr(core[i:]); err == nil && a.Is6() {
			if !public(a) || a.Is4In6() && strings.Contains(core, ".") {
				return 0, 0, "", false // the latter ends in an IPv4 address: maskNumbers'
			}
			b := a.As16()
			return i, len(core), fmt.Sprintf("%x:%x:x", uint(b[0])<<8|uint(b[1]), uint(b[2])<<8|uint(b[3])), true
		}
		j := strings.IndexByte(core[i:], ':')
		if j < 0 {
			break
		}
		i += j + 1
	}
	return 0, 0, "", false
}
