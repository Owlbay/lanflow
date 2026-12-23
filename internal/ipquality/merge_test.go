package ipquality

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/model"
)

const (
	ipA = "203.0.113.10"
	ipB = "203.0.113.12"
	ip6 = "2001:db8::1"
)

func ok(source, ip, country string) model.SourceFact {
	return model.SourceFact{Source: source, Status: model.SourceOK, IP: ip, Country: country}
}

func geoIP(country string) model.EndpointInfo {
	return model.EndpointInfo{Place: &model.Place{Country: country, City: "数据库"}}
}

func TestMergeAddresses(t *testing.T) {
	pure := ok(model.SourceIPPure, ip6, "JP")
	pure.Score = new(5)
	query := ok(model.SourceIPQuery, ipB, "US")
	query.Score = new(70)
	trace := ok(model.SourceCloudflare, ipA, "JP")
	trace.Colo = "NRT"
	facts := []model.SourceFact{pure, query, ok(model.SourceIpify, "::ffff:"+ipA, ""), trace,
		{Source: model.SourceRegistry, Status: model.SourceTimeout, IP: "203.0.113.99"}}
	before := slices.Clone(facts)

	if got := Addresses(facts); !slices.Equal(got, []string{ipA, ipB, ip6}) {
		t.Fatalf("Addresses = %v", got)
	}
	got := Merge(facts, map[string]Evidence{
		ipB: {Info: geoIP("US"), Lists: []model.ListHit{{List: "tor"}}, ListsChecked: []string{"tor"}, Registry: &model.Registry{Name: "EXAMPLE"}},
	})
	if len(got) != 3 {
		t.Fatalf("%d addresses: %+v", len(got), got)
	}
	a, b, c := got[0], got[1], got[2]
	if a.IP != ipA || !slices.Equal(a.SeenBy, []string{model.SourceCloudflare, model.SourceIpify}) {
		t.Errorf("A: %+v", a)
	}
	if a.Place == nil || a.Place.City != "东京" || a.PlaceFrom != model.SourceCloudflare {
		t.Errorf("A place: %+v from %q", a.Place, a.PlaceFrom)
	}
	if b.IP != ipB || !slices.Equal(b.SeenBy, []string{model.SourceIPQuery}) || b.Region != model.RegionMatch || b.PlaceFrom != FromGeoIP {
		t.Errorf("B: %+v", b)
	}
	if c.IP != ip6 || !slices.Equal(c.SeenBy, []string{model.SourceIPPure}) || c.Place != nil {
		t.Errorf("IPv6: %+v", c)
	}
	// What was found for B, its score included, belongs to B only: the
	// score stays in the fact of the source, which only B names.
	if a.Lists != nil || a.ListsChecked != nil || a.Registry != nil || a.Local.Place != nil || slices.Contains(a.SeenBy, model.SourceIPQuery) {
		t.Errorf("A got evidence of B: %+v", a)
	}
	if len(b.Lists) != 1 || b.Registry == nil || b.Local.IP != ipB {
		t.Errorf("B lost its evidence: %+v", b)
	}
	if !reflect.DeepEqual(facts, before) {
		t.Error("Merge changed the facts")
	}

	// Without Cloudflare the next source gives the primary address.
	if got := Addresses(facts[:2]); !slices.Equal(got, []string{ipB, ip6}) {
		t.Errorf("without echo sources: %v", got)
	}
	if got := Merge([]model.SourceFact{{Source: model.SourceCloudflare, Status: model.SourceTimeout}}, nil); got != nil {
		t.Errorf("no source answered: %+v", got)
	}
}

