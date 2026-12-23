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

// hostingLists are the lists (ProbeList.ID) of cloud and CDN networks: a
// hit is evidence of a datacenter. The others (Tor, Apple, Spamhaus) say
// nothing about the kind of network.
var hostingLists = []string{"aws", "google", "oracle", "cloudflare"}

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

// kind weighs the positive evidence: "no" and missing fields take no part.
func kind(facts []model.SourceFact, ev Evidence) (string, []string) {
	var hosting, mobile, residential, isp []string
	add := func(to *[]string, source string) {
		if !slices.Contains(*to, source) {
			*to = append(*to, source)
		}
	}
	for _, h := range ev.Lists {
		if slices.Contains(hostingLists, h.List) {
			add(&hosting, h.List)
		}
	}
	for _, f := range facts {
		if isTrue(f.Datacenter) {
			add(&hosting, f.Source)
		}
		if isTrue(f.Mobile) {
			add(&mobile, f.Source)
		}
		if isTrue(f.Residential) {
			add(&residential, f.Source)
		}
	}
	switch ev.ASNKind {
	case model.IPKindDatacenter:
		add(&hosting, FromASN)
	case model.IPKindISP, model.IPKindResidential:
		// A name cannot prove a home connection.
		add(&isp, FromASN)
	}

	access := slices.Concat(mobile, residential, isp)
	switch {
	case len(hosting) > 0 && len(access) > 0:
		from := hosting
		for _, s := range access {
			add(&from, s)
		}
		return model.IPKindConflict, from
	case len(hosting) > 0:
		return model.IPKindDatacenter, hosting
	case len(mobile) > 0:
		return model.IPKindMobile, mobile
	case len(residential) > 0:
		return model.IPKindResidential, residential
	case len(isp) > 0:
		return model.IPKindISP, isp
	}
	return model.IPKindUnknown, nil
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

func isTrue(b *bool) bool { return b != nil && *b }
