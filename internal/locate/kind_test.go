package locate

import (
	"testing"

	"lanflow/internal/model"
)

// Kind matches whole words, tells carriers' brands from names that only
// describe, and keeps the providers whose names sound like a carrier's.
func TestKindWords(t *testing.T) {
	const dc, isp, unknown = model.IPKindDatacenter, model.IPKindISP, model.IPKindUnknown
	for _, c := range []struct{ asn, org, want string }{
		{"AS16591", "Google Fiber Inc.", isp},
		{"AS16591", "Google", isp}, // as shortenOrg leaves it
		{"", "GOOGLE-FIBER", isp},
		{"", "TELECOM AMAZONIA LTDA", isp},
		{"", "Amazonas Internet", unknown},
		{"", "Lawson Broadband", isp},
		{"", "Akamai Communications, Inc.", dc},
		{"", "Oracle Communications", dc},
		{"", "AMAZON-02", dc},
		{"", "AWS", dc},
		{"", "OVHcloud", dc},
		{"", "Real Hosts Limited", dc},
		{"", "Dedicated Servers Ltd", dc},
		{"", "Telecoms of Example", isp},
		{"", "Exemplo Telecomunicações Ltda", isp},
		{"", "AT&T Enterprises, LLC", isp},
		{"", "LG U+", isp},
		{"", "China Telecom Cloud", isp},
		{"", "CHINATELECOM Cloud Hubei", isp},
		{"", "中国移动云", isp},
		{"", "新中国电信2023宽带", isp},
		{"", "某某宽带", isp},
		{"", "Orange S.A.", isp},
		{"", "Orange Hosting Servers", unknown},
		{"", "Mobile Cloud Servers", unknown},
		{"", "Internet Service Hosting", unknown},
		{"", "Observers of Example", unknown},
		{"", "UpCloud Ltd", dc},
		{"", "BlueVPS OU", dc},
		{"", "Rackhost Zrt.", dc},
		{"", "Flyservers S.A.", dc},
		{"", "Ghost Networks", unknown},
		{"", "Fibernet", isp},
		{"", "Lycamobile USA Inc", isp},
		{"", "Example Automobile Works", unknown},
		{"", "Cloud Telecom Lda", unknown},
		{"", "WellSky Corporation", unknown},
		{"", shortenOrg("AMAZONIA TELECOMUNICACOES LTDA"), isp},
		{"", shortenOrg("AMAZON-02"), dc},
		{"", shortenOrg("Dmitry Example"), unknown},
		{"", shortenOrg("CERNET2 IX at Example University"), isp},
	} {
		if got := Kind(c.asn, c.org); got != c.want {
			t.Errorf("Kind(%q, %q) = %q, want %q", c.asn, c.org, got, c.want)
		}
	}
}

// Kind: hosting by ASN or provider name, carriers by name, a carrier's
// cloud brand stays a carrier, and nothing known is unknown.
func TestKind(t *testing.T) {
	cases := []struct {
		asn, org, want string
	}{
		{"AS13335", "Cloudflare", model.IPKindDatacenter},
		{"as20473", "", model.IPKindDatacenter},
		{"AS64512", "Vultr", model.IPKindDatacenter},
		{"", "Hetzner Online GmbH", model.IPKindDatacenter},
		{"", "Some Random Hosting Ltd", model.IPKindDatacenter},
		{"AS4812", "中国电信", model.IPKindISP},
		{"AS4134", "CHINANET-BACKBONE China Telecom", model.IPKindISP},
		{"AS7922", "Comcast Cable Communications, LLC", model.IPKindISP},
		{"AS9808", "China Mobile Communications Group", model.IPKindISP},
		{"", "China Telecom Cloud", model.IPKindISP},
		{"AS45102", "阿里云", model.IPKindDatacenter},
		{"", "阿里云", model.IPKindDatacenter},
		{"", shortenOrg("Alibaba (US) Technology Co., Ltd."), model.IPKindDatacenter},
		{"", "", model.IPKindUnknown},
		{"AS64496", "Example Networks", model.IPKindUnknown},
	}
	for _, c := range cases {
		if got := Kind(c.asn, c.org); got != c.want {
			t.Errorf("Kind(%q, %q) = %q, want %q", c.asn, c.org, got, c.want)
		}
	}
}