func TestMergeKind(t *testing.T) {
	no := new(false)
	query := func(set func(*model.SourceFact)) model.SourceFact {
		f := ok(model.SourceIPQuery, ipA, "")
		f.Mobile, f.VPN, f.Tor, f.Proxy, f.Datacenter = no, no, no, no, no
		set(&f)
		return f
	}
	allNo := query(func(*model.SourceFact) {})
	hosting := query(func(f *model.SourceFact) { f.Datacenter = new(true) })
	mobile := query(func(f *model.SourceFact) { f.Mobile = new(true) })
	home := ok(model.SourceIPPure, ipA, "")
	home.Residential = new(true)
	notHome := ok(model.SourceIPPure, ipA, "")
	notHome.Residential = no
	homeB := home
	homeB.IP = ipB
	list := func(id string) Evidence { return Evidence{Lists: []model.ListHit{{List: id}, {List: id}}} }
	asn := func(kind string) Evidence { return Evidence{ASNKind: kind} }

	for _, c := range []struct {
		name  string
		facts []model.SourceFact
		ev    Evidence
		kind  string
		from  []string
	}{
		{"all no", []model.SourceFact{allNo, notHome}, Evidence{}, model.IPKindUnknown, nil},
		{"unknown name", []model.SourceFact{allNo}, asn(model.IPKindUnknown), model.IPKindUnknown, nil},
		{"hosting flag", []model.SourceFact{hosting, notHome}, Evidence{}, model.IPKindDatacenter, []string{"IPQuery"}},
		{"hosting ASN", []model.SourceFact{allNo}, asn(model.IPKindDatacenter), model.IPKindDatacenter, []string{"ASN"}},
		{"aws range", []model.SourceFact{allNo}, list("aws"), model.IPKindDatacenter, []string{"aws"}},
		{"cdn range", nil, list("cloudflare"), model.IPKindDatacenter, []string{"cloudflare"}},
		{"tor list", nil, list("tor"), model.IPKindUnknown, nil},
		{"apple list", nil, list("apple"), model.IPKindUnknown, nil},
		{"drop list", nil, list("drop"), model.IPKindUnknown, nil},
		{"mobile", []model.SourceFact{mobile}, Evidence{}, model.IPKindMobile, []string{"IPQuery"}},
		{"residential", []model.SourceFact{allNo, home}, Evidence{}, model.IPKindResidential, []string{"IPPure"}},
		{"operator name", []model.SourceFact{allNo}, asn(model.IPKindISP), model.IPKindISP, []string{"ASN"}},
		{"operator name, old value", []model.SourceFact{allNo}, asn(model.IPKindResidential), model.IPKindISP, []string{"ASN"}},
		{"mobile over the others", []model.SourceFact{mobile, home}, asn(model.IPKindISP), model.IPKindMobile, []string{"IPQuery"}},
		{"residential over operator", []model.SourceFact{home}, asn(model.IPKindISP), model.IPKindResidential, []string{"IPPure"}},
		{"hosting and residential", []model.SourceFact{hosting, home}, Evidence{}, model.IPKindConflict, []string{"IPQuery", "IPPure"}},
		{"hosting and operator", []model.SourceFact{hosting}, asn(model.IPKindISP), model.IPKindConflict, []string{"IPQuery", "ASN"}},
		{"range and mobile", []model.SourceFact{mobile}, list("google"), model.IPKindConflict, []string{"google", "IPQuery"}},
		{"evidence about another address", []model.SourceFact{hosting, homeB}, Evidence{}, model.IPKindDatacenter, []string{"IPQuery"}},
	} {
		// An echo makes sure that there is an address to judge.
		facts := append([]model.SourceFact{ok(model.SourceCloudflare, ipA, "")}, c.facts...)
		a := Merge(facts, map[string]Evidence{ipA: c.ev})[0]
		if a.Kind != c.kind || !slices.Equal(a.KindFrom, c.from) {
			t.Errorf("%s: %s from %v, want %s from %v", c.name, a.Kind, a.KindFrom, c.kind, c.from)
		}
	}
}

