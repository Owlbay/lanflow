package model

// RuleTypeLabel is a rule type as Mihomo's config spells it (DomainSuffix →
// DOMAIN-SUFFIX, IPCIDR → IP-CIDR), not as the core reports it. A spelling it
// does not know comes back unchanged. It is for display and search only,
// never for what goes to the core or a file.
func RuleTypeLabel(rule string) string {
	if label, ok := ruleTypeLabels[rule]; ok {
		return label
	}
	return rule
}

// ruleTypeLabels maps the core's rule type names to config spellings.
var ruleTypeLabels = map[string]string{
	"Domain": "DOMAIN", "DomainSuffix": "DOMAIN-SUFFIX", "DomainKeyword": "DOMAIN-KEYWORD",
	"DomainRegex": "DOMAIN-REGEX", "DomainWildcard": "DOMAIN-WILDCARD",
	"GeoSite": "GEOSITE", "GeoIP": "GEOIP", "SrcGeoIP": "SRC-GEOIP", "IPASN": "IP-ASN", "SrcIPASN": "SRC-IP-ASN",
	"IPCIDR": "IP-CIDR", "IPCIDR6": "IP-CIDR6", "SrcIPCIDR": "SRC-IP-CIDR",
	"IPSuffix": "IP-SUFFIX", "SrcIPSuffix": "SRC-IP-SUFFIX",
	"SrcPort": "SRC-PORT", "DstPort": "DST-PORT",
	"InPort": "IN-PORT", "InName": "IN-NAME", "InType": "IN-TYPE", "InUser": "IN-USER",
	"ProcessName": "PROCESS-NAME", "ProcessPath": "PROCESS-PATH",
	"ProcessNameRegex": "PROCESS-NAME-REGEX", "ProcessPathRegex": "PROCESS-PATH-REGEX",
	"ProcessNameWildcard": "PROCESS-NAME-WILDCARD", "ProcessPathWildcard": "PROCESS-PATH-WILDCARD",
	"RematchName": "REMATCH-NAME",
	"RuleSet":     "RULE-SET", "Match": "MATCH", "Network": "NETWORK", "Uid": "UID", "SubRules": "SUB-RULE",
}
