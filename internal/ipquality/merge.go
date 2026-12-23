package ipquality

import (
	"cmp"
	"net/netip"
	"slices"

	"lanflow/internal/geo"
	"lanflow/internal/model"
)

// Names of local evidence in ExitAddress.PlaceFrom and KindFrom.
const (
	FromGeoIP = "GeoIP"
	FromASN   = "ASN"
)

// Evidence is what is known locally about one address.
type Evidence struct {
	// Info must come from the local databases alone. A Place filled in
	// from a trace would count as a second piece of evidence for the
	// country and make a false match.
	Info model.EndpointInfo
	// ASNKind is locate.Kind of Info's ASN and organisation.
	ASNKind      string
	Lists        []model.ListHit
	ListsChecked []string
	Registry     *model.Registry // nil = not queried
}

// Addresses returns the addresses the sources saw, the primary one first:
// the keys Merge looks up in its evidence.
func Addresses(facts []model.SourceFact) []string {
	ips, _ := group(facts)
	return ips
}

// Merge groups the facts by the address each source saw and draws the
// conclusions for each address from the facts and the evidence about that
// address only. The primary address, first in the result, is the one
// Cloudflare saw, else ipify, IPQuery, IPPure. evidence is keyed by
// address (Addresses); a missing entry means that nothing is known
// locally. Merge changes none of its arguments and can be called again
// when more evidence is in.
func Merge(facts []model.SourceFact, evidence map[string]Evidence) []model.ExitAddress {
	ips, by := group(facts)
	var out []model.ExitAddress
	for _, ip := range ips {
		out = append(out, conclude(ip, by[ip], evidence[ip]))
	}
	return out
}

// LocalOnly is what the evidence alone says about an address no source
// confirmed in this run (IPReport.LastKnown).
func LocalOnly(ip string, ev Evidence) model.ExitAddress {
	return conclude(ip, nil, ev)
}

// rank orders the sources: the first one that saw an address decides the
// primary address.
func rank(source string) int {
	order := []string{model.SourceCloudflare, model.SourceIpify, model.SourceIPQuery, model.SourceIPPure}
	if i := slices.Index(order, source); i >= 0 {
		return i
	}
	return len(order)
}

func group(facts []model.SourceFact) (ips []string, by map[string][]model.SourceFact) {
	sorted := slices.Clone(facts)
	slices.SortStableFunc(sorted, func(a, b model.SourceFact) int { return cmp.Compare(rank(a.Source), rank(b.Source)) })
	by = map[string][]model.SourceFact{}
	for _, f := range sorted {
		if f.Status != model.SourceOK {
			continue
		}
		a, err := netip.ParseAddr(f.IP)
		if err != nil {
			continue
		}
		ip := a.Unmap().String()
		if by[ip] == nil {
			ips = append(ips, ip)
		}
		by[ip] = append(by[ip], f)
	}
	return ips, by
}

// conclude draws the conclusions for ip from the facts of the sources that
// saw it.
func conclude(ip string, facts []model.SourceFact, ev Evidence) model.ExitAddress {
	a := model.ExitAddress{
		IP:           ip,
		Local:        ev.Info,
		Region:       region(facts, ev),
		Hints:        hints(ev),
		Lists:        ev.Lists,
		ListsChecked: ev.ListsChecked,
		Registry:     ev.Registry,
	}
	a.Local.IP = ip
	for _, f := range facts {
		if !slices.Contains(a.SeenBy, f.Source) {
			a.SeenBy = append(a.SeenBy, f.Source)
		}
	}
	a.Place, a.PlaceFrom = place(facts, ev)
	a.Kind, a.KindFrom = kind(facts, ev)
	return a
}

// cloudflare returns what Cloudflare said about the country. Its
// dual-stack variants are the same source, not further evidence.
func cloudflare(facts []model.SourceFact) (country, colo string) {
	for _, f := range facts {
		switch f.Source {
		case model.SourceCloudflare, model.SourceCloudflare4, model.SourceCloudflare6:
			if f.Country != "" {
				return f.Country, f.Colo
			}
		}
	}
	return "", ""
}

// place is the location to show: Cloudflare's country, with the city of
// the answering data centre when that is in the same country, else the
// local database. A data centre alone does not say where the address is.
func place(facts []model.SourceFact, ev Evidence) (*model.Place, string) {
	if country, colo := cloudflare(facts); country != "" {
		if p, ok := geo.FromTrace("", colo); ok && p.Country == country {
			return &p, model.SourceCloudflare
		}
		p, ok := geo.Country(country)
		if !ok {
			return &model.Place{Country: country, City: country}, model.SourceCloudflare
		}
		p.Country, p.City = country, geo.CountryName(country)
		return &p, model.SourceCloudflare
	}
	if ev.Info.Place != nil {
		p := *ev.Info.Place
		return &p, FromGeoIP
	}
	return nil, ""
}

// kindSource is something kind goes by.
type kindSource struct {
	name string // as in KindFrom
	// say is what it says about an address: the kinds it speaks for, none
	// when it only says what the address is not. asked reports that it said
	// anything, partial that it left something out.
	say func(facts []model.SourceFact, ev Evidence) (kinds []string, asked, partial bool)
}

