package ipquality

import (
	"bytes"
	"encoding/json"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"unicode"

	"lanflow/internal/model"
)

// Parser turns responses into facts. The zero value is ready to use.
type Parser struct {
	// Public decides which addresses are accepted; nil means IsPublic.
	// Tests replace it to use the documentation blocks.
	Public func(netip.Addr) bool
}

// Fact is what source said in resp. Anything but SourceOK carries no data
// of the source: only the status, Detail ("HTTP 503") and, when it was
// rate-limited, RetryAt.
func (p Parser) Fact(source string, resp Response) model.SourceFact {
	f := model.SourceFact{Source: source, Status: resp.Status()}
	if f.Status == model.SourceOK {
		if len(resp.Body) > MaxBody {
			f.Status = model.SourceInvalid
		} else {
			f = p.Parse(source, resp.Body)
		}
	} else if resp.Code != 0 && resp.Code != 200 {
		f.Detail = "HTTP " + strconv.Itoa(resp.Code)
	}
	f.RetryAt = resp.retryAt()
	f.Timing = resp.Timing
	f.Millis = max(resp.Millis, 1) // 0 means that no request was made
	return f
}

// Parse reads the body of a 200 response of source: SourceCloudflare (and
// its two dual-stack variants), SourceIpify, SourceIPQuery or
// SourceIPPure. Without a valid public address the whole answer is
// SourceInvalid; any other field that is missing or malformed is only left
// out.
func (p Parser) Parse(source string, body []byte) model.SourceFact {
	f := model.SourceFact{Source: source}
	ok := false
	switch source {
	case model.SourceCloudflare, model.SourceCloudflare4, model.SourceCloudflare6:
		ok = p.trace(&f, body)
	case model.SourceIpify:
		ok = p.ipify(&f, body)
	case model.SourceIPQuery:
		ok = p.ipQuery(&f, body)
	case model.SourceIPPure:
		ok = p.ipPure(&f, body)
	}
	if !ok {
		return model.SourceFact{Source: source, Status: model.SourceInvalid}
	}
	f.Status = model.SourceOK
	return f
}

// trace reads the "key=value" lines of a Cloudflare trace.
func (p Parser) trace(f *model.SourceFact, body []byte) bool {
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		return false // a web page
	}
	for line := range strings.Lines(string(body)) {
		k, v, _ := strings.Cut(line, "=")
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "ip":
			f.IP = p.address(v)
		case "loc":
			f.Country = countryCode(v)
		case "colo":
			if v = strings.ToUpper(v); len(v) == 3 && isLetters(v) {
				f.Colo = v
			}
		}
	}
	return f.IP != ""
}

func (p Parser) ipify(f *model.SourceFact, body []byte) bool {
	f.IP = p.address(object(body).text("ip"))
	return f.IP != ""
}

func (p Parser) ipQuery(f *model.SourceFact, body []byte) bool {
	o := object(body)
	if f.IP = p.address(o.text("ip")); f.IP == "" {
		return false
	}
	loc := object(o["location"])
	f.Country = countryCode(loc.text("country_code"))
	f.City = loc.text("city")
	f.Subdivision = loc.text("state")
	f.Postal = loc.text("zipcode")
	f.TimeZone = loc.text("timezone")
	risk := object(o["risk"])
	f.Mobile = risk.flag("is_mobile")
	f.VPN = risk.flag("is_vpn")
	f.Tor = risk.flag("is_tor")
	f.Proxy = risk.flag("is_proxy")
	f.Datacenter = risk.flag("is_datacenter")
	f.Score = risk.score("risk_score")
	return true
}

func (p Parser) ipPure(f *model.SourceFact, body []byte) bool {
	o := object(body)
	if f.IP = p.address(o.text("ip")); f.IP == "" {
		return false
	}
	f.Country = countryCode(o.text("countryCode"))
	f.City = o.text("city")
	f.Subdivision = o.text("region")
	f.Postal = o.text("postalCode")
	f.TimeZone = o.text("timezone")
	f.Score = o.score("fraudScore")
	f.Residential = o.flag("isResidential")
	f.Broadcast = o.flag("isBroadcast")
	return true
}

// address returns s normalised, "" unless it is an accepted address.
func (p Parser) address(s string) string {
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return ""
	}
	a = a.Unmap()
	public := p.Public
	if public == nil {
		public = IsPublic
	}
	if !public(a) {
		return ""
	}
	return a.String()
}

// fields is a JSON object whose fields are read one by one, so that a
// malformed one does not affect the others.
type fields map[string]json.RawMessage

// object returns nil, which has no fields, when raw is not an object.
func object(raw []byte) fields {
	var o fields
	if json.Unmarshal(raw, &o) != nil {
		return nil
	}
	return o
}

// maxText bounds the free text taken over from a source, in characters.
const maxText = 100

// text returns a string field, "" when it is not a string that can be
// shown on one line.
func (o fields) text(key string) string {
	var s string
	if json.Unmarshal(o[key], &s) != nil {
		return ""
	}
	s = strings.TrimSpace(s)
	n := 0
	for _, r := range s {
		if n++; n > maxText || !unicode.IsPrint(r) {
			return ""
		}
	}
	return s
}

// flag returns a field that is JSON true or false, else nil.
func (o fields) flag(key string) *bool {
	switch string(o[key]) {
	case "true":
		return new(true)
	case "false":
		return new(false)
	}
	return nil
}

// score returns a field that is a JSON number from 0 to 100, else nil. A
// fraction is rounded, but only a real 0 becomes 0.
func (o fields) score(key string) *int {
	raw := string(o[key])
	if raw == "" || raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 || v > 100 {
		return nil
	}
	n := int(math.Round(v))
	if n == 0 && v > 0 {
		n = 1
	}
	return &n
}

// countryCode returns an ISO 3166-1 alpha-2 code in upper case. Codes
// that name no country are "": XX and ZZ (unknown), T1 (Cloudflare's code
// for Tor), AP and EU (regions).
func countryCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 2 || !isLetters(s) {
		return ""
	}
	switch s {
	case "XX", "ZZ", "AP", "EU":
		return ""
	}
	return s
}

// isLetters reports whether s is made of A–Z only.
func isLetters(s string) bool {
	return strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}
