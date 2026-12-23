package ipquality

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
)

// docParser accepts the documentation blocks the fixtures use.
var docParser = Parser{Public: func(a netip.Addr) bool {
	for _, p := range []string{"203.0.113.0/24", "198.51.100.0/24", "2001:db8::/32"} {
		if netip.MustParsePrefix(p).Contains(a) {
			return true
		}
	}
	return IsPublic(a)
}}

const (
	traceBody = "fl=1f1\nh=www.cloudflare.com\nip=203.0.113.10\nts=1766470000.1\nvisit_scheme=https\ncolo=nrt\nhttp=http/2\nloc=jp\ntls=TLSv1.3\nwarp=off\n"
	queryBody = `{"ip":"203.0.113.10","isp":{"asn":"AS64500","org":"Example Cloud","isp":"Example Cloud"},
		"location":{"country":"Japan","country_code":"JP","city":"Tokyo","state":"Tokyo","zipcode":"100-0001","latitude":35.6,"longitude":139.7,"timezone":"Asia/Tokyo"},
		"risk":{"is_mobile":false,"is_vpn":true,"is_tor":false,"is_proxy":false,"is_datacenter":true,"risk_score":%s}}`
	pureBody = `{"ip":"203.0.113.12","countryCode":"JP","city":"Osaka","region":"Osaka","timezone":"Asia/Tokyo","fraudScore":%s,"isResidential":true,"isBroadcast":false}`
)

func TestParseSources(t *testing.T) {
	t.Run("fields", func(t *testing.T) {
		yes, no := new(true), new(false)
		for _, c := range []struct {
			body string
			want model.SourceFact
		}{
			{traceBody, model.SourceFact{Source: model.SourceCloudflare, IP: "203.0.113.10", Country: "JP", Colo: "NRT"}},
			{"ip=2001:DB8::1\r\nloc=XX\r\ncolo=N1T\r\n", model.SourceFact{Source: model.SourceCloudflare6, IP: "2001:db8::1"}},
			{`{"ip":"::ffff:203.0.113.10"}`, model.SourceFact{Source: model.SourceIpify, IP: "203.0.113.10"}},
			{fmt.Sprintf(queryBody, "0"), model.SourceFact{
				Source: model.SourceIPQuery, IP: "203.0.113.10", Country: "JP",
				City: "Tokyo", Subdivision: "Tokyo", Postal: "100-0001", TimeZone: "Asia/Tokyo",
				Score: new(0), Mobile: no, VPN: yes, Tor: no, Proxy: no, Datacenter: yes,
			}},
			{fmt.Sprintf(pureBody, "18"), model.SourceFact{
				Source: model.SourceIPPure, IP: "203.0.113.12", Country: "JP",
				City: "Osaka", Subdivision: "Osaka", TimeZone: "Asia/Tokyo",
				Score: new(18), Residential: yes, Broadcast: no,
			}},
			// One malformed field leaves the others alone.
			{`{"ip":"203.0.113.10","location":"JP","risk":{"is_vpn":"true","is_tor":1,"is_proxy":null,"is_mobile":true,"risk_score":7}}`,
				model.SourceFact{Source: model.SourceIPQuery, IP: "203.0.113.10", Mobile: yes, Score: new(7)}},
			{`{"ip":"203.0.113.10","countryCode":"JPN","city":["x"],"region":"a\nb","postalCode":100,"isResidential":"yes"}`,
				model.SourceFact{Source: model.SourceIPPure, IP: "203.0.113.10"}},
		} {
			c.want.Status = model.SourceOK
			if got := docParser.Parse(c.want.Source, []byte(c.body)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s:\n got %+v\nwant %+v", c.want.Source, c.body, got, c.want)
			}
		}
	})

	t.Run("score", func(t *testing.T) {
		for raw, want := range map[string]*int{
			"0": new(0), "100": new(100), "18.4": new(18), "0.2": new(1),
			"null": nil, "-1": nil, "101": nil, "100.2": nil, `"18"`: nil, `""`: nil, "true": nil, "[1]": nil, "1e999": nil,
		} {
			for source, body := range map[string]string{model.SourceIPQuery: queryBody, model.SourceIPPure: pureBody} {
				f := docParser.Parse(source, fmt.Appendf(nil, body, raw))
				if f.Status != model.SourceOK || !reflect.DeepEqual(f.Score, want) {
					t.Errorf("%s score %s: status %s, score %v", source, raw, f.Status, f.Score)
				}
			}
		}
		for source, body := range map[string]string{model.SourceIPQuery: `{"ip":"203.0.113.10","risk":{}}`, model.SourceIPPure: `{"ip":"203.0.113.10"}`} {
			if f := docParser.Parse(source, []byte(body)); f.Status != model.SourceOK || f.Score != nil {
				t.Errorf("%s without a score: %+v", source, f)
			}
		}
	})

	t.Run("invalid", func(t *testing.T) {
		bodies := []string{"", " ", "null", "[]", "{}", `"203.0.113.10"`, "<!DOCTYPE html><html>\nip=8.8.8.8\n</html>",
			`{"ip":"203.0.113.10"`, `{"ip":"203.0.113.10"} x`, `{"ip":null}`, `{"ip":1}`, "ip=\nloc=JP"}
		for _, ip := range []string{"10.0.0.1", "127.0.0.1", "192.168.1.1", "100.64.0.1", "::ffff:10.0.0.1", "fe80::1", "fd00::1", "2001:4860:4860::8888%en0", "example.com", "8.8.8.8:443"} {
			bodies = append(bodies, `{"ip":"`+ip+`"}`, "ip="+ip+"\nloc=JP\n")
		}
		for _, source := range []string{model.SourceCloudflare, model.SourceIpify, model.SourceIPQuery, model.SourceIPPure} {
			for _, body := range bodies {
				want := model.SourceFact{Source: source, Status: model.SourceInvalid}
				if got := (Parser{}).Parse(source, []byte(body)); !reflect.DeepEqual(got, want) {
					t.Errorf("%s %q: %+v", source, body, got)
				}
			}
		}
	})
}

