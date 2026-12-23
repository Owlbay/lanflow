package ipregistry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"lanflow/internal/model"
)

// registries are the RDAP hosts of the five regional registries, the only
// ones that are asked.
var registries = map[string]string{
	"rdap.afrinic.net": "AFRINIC",
	"rdap.apnic.net":   "APNIC",
	"rdap.arin.net":    "ARIN",
	"rdap.db.ripe.net": "RIPE NCC",
	"rdap.lacnic.net":  "LACNIC",
}

func allowRegistry(u *url.URL) string {
	if registries[u.Hostname()] == "" {
		return DetailUnlistedRegistry
	}
	if !plainHTTPS(u) {
		return DetailRedirect
	}
	return ""
}

// registration is the RDAP part of model.Registry.
type registration struct {
	rir, name, handle, org, country, rng string
	registered, updated                  time.Time
}

func (r registration) fill(reg *model.Registry, status string) {
	reg.RDAPStatus = status
	reg.RIR, reg.Name, reg.Handle, reg.Org = r.rir, r.name, r.handle, r.org
	reg.Country, reg.Range = r.country, r.rng
	reg.Registered, reg.Updated = r.registered, r.updated
}

// RDAP asks the registry of addr who it is registered to and sets the RDAP
// fields of reg (RDAPStatus, RDAPAt, RIR to Updated), leaving the rest alone: it may run
// concurrently with Routing on the same reg. An answer obtained in the last
// 7 days is reused without a request.
func (c *Client) RDAP(ctx context.Context, hc *http.Client, addr netip.Addr, reg *model.Registry) Outcome {
	var out Outcome
	r := c.rdap(ctx, hc, addr, &out)
	r.fill(reg, out.Status)
	reg.RDAPAt = out.At
	return out
}

func (c *Client) rdap(ctx context.Context, hc *http.Client, addr netip.Addr, out *Outcome) registration {
	addr, ok := c.accept(addr)
	if !ok {
		out.Status, out.Detail = model.SourceInvalid, DetailNonPublic
		return registration{}
	}
	if !acquire(ctx, c.rdapSlot, out) {
		return registration{}
	}
	defer func() { <-c.rdapSlot }()

	if e := c.remembered(addr); c.fresh(e.rdapAt, rdapTTL) {
		out.Status, out.At = model.SourceOK, e.rdapAt
		return e.rdap
	}
	var b query
	t := c.bootstrap(ctx, hc, addr, &b)
	out.spent(b)
	if t == nil {
		out.Status, out.Detail = b.status, b.detail
		out.attempt(model.SourceRegistry, b)
		return registration{}
	}
	base := t.lookup(addr)
	if base == "" {
		out.Status, out.Detail = model.SourceSkipped, DetailNoRegistry
		return registration{}
	}
	var q query
	body, from, ok := c.fetch(ctx, hc, request{
		url:     base + "ip/" + addr.String(),
		accept:  "application/rdap+json, application/json",
		timeout: c.rdapTimeout,
		limit:   rdapLimit,
		allow:   allowRegistry,
	}, &q)
	var r registration
	if ok {
		r, q.status = parseRDAP(body, addr)
	}
	out.spent(q)
	out.attempt(model.SourceRegistry, q)
	out.Status, out.Detail = q.status, q.detail
	if q.status != model.SourceOK {
		return registration{}
	}
	r.rir = registries[from.Hostname()]
	out.At = c.now()
	c.remember(addr, func(e *entry) { e.rdap, e.rdapAt = r, out.At })
	return r
}

// parseRDAP reads an "ip network" object (RFC 9083). A field that is
// missing or malformed stays empty; the block is required, and must contain
// addr.
func parseRDAP(body []byte, addr netip.Addr) (registration, string) {
	var v struct {
		Name    json.RawMessage `json:"name"`
		Handle  json.RawMessage `json:"handle"`
		Country json.RawMessage `json:"country"`
		Start   json.RawMessage `json:"startAddress"`
		End     json.RawMessage `json:"endAddress"`
		CIDRs   json.RawMessage `json:"cidr0_cidrs"`
		Events  json.RawMessage `json:"events"`
		// Contacts are in here too; registrant decodes the owner only.
		Entities json.RawMessage `json:"entities"`
	}
	if json.Unmarshal(body, &v) != nil {
		return registration{}, model.SourceInvalid
	}
	rng, status := block(text(v.Start), text(v.End), v.CIDRs, addr)
	if status != model.SourceOK {
		return registration{}, status
	}
	r := registration{name: text(v.Name), handle: text(v.Handle), org: registrant(v.Entities), rng: rng}
	if cc := strings.ToUpper(text(v.Country)); len(cc) == 2 && isLetter(cc[0]) && isLetter(cc[1]) {
		r.country = cc
	}
	r.registered, r.updated = eventTimes(v.Events)
	return r, model.SourceOK
}

