package ipregistry

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lanflow/internal/model"
)

const statHost = "stat.ripe.net"

// route is what network-info says about an address.
type route struct {
	prefix netip.Prefix // zero when the address is not announced
	asns   []string     // "AS64500", the first maxListed ones
	// noList: the prefix is announced, but the answer had no usable list of
	// origins. Unlike an empty list this does not mean that there are none.
	noList bool
}

// Routing asks RIPEstat which prefix covering addr is announced, by which
// ASNs, and whether each origin is authorised (RPKI). It sets RoutingStatus,
// RPKIStatus, RoutingAt, Prefix and Origins of reg, leaving the rest alone:
// it may run concurrently with RDAP on the same reg. Answers of the last 6 hours are reused without
// a request.
//
// RoutingStatus is about the announcement only: an origin whose validation
// was not obtained has an empty RPKI, and RPKIStatus says why. At
// most 3 origins are validated; the validation stops at the first failure.
func (c *Client) Routing(ctx context.Context, hc *http.Client, addr netip.Addr, reg *model.Registry) Outcome {
	out := Outcome{RPKIStatus: model.SourceSkipped}
	rt, origins := c.routing(ctx, hc, addr, &out)
	reg.RoutingStatus, reg.RPKIStatus, reg.RoutingAt = out.Status, out.RPKIStatus, out.At
	reg.Prefix, reg.Origins = "", origins
	if rt.prefix.IsValid() {
		reg.Prefix = rt.prefix.String()
	}
	return out
}

func (c *Client) routing(ctx context.Context, hc *http.Client, addr netip.Addr, out *Outcome) (route, []model.Origin) {
	addr, ok := c.accept(addr)
	if !ok {
		out.Status, out.Detail = model.SourceInvalid, DetailNonPublic
		return route{}, nil
	}
	if !acquire(ctx, c.statSlot, out) {
		return route{}, nil
	}
	defer func() { <-c.statSlot }()

	e := c.remembered(addr)
	if c.fresh(e.routeAt, routingTTL) {
		out.Status, out.At = model.SourceOK, e.routeAt
	} else {
		var q query
		rt, ok := c.networkInfo(ctx, hc, addr, &q)
		out.spent(q)
		out.attempt(model.SourceRIPEstat, q)
		out.Status, out.Detail = q.status, q.detail
		if !ok {
			return route{}, nil
		}
		e = entry{route: rt, routeAt: c.now()}
		out.At = e.routeAt
		if rt.noList {
			out.RPKIStatus = model.SourceInvalid
			return rt, nil // not remembered: it may be complete next time
		}
		c.remember(addr, func(x *entry) {
			x.route, x.routeAt, x.origins, x.originsAt = e.route, e.routeAt, nil, nil
		})
	}

	origins := make([]model.Origin, len(e.route.asns))
	for i, asn := range e.route.asns {
		origins[i].ASN = asn
	}
	stopped := false
	for i := range min(len(origins), maxOrigins) {
		asn := origins[i].ASN
		if v := e.origins[asn]; v != "" && c.fresh(e.originsAt[asn], routingTTL) {
			origins[i].RPKI = v
			if !stopped {
				out.RPKIStatus = model.SourceOK
			}
			continue
		}
		if stopped {
			continue
		}
		// The failure of one validation must not change what is said about
		// the announcement, only how the requests went.
		var q query
		v := c.rpki(ctx, hc, asn, e.route.prefix, &q)
		out.spent(q)
		out.attempt(model.SourceRIPEstat, q)
		out.RPKIStatus = q.status
		if q.status != model.SourceOK {
			stopped = true
			continue
		}
		origins[i].RPKI = v
		at := c.now()
		c.remember(addr, func(x *entry) {
			if x.route.prefix != e.route.prefix {
				return
			}
			o, t := maps.Clone(x.origins), maps.Clone(x.originsAt)
			if o == nil {
				o, t = map[string]string{}, map[string]time.Time{}
			}
			o[asn], t[asn] = v, at
			x.origins, x.originsAt = o, t
		})
	}
	if len(origins) == 0 {
		origins = nil
	}
	return e.route, origins
}