func TestMergeRegion(t *testing.T) {
	all := func(cf, query, pure string) []model.SourceFact {
		return []model.SourceFact{ok(model.SourceCloudflare, ipA, cf), ok(model.SourceIPQuery, ipA, query), ok(model.SourceIPPure, ipA, pure)}
	}
	for _, c := range []struct {
		name  string
		facts []model.SourceFact
		local string
		want  string
	}{
		{"four agree", all("JP", "JP", "JP"), "jp", model.RegionMatch},
		{"two agree", all("JP", "", ""), "JP", model.RegionMatch},
		{"one differs", all("JP", "JP", "US"), "JP", model.RegionDiffer},
		{"one alone", all("JP", "", ""), "", model.RegionUnknown},
		{"none", all("", "", ""), "", model.RegionUnknown},
		{"another address", []model.SourceFact{ok(model.SourceCloudflare, ipA, "JP"), ok(model.SourceIPPure, ipB, "US")}, "", model.RegionUnknown},
		{"ipify has no say", []model.SourceFact{ok(model.SourceCloudflare, ipA, "JP"), ok(model.SourceIpify, ipA, "JP")}, "", model.RegionUnknown},
		{"Cloudflare counts once", []model.SourceFact{ok(model.SourceCloudflare, ipA, "JP"), ok(model.SourceCloudflare4, ipA, "JP")}, "", model.RegionUnknown},
	} {
		ev := Evidence{}
		if c.local != "" {
			ev.Info = geoIP(c.local)
		}
		if got := Merge(c.facts, map[string]Evidence{ipA: ev})[0].Region; got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestMergeRegionBackfill(t *testing.T) {
	// The trace gave no country, only the database has one: it is shown,
	// but it does not agree with itself.
	noLoc := ok(model.SourceCloudflare, ipA, "")
	noLoc.Colo = "LAX"
	a := Merge([]model.SourceFact{noLoc}, map[string]Evidence{ipA: {Info: geoIP("JP")}})[0]
	if a.Region != model.RegionUnknown || a.Place == nil || a.Place.Country != "JP" || a.PlaceFrom != FromGeoIP {
		t.Errorf("only the database: region %s, place %+v from %q", a.Region, a.Place, a.PlaceFrom)
	}

	// The other way round: the database has none.
	a = Merge([]model.SourceFact{ok(model.SourceCloudflare, ipA, "JP")}, nil)[0]
	if a.Region != model.RegionUnknown || a.Local.Place != nil || a.PlaceFrom != model.SourceCloudflare {
		t.Errorf("only the trace: %+v", a)
	}

	// Neither: the data centre does not say where the address is.
	if a = Merge([]model.SourceFact{noLoc}, nil)[0]; a.Place != nil || a.PlaceFrom != "" || a.Region != model.RegionUnknown {
		t.Errorf("only the data centre: %+v", a)
	}

	// A data centre in another country does not move the address there.
	far := ok(model.SourceCloudflare, ipA, "HK")
	far.Colo = "LAX"
	if a = Merge([]model.SourceFact{far}, nil)[0]; a.Place == nil || a.Place.Country != "HK" {
		t.Errorf("far data centre: %+v", a.Place)
	}
}

func TestLocalOnly(t *testing.T) {
	a := LocalOnly(ipA, Evidence{Info: geoIP("JP"), ASNKind: model.IPKindDatacenter})
	if a.IP != ipA || a.SeenBy != nil || a.PlaceFrom != FromGeoIP || a.Kind != model.IPKindDatacenter || a.Region != model.RegionUnknown {
		t.Errorf("%+v", a)
	}
}

func TestHints(t *testing.T) {
	for _, c := range []struct {
		org string
		ptr string
		reg string
		out []string
	}{
		{"Example Cloud", "server1.example.com", "", nil},
		{"", "static-203-0-113-10.example.net", "", []string{model.HintStatic}},
		{"", "10.113.0.203.dynamic.example.net.", "", []string{model.HintDynamic}},
		{"", "pool-203-0-113-10.example.net", "", []string{model.HintDynamic}},
		{"", "PPP12.example.co.jp", "", []string{model.HintDynamic}},
		{"", "mail.liverpool.example.com", "", nil},
		{"", "www.staticfiles.com", "", nil}, // the domain is only a name
		{"Example University", "", "", []string{model.HintEducation}},
		{"Universal Hosting", "", "", nil},
		{"中国教育网", "", "", []string{model.HintEducation}},
		{"", "", "CERNET-CN", []string{model.HintEducation}},
		{"", "host.example.edu", "", []string{model.HintEducation}},
		{"", "host.example.ac.jp", "", []string{model.HintEducation}},
		{"", "host.example.ac", "", nil},
		{"Space Exploration Technologies (Starlink)", "dynamic.example.net", "", []string{model.HintSatellite, model.HintDynamic}},
		{"", "customer.tokyo.starlinkisp.net", "", []string{model.HintSatellite}},
	} {
		ev := Evidence{Info: model.EndpointInfo{ISP: c.org}, Registry: &model.Registry{Name: c.reg}}
		if c.ptr != "" {
			ev.Registry.PTR = []string{c.ptr}
		}
		a := Merge([]model.SourceFact{ok(model.SourceCloudflare, ipA, "")}, map[string]Evidence{ipA: ev})[0]
		if !slices.Equal(a.Hints, c.out) || a.Kind != model.IPKindUnknown {
			t.Errorf("%q %q %q: hints %v, kind %s", c.org, c.ptr, c.reg, a.Hints, a.Kind)
		}
	}
}

func TestCompleteness(t *testing.T) {
	query, pure := ok(model.SourceIPQuery, ipA, "JP"), ok(model.SourceIPPure, ipA, "JP")
	query.Score = new(0)
	facts := []model.SourceFact{ok(model.SourceCloudflare, ipA, "JP"), query, pure}
	status := func(source, s string) model.SourceFact { return model.SourceFact{Source: source, Status: s} }
	addr := func(r *model.Registry) []model.ExitAddress {
		info := geoIP("JP")
		info.ASN = "AS64500"
		return Merge(facts, map[string]Evidence{ipA: {Info: info, ASNKind: model.IPKindDatacenter, ListsChecked: []string{"tor"}, Registry: r}})
	}
	good := model.Registry{RDAPStatus: model.SourceOK, RoutingStatus: model.SourceOK, RPKIStatus: model.SourceOK, PTRStatus: model.SourceOK, Origins: []model.Origin{{ASN: "AS64500", RPKI: "unknown"}}}
	with := func(set func(*model.Registry)) *model.Registry { r := good; set(&r); return &r }

	for _, c := range []struct {
		name           string
		plan           Plan
		facts          []model.SourceFact
		addrs          []model.ExitAddress
		valid, planned int
	}{
		{"nothing", Plan{}, nil, nil, 0, 1},
		{"no address: the rest does not apply", Plan{Lists: []string{"tor"}, Registry: true},
			[]model.SourceFact{status(model.SourceIPQuery, model.SourceTimeout), status(model.SourceIPPure, model.SourcePaused)}, nil, 0, 3},
		{"IPPure gave no score", Plan{}, facts, addr(nil), 6, 7},
		{"IPPure off", Plan{}, []model.SourceFact{query, status(model.SourceIPPure, model.SourceOff)}, addr(nil), 6, 6},
		{"expired list", Plan{Lists: []string{"tor", "aws"}}, facts, addr(nil), 7, 9},
		{"registry", Plan{Registry: true}, facts, addr(&good), 10, 11},
		{"registry not in yet", Plan{Registry: true}, facts, addr(nil), 6, 11},
		{"registry off", Plan{}, facts, addr(&good), 6, 7},
		{"PTR not applicable", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) { r.PTRStatus = model.SourceSkipped })), 9, 10},
		{"routing failed", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) {
			r.RoutingStatus, r.RPKIStatus, r.Origins = model.SourceTimeout, model.SourceSkipped, nil
		})), 8, 11},
		{"RPKI not obtained", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) {
			r.RPKIStatus, r.Origins = model.SourceTimeout, []model.Origin{{ASN: "AS64500"}}
		})), 9, 11},
		{"fourth origin not asked about", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) {
			r.Origins = []model.Origin{{ASN: "AS64500", RPKI: "valid"}, {ASN: "AS64501", RPKI: "valid"}, {ASN: "AS64502", RPKI: "valid"}, {ASN: "AS64503"}}
		})), 10, 11},
		{"origins unknown", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) { r.RPKIStatus, r.Origins = model.SourceInvalid, nil })), 9, 11},
		{"not announced", Plan{Registry: true}, facts, addr(with(func(r *model.Registry) { r.RPKIStatus, r.Origins = model.SourceSkipped, nil })), 9, 10},
	} {
		if v, p := Completeness(c.plan, c.facts, c.addrs); v != c.valid || p != c.planned {
			t.Errorf("%s: %d / %d, want %d / %d", c.name, v, p, c.valid, c.planned)
		}
	}
}

