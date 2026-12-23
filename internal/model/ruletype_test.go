package model

import "testing"

func TestRuleTypeLabel(t *testing.T) {
	for in, want := range map[string]string{
		"DomainSuffix": "DOMAIN-SUFFIX", "IPCIDR": "IP-CIDR", "RuleSet": "RULE-SET",
		"DOMAIN-SUFFIX": "DOMAIN-SUFFIX", "Unknown": "Unknown", "": "",
	} {
		if got := RuleTypeLabel(in); got != want {
			t.Errorf("RuleTypeLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