func isLetter(b byte) bool { return b >= 'A' && b <= 'Z' }

// block checks the registered block against addr and formats it: a CIDR
// when it is exactly one, "first - last" otherwise. Of an answer that only
// lists CIDRs it gives the one containing addr: the list can be long.
func block(start, end string, cidrs json.RawMessage, addr netip.Addr) (string, string) {
	var nets []netip.Prefix
	var list []struct {
		V4     string `json:"v4prefix"`
		V6     string `json:"v6prefix"`
		Length *int   `json:"length"`
	}
	if json.Unmarshal(cidrs, &list) == nil {
		for _, n := range list {
			a, err := netip.ParseAddr(n.V4 + n.V6)
			if err != nil || n.Length == nil {
				continue
			}
			if p, err := a.Prefix(*n.Length); err == nil {
				nets = append(nets, p)
			}
		}
	}
	in := slices.IndexFunc(nets, func(p netip.Prefix) bool { return p.Contains(addr) })

	first, err1 := netip.ParseAddr(start)
	last, err2 := netip.ParseAddr(end)
	if err1 != nil || err2 != nil || first.BitLen() != last.BitLen() || last.Less(first) {
		switch {
		case len(nets) == 0:
			return "", model.SourceInvalid
		case in < 0:
			return "", model.SourceMismatch
		}
		return nets[in].String(), model.SourceOK
	}
	if first.BitLen() != addr.BitLen() || addr.Less(first) || last.Less(addr) || len(nets) > 0 && in < 0 {
		return "", model.SourceMismatch
	}
	for bits := 0; bits <= first.BitLen(); bits++ {
		if p, err := first.Prefix(bits); err == nil && p.Addr() == first && lastAddr(p) == last {
			return p.String(), model.SourceOK
		}
	}
	return first.String() + " - " + last.String(), model.SourceOK
}

// lastAddr is the highest address of p.
func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

// eventTimes returns the registration and last-change times of the block.
func eventTimes(raw json.RawMessage) (registered, updated time.Time) {
	var list []struct {
		Action json.RawMessage `json:"eventAction"`
		Date   json.RawMessage `json:"eventDate"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	for _, e := range list {
		at, err := time.Parse(time.RFC3339, text(e.Date))
		if err != nil {
			continue
		}
		switch text(e.Action) {
		case "registration":
			if registered.IsZero() || at.Before(registered) {
				registered = at
			}
		case "last changed":
			if at.After(updated) {
				updated = at
			}
		}
	}
	return
}

// registrant returns the name of the organisation the block is registered
// to. Entities in any other role are contacts: their cards are not decoded.
// A registrant that is not marked as an organisation (a person, or a RIPE
// maintainer) only counts by its explicit organisation property.
func registrant(raw json.RawMessage) string {
	var list []struct {
		Roles []string        `json:"roles"`
		Card  json.RawMessage `json:"vcardArray"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return ""
	}
	for _, e := range list {
		owner := false
		for _, r := range e.Roles {
			owner = owner || r == "registrant"
		}
		if !owner {
			continue
		}
		if org := cardOrg(e.Card); org != "" {
			return org
		}
	}
	return ""
}

// cardOrg reads the organisation name of a jCard (RFC 7095):
// ["vcard", [[name, params, type, value], …]].
func cardOrg(raw json.RawMessage) string {
	var card []json.RawMessage
	var props [][]json.RawMessage
	if json.Unmarshal(raw, &card) != nil || len(card) != 2 || json.Unmarshal(card[1], &props) != nil {
		return ""
	}
	var fn, kind, org string
	for _, p := range props {
		if len(p) < 4 {
			continue
		}
		switch strings.ToLower(text(p[0])) {
		case "fn":
			fn = text(p[3])
		case "kind":
			kind = strings.ToLower(text(p[3]))
		case "org":
			org = text(p[3])
		}
	}
	if kind == "org" && fn != "" {
		return fn
	}
	return org
}

// text reads a JSON string for display: control and formatting characters
// dropped, white space collapsed, at most 200 characters. Anything but a
// string is "".
func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 200 {
		r = r[:200]
	}
	return string(r)
}
