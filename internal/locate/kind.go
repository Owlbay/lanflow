package locate

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"lanflow/internal/model"
)

// IP kind (the 网络 page's IP 类型 check): does an address belong to a
// cloud / hosting network, which streaming sites and risk engines flag as
// a proxy, or to a network operator (ISP / mobile carrier)? Decided offline from
// the ASN and organisation the bundled GeoLite2-ASN database gives
// (Lookup): a short list of well-known hosting ASNs first, then keywords
// of the organisation name (the full name or the short one shortenOrg
// produces, so the Chinese aliases of org.go are listed too). Nothing is
// looked up online. A name cannot prove a line is residential, so a carrier
// is model.IPKindISP and never model.IPKindResidential.

// datacenterASNs are well-known cloud, hosting and CDN networks.
var datacenterASNs = map[string]bool{
	"AS13335":  true, // Cloudflare
	"AS15169":  true, // Google
	"AS396982": true, // Google Cloud
	"AS16509":  true, // Amazon AWS
	"AS14618":  true, // Amazon AWS (EC2 us-east)
	"AS8075":   true, // Microsoft Azure
	"AS45102":  true, // Alibaba Cloud (international)
	"AS37963":  true, // Alibaba Cloud (CN)
	"AS132203": true, // Tencent Cloud
	"AS45090":  true, // Tencent Cloud (CN)
	"AS136907": true, // Huawei Cloud
	"AS55990":  true, // Huawei Cloud (CN)
	"AS31898":  true, // Oracle Cloud
	"AS14061":  true, // DigitalOcean
	"AS63949":  true, // Akamai (Linode)
	"AS20940":  true, // Akamai
	"AS20473":  true, // Vultr
	"AS24940":  true, // Hetzner
	"AS16276":  true, // OVH
	"AS60781":  true, // Leaseweb
	"AS51167":  true, // Contabo
	"AS12876":  true, // Scaleway
	"AS9009":   true, // M247
	"AS60068":  true, // DataCamp
	"AS54113":  true, // Fastly
	"AS199524": true, // Gcore
	"AS21859":  true, // Zenlayer
	"AS40676":  true, // Psychz
	"AS35916":  true, // Multacom
	"AS906":    true, // DMIT
	"AS25820":  true, // IT7 (搬瓦工)
	"AS3214":   true, // xTom
	"AS135377": true, // UCloud
	"AS38365":  true, // Baidu Cloud
	"AS59019":  true, // Kingsoft Cloud
}

// ispASNs are networks of an operator whose name says something else.
var ispASNs = map[string]bool{
	"AS16591": true, // Google Fiber
}

// The words below are looked for in the organisation name, lower case.
// English ones must stand alone, or "Amazonia" and "Lawson" would be Amazon's
// and AWS, unless they are too distinctive for that (the parts below); a
// plural counts too. Chinese is not written with spaces: its
// names match anywhere.

// carrierNames name one network operator each. Its cloud brand ("China
// Telecom Cloud") stays the carrier. Names that are also ordinary words
// (Orange, Spectrum, Charter…) are among the ispWords instead.
var carrierNames = []string{
	"china telecom", "chinatelecom", "china unicom", "china mobile", "chinanet", "unicom",
	"telefonica", "telstra", "telia", "comcast", "verizon", "at&t", "vodafone", "ntt", "kddi", "softbank",
	"chunghwa", "hinet", "hkt", "pccw", "hgc", "hkbn", "sk broadband", "korea telecom", "lg u+", "lg dacom",
	"singtel", "starhub", "british telecom", "virgin media", "bell canada", "telus", "optus", "deutsche telekom",
	"bouygues", "swisscom", "kpn", "ziggo", "rostelecom",
	"中国电信", "中国联通", "中国移动", "中国教育网", "中华电信", "广电", "铁通",
}

// ispWords describe access networks; ispParts do so within a longer word, too
// ("Fibernet", "Telecomunicações"), and ispEnds at the end of one.
var (
	ispWords = []string{
		"cable", "communications", "charter", "spectrum", "cox", "orange", "bt", "sky", "dsl", "isp",
		"internet service", "rogers", "deutsche", "free sas", "sfr", "tim", "iliad",
	}
	ispParts = []string{
		"telecom", "telekom", "broadband", "wireless", "cellular", "cablevision", "fiber", "fibre", "宽带",
	}
	ispEnds = []string{"mobile"}
)