func TestIsPublic(t *testing.T) {
	for s, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "::ffff:8.8.8.8": true, "2606:4700:4700::1111": true, "2001:4860:4860::8888": true,
		"0.0.0.0": false, "10.1.2.3": false, "100.64.0.1": false, "127.0.0.1": false, "169.254.1.1": false, "172.31.0.1": false,
		"192.0.0.8": false, "192.0.2.1": false, "192.168.0.1": false, "198.18.0.1": false, "198.51.100.1": false, "203.0.113.1": false,
		"224.0.0.1": false, "240.0.0.1": false, "255.255.255.255": false, "::ffff:192.168.0.1": false,
		"::": false, "::1": false, "64:ff9b::808:808": false, "100::1": false, "2001::1": false, "2001:db8::1": false, "2002::1": false,
		"3fff::1": false, "fc00::1": false, "fe80::1": false, "ff02::1": false,
	} {
		if got := IsPublic(netip.MustParseAddr(s)); got != want {
			t.Errorf("IsPublic(%s) = %v", s, got)
		}
	}
	if IsPublic(netip.Addr{}) {
		t.Error("the zero address is public")
	}
}

func TestResponseStatus(t *testing.T) {
	now := time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)
	wrap := func(err error) error { return &url.Error{Op: "Get", URL: "https://example.com", Err: err} }
	for _, c := range []struct {
		name                 string
		resp                 Response
		status, detail       string
		temporary, retryable bool
	}{
		{"ok", Response{Code: 200, Body: []byte(`{"ip":"203.0.113.10"}`)}, model.SourceOK, "", false, false},
		{"empty", Response{Code: 200}, model.SourceInvalid, "", false, false},
		{"too long", Response{Code: 200, Body: []byte(`{"ip":"203.0.113.10"}` + strings.Repeat(" ", MaxBody))}, model.SourceInvalid, "", false, false},
		{"deadline", Response{Err: wrap(fmt.Errorf("proxy: %w", context.DeadlineExceeded))}, model.SourceTimeout, "", true, true},
		{"net timeout", Response{Err: wrap(&net.DNSError{IsTimeout: true})}, model.SourceTimeout, "", true, true},
		{"timeout in the body", Response{Code: 200, Err: context.DeadlineExceeded}, model.SourceTimeout, "", true, true},
		{"canceled", Response{Err: wrap(context.Canceled)}, model.SourceCanceled, "", false, false},
		{"network", Response{Err: wrap(errors.New("connection refused"))}, model.SourceFailed, "", true, false},
		{"cut off", Response{Code: 200, Err: io.ErrUnexpectedEOF}, model.SourceFailed, "", true, false},
		{"401", Response{Code: 401}, model.SourceRefused, "HTTP 401", false, false},
		{"403", Response{Code: 403}, model.SourceRefused, "HTTP 403", false, false},
		{"404", Response{Code: 404}, model.SourceFailed, "HTTP 404", false, false},
		{"302", Response{Code: 302}, model.SourceFailed, "HTTP 302", false, false},
		{"503", Response{Code: 503, Body: []byte(`{"ip":"203.0.113.10"}`)}, model.SourceFailed, "HTTP 503", true, true},
		{"429", Response{Code: 429}, model.SourceLimited, "HTTP 429", false, false},
	} {
		c.resp.At = now
		f := docParser.Fact(model.SourceIpify, c.resp)
		if f.Source != model.SourceIpify || f.Status != c.status || f.Detail != c.detail || (f.IP != "") != (c.status == model.SourceOK) {
			t.Errorf("%s: %+v", c.name, f)
		}
		if f.Millis != 1 {
			t.Errorf("%s: a request was made, Millis = %d", c.name, f.Millis)
		}
		if c.resp.Temporary() != c.temporary || c.resp.Retryable() != c.retryable {
			t.Errorf("%s: temporary %v, retryable %v", c.name, c.resp.Temporary(), c.resp.Retryable())
		}
	}

	for v, want := range map[string]time.Duration{
		"": 15 * time.Minute, "soon": 15 * time.Minute, "-5": 15 * time.Minute, "0": 0, "90": 90 * time.Second,
		"7200": time.Hour, "99999999999999999999": time.Hour,
		now.Add(10 * time.Minute).Format(http.TimeFormat): 10 * time.Minute,
		now.Add(5 * time.Hour).Format(http.TimeFormat):    time.Hour,
		now.Add(-time.Hour).Format(http.TimeFormat):       0,
	} {
		f := docParser.Fact(model.SourceIPQuery, Response{Code: 429, Header: http.Header{"Retry-After": {v}}, At: now})
		if got := f.RetryAt.Sub(now); got != want {
			t.Errorf("Retry-After %q: %v, want %v", v, got, want)
		}
	}

	if b, err := ReadBody(strings.NewReader(strings.Repeat("x", MaxBody+100))); err != nil || len(b) != MaxBody+1 {
		t.Errorf("ReadBody: %d bytes, %v", len(b), err)
	}
}
