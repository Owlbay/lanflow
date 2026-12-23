package ipregistry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lanflow/internal/fsx"
	"lanflow/internal/model"
)

const bootstrapTTL = 7 * 24 * time.Hour

const bootstrapHost = "data.iana.org"

// table is one IANA RDAP bootstrap file (RFC 9224), as kept on disk.
type table struct {
	Fetched  time.Time `json:"fetched"`
	Services []service `json:"services"`
}

type service struct {
	Prefix netip.Prefix `json:"prefix"`
	URL    string       `json:"url"` // base URL ending in "/"
}

// family names the two tables: index into Client.tables, file name part.
func family(addr netip.Addr) (int, string) {
	if addr.Is4() {
		return 0, "ipv4"
	}
	return 1, "ipv6"
}

// lookup returns the base URL of the longest prefix containing addr, "" when
// there is none.
func (t *table) lookup(addr netip.Addr) string {
	bits, base := -1, ""
	for _, s := range t.Services {
		if s.Prefix.Contains(addr) && s.Prefix.Bits() > bits {
			bits, base = s.Prefix.Bits(), s.URL
		}
	}
	return base
}

// valid reports whether the table is usable for one address family.
func (t *table) valid(v4 bool) bool {
	for _, s := range t.Services {
		if !s.Prefix.IsValid() || s.Prefix.Addr().Is4() != v4 || s.URL == "" {
			return false
		}
	}
	return len(t.Services) > 0
}

// bootstrap returns the table for addr's family: from memory, from disk, or
// downloaded when both are missing or older than bootstrapTTL. The caller
// holds rdapSlot.
func (c *Client) bootstrap(ctx context.Context, hc *http.Client, addr netip.Addr, q *query) *table {
	i, name := family(addr)
	if t := c.tables[i]; t != nil && c.fresh(t.Fetched, bootstrapTTL) {
		return t
	}
	path := ""
	if c.dir != "" {
		path = filepath.Join(c.dir, "rdap-bootstrap-"+name+".json")
		if data, err := os.ReadFile(path); err == nil {
			t := &table{}
			if json.Unmarshal(data, t) == nil && t.valid(addr.Is4()) && c.fresh(t.Fetched, bootstrapTTL) {
				c.tables[i] = t
				return t
			}
		}
	}
	body, _, ok := c.fetch(ctx, hc, request{
		url:     "https://" + bootstrapHost + "/rdap/" + name + ".json",
		accept:  "application/json",
		timeout: c.rdapTimeout,
		limit:   rdapLimit,
		allow:   sameHost(bootstrapHost),
	}, q)
	if !ok {
		q.detail = DetailBootstrap
		return nil
	}
	t := parseBootstrap(body)
	if t == nil || !t.valid(addr.Is4()) {
		q.status, q.detail = model.SourceInvalid, DetailBootstrap
		return nil
	}
	t.Fetched = c.now()
	c.tables[i] = t
	if path != "" {
		if data, err := json.Marshal(t); err == nil {
			// Best effort: without the file the next start downloads again.
			_ = fsx.WriteFile(path, data, 0o600)
		}
	}
	return t
}

// parseBootstrap reads the IANA file; nil when any part of it is malformed,
// since what it returns is kept for days.
func parseBootstrap(body []byte) *table {
	var v struct {
		Services [][][]string `json:"services"`
	}
	if json.Unmarshal(body, &v) != nil {
		return nil
	}
	t := &table{}
	for _, s := range v.Services {
		if len(s) != 2 {
			return nil
		}
		base := pickURL(s[1])
		if base == "" {
			return nil
		}
		for _, p := range s[0] {
			prefix, err := netip.ParsePrefix(p)
			if err != nil {
				return nil
			}
			t.Services = append(t.Services, service{Prefix: prefix.Masked(), URL: base})
		}
	}
	return t
}

// pickURL picks the base URL to use: a registry that may be asked, else the
// first one, which is then reported as unlisted.
func pickURL(urls []string) string {
	pick := ""
	for _, s := range urls {
		if !strings.HasSuffix(s, "/") {
			s += "/"
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			continue
		}
		if allowRegistry(u) == "" {
			return s
		}
		if pick == "" {
			pick = s
		}
	}
	return pick
}