// providerNames name one hosting network each; they win over everything but
// an exception.
var providerNames = []string{
	"datacamp", "akamai", "fastly", "cloudflare", "amazon", "aws", "google", "microsoft", "azure", "oracle",
	"digitalocean", "linode", "vultr", "choopa", "constant company", "hetzner", "ovh", "ovhcloud", "leaseweb", "m247", "contabo",
	"scaleway", "online s.a.s", "ionos", "godaddy", "zenlayer", "gcore", "g-core", "psychz", "quadranet", "multacom",
	"racknerd", "misaka", "xtom", "dmit", "it7", "bandwagon", "ucloud", "kamatera", "hostinger", "namecheap", "cdn77",
	"edgecast", "limelight",
	"搬瓦工", "阿里云", "腾讯云", "华为云", "百度云", "金山云", "火山引擎", "京东云",
}

// hostingWords describe hosting networks; hostingParts do so within a longer
// word, too ("UpCloud", "Webhosting"), and hostingEnds at the end of one
// ("Rackhost").
var (
	hostingWords = []string{
		"hoster", "data center", "data-center", "dedicated", "colocation", "colo", "cdn",
	}
	hostingParts = []string{"cloud", "hosting", "datacenter", "vps"}
	hostingEnds  = []string{"host", "server"}
)

// otherEnds are words that end like the above and mean something else.
var otherEnds = strings.NewReplacer("automobile", "", "observer", "", "ghost", "")

// Kind returns the model.IPKind of an address with ASN asn (e.g.
// "AS13335", may be "") and organisation org (short or full name). A name
// that describes both kinds of network without being a known one's
// ("Mobile Cloud Servers") tells nothing.
func Kind(asn, org string) string {
	switch asn = strings.ToUpper(strings.TrimSpace(asn)); {
	case ispASNs[asn]:
		return model.IPKindISP
	case datacenterASNs[asn]:
		return model.IPKindDatacenter
	}
	low := strings.ToLower(org)
	if hasWord(low, []string{"google fiber", "google-fiber"}) {
		return model.IPKindISP
	}
	if hasWord(low, providerNames) {
		return model.IPKindDatacenter
	}
	if hasWord(low, carrierNames) {
		return model.IPKindISP
	}
	low = otherEnds.Replace(low)
	isp := hasWord(low, ispWords) || hasPart(low, ispParts) || hasEnd(low, ispEnds)
	hosting := hasWord(low, hostingWords) || hasPart(low, hostingParts) || hasEnd(low, hostingEnds)
	switch {
	case isp && !hosting:
		return model.IPKindISP
	case hosting && !isp:
		return model.IPKindDatacenter
	}
	return model.IPKindUnknown
}

func hasPart(s string, parts []string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(s, p) })
}

// hasWord reports whether one of words stands in s, a plural of it included.
func hasWord(s string, words []string) bool { return hasWords(s, words, false) }

// hasEnd is hasWord for words that may also be the end of a longer one.
func hasEnd(s string, words []string) bool { return hasWords(s, words, true) }

func hasWords(s string, words []string, end bool) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		for from := 0; ; {
			i := strings.Index(s[from:], w)
			if i < 0 {
				return false
			}
			i += from
			after := s[i+len(w):]
			if (end || !letterBefore(s[:i], w)) && (!letterAfter(after, w) || strings.HasPrefix(after, "s") && !letterAfter(after[1:], w)) {
				return true
			}
			_, size := utf8.DecodeRuneInString(s[i:])
			from = i + size
		}
	})
}

// letterBefore reports whether w, which follows s, is the end of a longer
// word; letterAfter whether w, which s follows, is the start of one.
func letterBefore(s, w string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	first, _ := utf8.DecodeRuneInString(w)
	return wordRune(r) && wordRune(first)
}

func letterAfter(s, w string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(w)
	return wordRune(r) && wordRune(last)
}

// wordRune reports whether r is part of a word that is set off by spaces or
// punctuation, which Chinese ones are not.
func wordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unicode.Is(unicode.Han, r)
}
