package iplist

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// parser reads one published file into b, entry by entry: only the entry
// at hand is held besides b. Any deviation from the format is an error,
// as one odd entry means the file is not what it is taken for.
type parser func(r io.Reader, b *builder) error

// family is which addresses a file (or one field of it) may hold.
type family int

const (
	anyFamily family = iota
	v4Only
	v6Only
)

var errFormat = errors.New("unexpected format")

// specialUse are blocks that never belong to a public network. IPv6 is
// also limited to the global unicast block (globalV6).
var specialUse = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
		"2001::/32", "2001:2::/48", "2001:10::/28", "2001:20::/28", "2001:db8::/32",
		"2002::/16", "3fff::/20",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

var globalV6 = netip.MustParsePrefix("2000::/3")

// The widest blocks accepted.
const (
	minBits4 = 8
	minBits6 = 16
)

// checkPrefix refuses blocks no list should hold: of the wrong family, not
// in canonical form, too wide or not public.
func checkPrefix(p netip.Prefix, fam family) error {
	a := p.Addr()
	switch {
	case a.Is4In6(), p != p.Masked():
		return fmt.Errorf("%w: prefix %s", errFormat, p)
	case fam == v4Only && !a.Is4(), fam == v6Only && a.Is4():
		return fmt.Errorf("%w: address family of %s", errFormat, p)
	case a.Is4() && p.Bits() < minBits4, !a.Is4() && p.Bits() < minBits6:
		return fmt.Errorf("%w: %s is too wide", errFormat, p)
	case !a.Is4() && !globalV6.Contains(a):
		return fmt.Errorf("%w: %s is not public", errFormat, p)
	}
	for _, s := range specialUse {
		if s.Overlaps(p) {
			return fmt.Errorf("%w: %s is not public", errFormat, p)
		}
	}
	return nil
}

// checkTag refuses text that could not be shown or stored (tagSep).
func checkTag(s string) error {
	if len(s) > 200 || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return fmt.Errorf("%w: tag %.40q", errFormat, s)
	}
	return nil
}

// parseLines reads one address or prefix a line.
func parseLines(fam family) parser {
	return func(r io.Reader, b *builder) error {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			if !strings.Contains(line, "/") {
				a, err := netip.ParseAddr(line)
				if err != nil {
					return err
				}
				line = netip.PrefixFrom(a, a.BitLen()).String()
			}
			if err := b.add(line, fam); err != nil {
				return err
			}
		}
		return sc.Err()
	}
}

// parseApple reads the iCloud Private Relay egress list, a geofeed (RFC
// 8805): prefix, country, region, city, postal code.
func parseApple(r io.Reader, b *builder) error {
	cr := csv.NewReader(r)
	cr.ReuseRecord = true
	cr.FieldsPerRecord = -1
	cr.Comment = '#'
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(rec) < 4 {
			return fmt.Errorf("%w: %d fields", errFormat, len(rec))
		}
		if err := b.add(rec[0], anyFamily, rec[1], rec[2], rec[3]); err != nil {
			return err
		}
	}
}

// metadata is the last line of the Spamhaus files.
type metadata struct {
	Type      string `json:"type"`
	Timestamp int64  `json:"timestamp"`
	Records   int    `json:"records"`
	Copyright string `json:"copyright"`
}

// parseDROP reads a Spamhaus DROP prefix file, one JSON object a line.
func parseDROP(fam family) parser {
	return func(r io.Reader, b *builder) error {
		return dropLines(r, b, func(line []byte) error {
			var e struct{ CIDR, SBLID string }
			if err := json.Unmarshal(line, &e); err != nil {
				return err
			}
			return b.add(e.CIDR, fam, e.SBLID)
		})
	}
}

// parseASNDROP reads the Spamhaus list of autonomous systems.
func parseASNDROP(r io.Reader, b *builder) error {
	return dropLines(r, b, func(line []byte) error {
		var e struct{ ASN uint32 }
		if err := json.Unmarshal(line, &e); err != nil {
			return err
		}
		if e.ASN == 0 {
			return fmt.Errorf("%w: no asn", errFormat)
		}
		b.addASN(e.ASN)
		return nil
	})
}

// dropLines hands the entries to entry and checks the metadata: it must be
// the last line and count as many records as there were.
func dropLines(r io.Reader, b *builder, entry func(line []byte) error) error {
	var meta *metadata
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if meta != nil {
			return fmt.Errorf("%w: data after the metadata", errFormat)
		}
		var m metadata
		if err := json.Unmarshal(line, &m); err != nil {
			return err
		}
		if m.Type == "metadata" {
			meta = &m
			continue
		}
		if err := entry(line); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if meta == nil || meta.Records != b.entries || meta.Timestamp <= 0 {
		return fmt.Errorf("%w: metadata is missing or does not match", errFormat)
	}
	b.published = time.Unix(meta.Timestamp, 0).UTC()
	if checkTag(meta.Copyright) == nil {
		b.copyright = meta.Copyright
	}
	return nil
}