func TestKindSources(t *testing.T) {
	no := new(false)
	echo := ok(model.SourceCloudflare, ipA, "JP")
	query := ok(model.SourceIPQuery, ipA, "")
	query.Mobile, query.Datacenter = no, no
	pure := ok(model.SourceIPPure, ipA, "")
	pure.Residential = no
	with := func(f model.SourceFact, fn func(f *model.SourceFact)) model.SourceFact { fn(&f); return f }
	lists := func(hits []string, checked ...string) Evidence {
		ev := Evidence{ListsChecked: checked}
		for _, id := range hits {
			ev.Lists = append(ev.Lists, model.ListHit{List: id})
		}
		return ev
	}
	db := func(asn, org, kind string) Evidence {
		return Evidence{Info: model.EndpointInfo{ASN: asn, ISP: org}, ASNKind: kind}
	}
	for name, c := range map[string]struct {
		facts   []model.SourceFact
		ev      Evidence
		names   string
		partial bool
	}{
		"both":            {[]model.SourceFact{pure, query}, Evidence{}, "IPQuery,IPPure", false},
		"failed":          {[]model.SourceFact{with(query, func(f *model.SourceFact) { f.Status = model.SourceTimeout }), pure}, Evidence{}, "IPPure", false},
		"another address": {[]model.SourceFact{query, with(pure, func(f *model.SourceFact) { f.IP = ipB })}, Evidence{}, "IPQuery", false},
		"left out":        {[]model.SourceFact{query, with(pure, func(f *model.SourceFact) { f.Residential = nil })}, Evidence{}, "IPQuery", false},
		"in part":         {[]model.SourceFact{with(query, func(f *model.SourceFact) { f.Datacenter = nil }), pure}, Evidence{}, "IPPure", true},
		"none":            {nil, Evidence{}, "", false},

		"lists without a hit":      {nil, lists(nil, "aws", "oracle"), "aws,oracle", false},
		"lists with a hit":         {nil, lists([]string{"aws"}, "oracle", "aws"), "aws,oracle", false},
		"lists that do not matter": {nil, lists([]string{"tor"}, "tor", "apple", "drop"), "", false},
		"known hosting":            {nil, db("AS64500", "Example Cloud", model.IPKindDatacenter), "ASN", false},
		"known, kind unknown":      {nil, db("AS64500", "Example", model.IPKindUnknown), "ASN", false},
		"known by name":            {nil, db("", "Example", model.IPKindUnknown), "ASN", false},
		"not known":                {nil, db("", "", model.IPKindUnknown), "", false},
		"country only":             {nil, Evidence{Info: geoIP("JP")}, "", false},
	} {
		facts := append([]model.SourceFact{echo}, c.facts...)
		names, partial := KindSources(Merge(facts, map[string]Evidence{ipA: c.ev})[0], facts)
		if strings.Join(names, ",") != c.names || partial != c.partial {
			t.Errorf("%s: %q, %v", name, names, partial)
		}
	}

	// Whatever backs a kind is among them, and all can be there at once.
	yes := new(true)
	facts := []model.SourceFact{echo, query, pure}
	facts[1].Mobile, facts[1].Datacenter, facts[2].Residential = yes, yes, yes
	ev := db("AS64500", "Example Telecom", model.IPKindISP)
	ev.Lists = lists([]string{"tor", "aws", "google", "oracle", "cloudflare", "apple", "drop"}).Lists
	a := Merge(facts, map[string]Evidence{ipA: ev})[0]
	names, _ := KindSources(a, facts)
	if want := []string{"aws", "google", "oracle", "cloudflare", "IPQuery", "IPPure", "ASN"}; a.Kind != model.IPKindConflict ||
		!slices.Equal(a.KindFrom, want) || !slices.Equal(names, want) || !slices.Equal(KindSourceNames(), want) {
		t.Errorf("%s from %q, sources %q of %q", a.Kind, a.KindFrom, names, KindSourceNames())
	}
}
