package app

import (
	"net/netip"
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// AnalyzeCustomRules inspects custom rules in order and reports exact
// duplicates and rules shadowed by a broader earlier rule.
func AnalyzeCustomRules(rules []model.CustomRule) []model.CustomRuleIssue {
	var issues []model.CustomRuleIssue
	for j := 0; j < len(rules); j++ {
		rj := normRuleForDiag(rules[j])
		if rj.Type == "" || rj.Payload == "" {
			continue
		}
		for i := 0; i < j; i++ {
			ri := normRuleForDiag(rules[i])
			if ri.Type == "" || ri.Payload == "" {
				continue
			}
			if ri.Type == rj.Type && ri.Payload == rj.Payload && ri.Target == rj.Target {
				issues = append(issues, model.CustomRuleIssue{
					RuleID:     rules[j].ID,
					Index:      j,
					ShadowedBy: i,
					Kind:       model.RuleIssueDuplicate,
					Detail:     i18n.Tf("与第 %d 条规则完全重复", i+1),
				})
				break
			}
			if strictlyCovers(ri, rj) {
				issues = append(issues, model.CustomRuleIssue{
					RuleID:     rules[j].ID,
					Index:      j,
					ShadowedBy: i,
					Kind:       model.RuleIssueShadowed,
					Detail:     i18n.Tf("被第 %d 条规则「%s,%s」覆盖", i+1, rules[i].Type, rules[i].Payload),
				})
				break
			}
		}
	}
	return issues
}

// SortAndDedupeCustomRules removes exact duplicate custom rules (same type and
// payload, keeping the first occurrence) and hoists strictly narrower rules
// ahead of broader rules that would otherwise shadow them.
func SortAndDedupeCustomRules(rules []model.CustomRule) []model.CustomRule {
	if len(rules) <= 1 {
		return slices.Clone(rules)
	}
	// Step 1: drop exact duplicate rules (same normalized type, payload, and
	// target), keeping the first occurrence. Rules with identical matchers but
	// different targets are kept so fallback targets stay intact.
	seen := make(map[string]bool, len(rules))
	out := make([]model.CustomRule, 0, len(rules))
	norm := make([]model.CustomRule, 0, len(rules))
	for _, r := range rules {
		nr := normRuleForDiag(r)
		key := nr.Type + "\x00" + nr.Payload + "\x00" + nr.Target
		if nr.Type != "" && nr.Payload != "" && seen[key] {
			continue
		}
		if nr.Type != "" && nr.Payload != "" {
			seen[key] = true
		}
		out = append(out, r)
		norm = append(norm, nr)
	}

	// Step 2: single-pass O(N²) insertion sort that places each rule right
	// before the earliest already-placed rule that strictly covers it (never
	// ahead of an unrelated overlapping rule).
	n := len(out)
	res := make([]model.CustomRule, 0, n)
	resNorm := make([]model.CustomRule, 0, n)
	for i := 0; i < n; i++ {
		insertAt := len(res)
		for k := 0; k < len(res); k++ {
			if strictlyCovers(resNorm[k], norm[i]) {
				insertAt = k
				break
			}
		}
		res = slices.Insert(res, insertAt, out[i])
		resNorm = slices.Insert(resNorm, insertAt, norm[i])
	}
	return res
}

func normRuleForDiag(r model.CustomRule) model.CustomRule {
	t := strings.ToUpper(strings.TrimSpace(r.Type))
	p := strings.TrimSpace(r.Payload)
	if t == "DOMAIN" || t == "DOMAIN-SUFFIX" || t == "DOMAIN-KEYWORD" {
		p = strings.ToLower(p)
	}
	if t == "IP-CIDR" {
		if pfx, err := netip.ParsePrefix(p); err == nil {
			p = pfx.Masked().String()
		} else if ip, err := netip.ParseAddr(p); err == nil {
			p = netip.PrefixFrom(ip, ip.BitLen()).String()
		}
	}
	return model.CustomRule{
		ID:      r.ID,
		Type:    t,
		Payload: p,
		Target:  strings.TrimSpace(r.Target),
	}
}

// strictlyCovers reports whether broad strictly subsumes narrow (a covers b
// and b does not cover a), forming a strict partial order.
func strictlyCovers(broad, narrow model.CustomRule) bool {
	return ruleCovers(broad, narrow) && !ruleCovers(narrow, broad)
}

// ruleCovers reports whether broad matches every request matched by narrow.
func ruleCovers(broad, narrow model.CustomRule) bool {
	if broad.Type == "" || narrow.Type == "" || broad.Payload == "" || narrow.Payload == "" {
		return false
	}
	if broad.Type == narrow.Type && broad.Payload == narrow.Payload {
		return true
	}
	switch broad.Type {
	case "DOMAIN-SUFFIX":
		switch narrow.Type {
		case "DOMAIN", "DOMAIN-SUFFIX":
			return domainSuffixCovers(broad.Payload, narrow.Payload)
		}
	case "DOMAIN-KEYWORD":
		switch narrow.Type {
		case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
			return strings.Contains(narrow.Payload, broad.Payload)
		}
	case "IP-CIDR":
		if narrow.Type != "IP-CIDR" {
			return false
		}
		bp, err1 := netip.ParsePrefix(broad.Payload)
		np, err2 := netip.ParsePrefix(narrow.Payload)
		if err1 != nil || err2 != nil {
			return false
		}
		bp, np = bp.Masked(), np.Masked()
		return bp.Addr().Is4() == np.Addr().Is4() && bp.Bits() <= np.Bits() && bp.Contains(np.Addr())
	}
	return false
}

func domainSuffixCovers(broad, narrow string) bool {
	return narrow == broad || strings.HasSuffix(narrow, "."+broad)
}

// OptimizeCustomRules deduplicates and sorts custom rules so narrower rules
// precede broader ones, returning the number of duplicate rules removed.
func (s *Service) OptimizeCustomRules() (int, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	next := SortAndDedupeCustomRules(old)
	if slices.Equal(old, next) {
		return 0, nil
	}
	if _, err := s.applyCustomRules(old, next); err != nil {
		return 0, err
	}
	return len(old) - len(next), nil
}