// parseAWS reads ip-ranges.json. A prefix is listed once per service.
func parseAWS(r io.Reader, b *builder) error {
	dec := json.NewDecoder(r)
	seen, err := document(dec, map[string]func() error{
		"syncToken": func() error { return syncToken(dec, b, time.Second) },
		"prefixes": func() error {
			return array(dec, func() error {
				var e struct {
					Prefix  string `json:"ip_prefix"`
					Region  string `json:"region"`
					Service string `json:"service"`
				}
				if err := dec.Decode(&e); err != nil {
					return err
				}
				return b.add(e.Prefix, v4Only, e.Service, e.Region)
			})
		},
		"ipv6_prefixes": func() error {
			return array(dec, func() error {
				var e struct {
					Prefix  string `json:"ipv6_prefix"`
					Region  string `json:"region"`
					Service string `json:"service"`
				}
				if err := dec.Decode(&e); err != nil {
					return err
				}
				return b.add(e.Prefix, v6Only, e.Service, e.Region)
			})
		},
	})
	return require(err, seen, 3)
}

// parseGoogle reads cloud.json. Its creationTime has no time zone (and is
// not UTC), so the publishing time is taken from syncToken.
func parseGoogle(r io.Reader, b *builder) error {
	dec := json.NewDecoder(r)
	seen, err := document(dec, map[string]func() error{
		"syncToken": func() error { return syncToken(dec, b, time.Millisecond) },
		"prefixes": func() error {
			return array(dec, func() error {
				var e struct {
					V4      string `json:"ipv4Prefix"`
					V6      string `json:"ipv6Prefix"`
					Service string `json:"service"`
					Scope   string `json:"scope"`
				}
				if err := dec.Decode(&e); err != nil {
					return err
				}
				if (e.V4 == "") == (e.V6 == "") {
					return fmt.Errorf("%w: want one prefix", errFormat)
				}
				if e.V4 != "" {
					return b.add(e.V4, v4Only, e.Service, e.Scope)
				}
				return b.add(e.V6, v6Only, e.Service, e.Scope)
			})
		},
	})
	return require(err, seen, 2)
}

// parseOracle reads public_ip_ranges.json. last_updated_timestamp has no
// time zone; it is read as UTC and can be some hours off.
func parseOracle(r io.Reader, b *builder) error {
	type block struct {
		CIDR string   `json:"cidr"`
		Tags []string `json:"tags"`
	}
	dec := json.NewDecoder(r)
	seen, err := document(dec, map[string]func() error{
		"last_updated_timestamp": func() error {
			var s string
			if err := dec.Decode(&s); err != nil {
				return err
			}
			t, err := time.Parse("2006-01-02T15:04:05", s)
			b.published = t
			return err
		},
		"regions": func() error {
			return array(dec, func() error {
				var reg struct {
					Region string  `json:"region"`
					V4     []block `json:"cidrs"`
					V6     []block `json:"ipv6_cidrs"`
				}
				if err := dec.Decode(&reg); err != nil {
					return err
				}
				for _, e := range reg.V4 {
					if err := b.add(e.CIDR, v4Only, append(e.Tags, reg.Region)...); err != nil {
						return err
					}
				}
				for _, e := range reg.V6 {
					if err := b.add(e.CIDR, v6Only, append(e.Tags, reg.Region)...); err != nil {
						return err
					}
				}
				return nil
			})
		},
	})
	return require(err, seen, 2)
}

// syncToken reads a publishing time given as a string of units since 1970.
func syncToken(dec *json.Decoder, b *builder, unit time.Duration) error {
	var s string
	if err := dec.Decode(&s); err != nil {
		return err
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return fmt.Errorf("%w: syncToken", errFormat)
	}
	if unit == time.Millisecond {
		b.published = time.UnixMilli(n).UTC()
	} else {
		b.published = time.Unix(n, 0).UTC()
	}
	return nil
}

func require(err error, seen, want int) error {
	if err == nil && seen != want {
		err = fmt.Errorf("%w: missing fields", errFormat)
	}
	return err
}

// document reads one JSON object filling r and nothing after it. fields
// must consume the value of the members they are named after; the others
// are skipped. seen is how many different fields were there.
func document(dec *json.Decoder, fields map[string]func() error) (seen int, err error) {
	if err := delim(dec, '{'); err != nil {
		return 0, err
	}
	done := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return 0, err
		}
		key, _ := t.(string)
		read := fields[key]
		if read == nil {
			read = func() error { return skip(dec) }
		} else if done[key] {
			return 0, fmt.Errorf("%w: %s twice", errFormat, key)
		} else {
			done[key] = true
		}
		if err := read(); err != nil {
			return 0, err
		}
	}
	if err := delim(dec, '}'); err != nil {
		return 0, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return 0, fmt.Errorf("%w: data after the document", errFormat)
	}
	return len(done), nil
}

// array calls elem for each element, which it must consume.
func array(dec *json.Decoder, elem func() error) error {
	if err := delim(dec, '['); err != nil {
		return err
	}
	for dec.More() {
		if err := elem(); err != nil {
			return err
		}
	}
	return delim(dec, ']')
}

func delim(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != want {
		return fmt.Errorf("%w: want %s", errFormat, want)
	}
	return nil
}

// skip reads one value of any kind without keeping it.
func skip(dec *json.Decoder) error {
	for depth := 0; ; {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}