// kindSources is everything kind goes by, in the order of KindFrom. kind and
// KindSources see no other evidence, and package probehist keeps only these
// names: what is to have a say in the kind is added here and nowhere else.
var kindSources = []kindSource{
	hostingList("aws"),
	hostingList("google"),
	hostingList("oracle"),
	hostingList("cloudflare"),
	riskSource(model.SourceIPQuery, func(f model.SourceFact) []flag {
		return []flag{{f.Datacenter, model.IPKindDatacenter}, {f.Mobile, model.IPKindMobile}}
	}),
	riskSource(model.SourceIPPure, func(f model.SourceFact) []flag {
		return []flag{{f.Residential, model.IPKindResidential}}
	}),
	{FromASN, func(_ []model.SourceFact, ev Evidence) (kinds []string, asked, _ bool) {
		switch ev.ASNKind {
		case model.IPKindDatacenter:
			return []string{model.IPKindDatacenter}, true, false
		case model.IPKindISP, model.IPKindResidential:
			// A name cannot prove a home connection.
			return []string{model.IPKindISP}, true, false
		}
		return nil, ev.Info.ASN != "" || ev.Info.ISP != "", false
	}},
}

// hostingList is a list (ProbeList.ID) of cloud and CDN networks: a hit is
// evidence of a datacenter. The others (Tor, Apple, Spamhaus) say nothing
// about the kind of network.
func hostingList(id string) kindSource {
	return kindSource{id, func(_ []model.SourceFact, ev Evidence) (kinds []string, asked, _ bool) {
		if slices.ContainsFunc(ev.Lists, func(h model.ListHit) bool { return h.List == id }) {
			return []string{model.IPKindDatacenter}, true, false
		}
		return nil, slices.Contains(ev.ListsChecked, id), false
	}}
}

// flag is a yes or no of a risk source, nil = not reported, and the kind a
// yes speaks for.
type flag struct {
	set  *bool
	kind string
}

func riskSource(name string, flags func(model.SourceFact) []flag) kindSource {
	return kindSource{name, func(facts []model.SourceFact, _ Evidence) (kinds []string, asked, partial bool) {
		for _, f := range facts {
			if f.Source != name {
				continue
			}
			for _, v := range flags(f) {
				if v.set == nil {
					partial = true
					continue
				}
				asked = true
				if *v.set {
					kinds = append(kinds, v.kind)
				}
			}
		}
		return kinds, asked, asked && partial
	}}
}

// kind weighs the positive evidence: "no" and missing fields take no part.
func kind(facts []model.SourceFact, ev Evidence) (string, []string) {
	from := map[string][]string{} // by the kind they speak for
	for _, s := range kindSources {
		kinds, _, _ := s.say(facts, ev)
		for _, k := range kinds {
			from[k] = append(from[k], s.name)
		}
	}
	hosting := from[model.IPKindDatacenter]
	access := []string{model.IPKindMobile, model.IPKindResidential, model.IPKindISP} // the strongest first
	if len(hosting) > 0 {
		all := hosting
		for _, k := range access {
			for _, name := range from[k] {
				if !slices.Contains(all, name) {
					all = append(all, name)
				}
			}
		}
		if len(from) > 1 {
			return model.IPKindConflict, all
		}
		return model.IPKindDatacenter, hosting
	}
	for _, k := range access {
		if len(from[k]) > 0 {
			return k, from[k]
		}
	}
	return model.IPKindUnknown, nil
}

// KindSources names what had a say in a.Kind, whatever it said: a list a was
// compared with counts without a hit. a and facts are of one report. Two
// kinds of one exit can be compared only when the names are the same: with
// others kind goes by weaker or stronger evidence. partial reports that a
// source left out some of what is asked of it, so that the names do not tell
// what the kind was judged from.
func KindSources(a model.ExitAddress, facts []model.SourceFact) (names []string, partial bool) {
	_, by := group(facts)
	// ASNKind is derived from Info, which is enough to tell whether the
	// database knows the address.
	ev := Evidence{Info: a.Local, Lists: a.Lists, ListsChecked: a.ListsChecked}
	for _, s := range kindSources {
		switch _, asked, part := s.say(by[a.IP], ev); {
		case part:
			partial = true
		case asked:
			names = append(names, s.name)
		}
	}
	return names, partial
}

// KindSourceNames are all names KindSources can return.
func KindSourceNames() []string {
	var names []string
	for _, s := range kindSources {
		names = append(names, s.name)
	}
	return names
}

// region compares the independent pieces of evidence for the country: the
// local database, Cloudflare, IPQuery and IPPure.
func region(facts []model.SourceFact, ev Evidence) string {
	var said []string
	add := func(country string) {
		if country = countryCode(country); country != "" {
			said = append(said, country)
		}
	}
	if ev.Info.Place != nil {
		add(ev.Info.Place.Country)
	}
	cf, _ := cloudflare(facts)
	add(cf)
	for _, f := range facts {
		if f.Source == model.SourceIPQuery || f.Source == model.SourceIPPure {
			add(f.Country)
		}
	}
	if len(said) < 2 {
		return model.RegionUnknown
	}
	for _, c := range said[1:] {
		if c != said[0] {
			return model.RegionDiffer
		}
	}
	return model.RegionMatch
}