// stat asks one RIPEstat data call and returns its "data" object.
func (c *Client) stat(ctx context.Context, hc *http.Client, call string, params url.Values, q *query) (json.RawMessage, bool) {
	params.Set("sourceapp", "lanflow")
	body, _, ok := c.fetch(ctx, hc, request{
		url:     "https://" + statHost + "/data/" + call + "/data.json?" + params.Encode(),
		accept:  "application/json",
		timeout: c.statTimeout,
		limit:   statLimit,
		allow:   sameHost(statHost),
	}, q)
	if !ok {
		return nil, false
	}
	var v struct {
		Status string          `json:"status"`
		Code   int             `json:"status_code"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &v) != nil || v.Status == "" {
		q.status = model.SourceInvalid
		return nil, false
	}
	if v.Status != "ok" {
		// RIPEstat reports its own failures inside a 200 answer as well.
		q.status, q.temporary = codeStatus(v.Code), v.Code >= 500
		return nil, false
	}
	q.status = model.SourceOK
	return v.Data, true
}

// networkInfo asks which prefix covers addr and who announces it.
func (c *Client) networkInfo(ctx context.Context, hc *http.Client, addr netip.Addr, q *query) (route, bool) {
	data, ok := c.stat(ctx, hc, "network-info", url.Values{"resource": {addr.String()}}, q)
	if !ok {
		return route{}, false
	}
	var v struct {
		Prefix json.RawMessage `json:"prefix"`
		ASNs   json.RawMessage `json:"asns"`
	}
	if json.Unmarshal(data, &v) != nil || v.Prefix == nil {
		q.status = model.SourceInvalid
		return route{}, false
	}
	if p := string(v.Prefix); p == "null" || p == `""` {
		return route{}, true // not announced
	}
	prefix, err := netip.ParsePrefix(text(v.Prefix))
	if err != nil {
		q.status = model.SourceInvalid
		return route{}, false
	}
	if !prefix.Contains(addr) {
		q.status = model.SourceMismatch
		return route{}, false
	}
	rt := route{prefix: prefix.Masked()}
	var list []json.RawMessage
	if json.Unmarshal(v.ASNs, &list) != nil || list == nil { // missing, null or not a list
		rt.noList = true
		return rt, true
	}
	seen := map[string]bool{}
	for _, raw := range list {
		if len(rt.asns) == maxListed {
			break
		}
		if asn := parseASN(raw); asn != "" && !seen[asn] {
			seen[asn] = true
			rt.asns = append(rt.asns, asn)
		}
	}
	rt.noList = len(list) > 0 && len(rt.asns) == 0
	return rt, true
}

// parseASN reads an ASN given as 64500, "64500" or "AS64500"; "" when it is
// none.
func parseASN(raw json.RawMessage) string {
	s := text(raw)
	if s == "" {
		s = string(raw)
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToUpper(s), "AS"), 10, 32)
	if err != nil || n == 0 {
		return ""
	}
	return "AS" + strconv.FormatUint(n, 10)
}

// rpki asks whether asn is authorised to announce prefix. "unknown" is an
// answer (there is no authorisation record), not a failure.
func (c *Client) rpki(ctx context.Context, hc *http.Client, asn string, prefix netip.Prefix, q *query) string {
	data, ok := c.stat(ctx, hc, "rpki-validation", url.Values{
		"resource": {strings.TrimPrefix(asn, "AS")}, "prefix": {prefix.String()},
	}, q)
	if !ok {
		return ""
	}
	var v struct {
		Status string `json:"status"`
		Prefix string `json:"prefix"`
	}
	if json.Unmarshal(data, &v) == nil {
		if p, err := netip.ParsePrefix(v.Prefix); err == nil && p.Masked() != prefix {
			q.status = model.SourceMismatch
			return ""
		}
		switch v.Status {
		case "valid", "invalid_asn", "invalid_length", "unknown":
			return v.Status
		}
	}
	q.status = model.SourceInvalid
	return ""
}
