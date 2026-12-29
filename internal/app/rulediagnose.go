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

	// Step 2: hoist strictly narrower rules ahead of broader rules using a
	// bounded partial-order pass so cycles can never occur.
	maxPasses := len(out) * len(out)
	for pass := 0; pass < maxPasses; pass++ {
		moved := false
		for j := 1; j < len(out); j++ {
			for i := 0; i < j; i++ {
				if !strictlyCovers(norm[i], norm[j]) {
					continue
				}
				// Do not jump ahead of any rule in [i, j) that j itself covers.
				blocked := false
				for k := i; k < j; k++ {
					if ruleCovers(norm[j], norm[k]) {
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
				r := out[j]
				nr := norm[j]
				copy(out[i+1:j+1], out[i:j])
				copy(norm[i+1:j+1], norm[i:j])
				out[i] = r
				norm[i] = nr
				moved = true
				break
			}
			if moved {
				break
			}
		}
		if !moved {
			break
		}
	}
	return out
}

func normRuleForDiag(r model.CustomRule) model.CustomRule {
	t := strings.ToUpper(strings.TrimSpace(r.Type))
	p := strings.TrimSpace(r.Payload)
	if t == "DOMAIN" || t == "DOMAIN-SUFFIX" || t == "DOMAIN-KEYWORD" {
		p = strings.ToLower(p)
	}
	if t == "DOMAIN" || t == "DOMAIN-SUFFIX" {
		p = strings.TrimSuffix(p, ".")
	}
	if t == "DOMAIN-SUFFIX" {
		p = strings.TrimLeft(p, ".")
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
