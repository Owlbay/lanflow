package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"lanflow/internal/app"
	"lanflow/internal/app/remote"
	"lanflow/internal/ctl"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Composite tools: the sequences agents need most, done in one call with
// the standard flow (look → preview → apply → verify).

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func compositeTools() []tool {
	return []tool{
		{Tool: Tool{Name: "route_domain", Title: "Route a domain through a node or group",
			Description: "Make a domain go through a proxy node, a proxy group, DIRECT or REJECT: tests which rule it hits now, adds a custom rule placed first (or updates, in its place, the one in effect for the same domain), previews the rule list diff, applies it unless dry_run, then verifies with a rule test and a delay test of the exit node. [write: the first write asks the user in Lanflow; revert with undo]",
			InputSchema: obj(map[string]any{
				"domain":    str("Domain (or URL) to route, e.g. openai.com"),
				"target":    str("Name of a proxy node or proxy group (see proxies), or DIRECT / REJECT"),
				"rule_type": str("DOMAIN-SUFFIX (default: the domain and its subdomains), DOMAIN (exactly this name) or DOMAIN-KEYWORD"),
				"dry_run":   boolean("Only show what would change"),
			}, "domain", "target")},
			composite: routeDomain},
		{Tool: Tool{Name: "diagnose_site", Title: "Diagnose why a website does not load",
			Description: "Explain why a website may not load through Lanflow: core state, which rule and proxy the host takes, DNS answer, delay test of the exit node, with findings in plain words. Read-only except for the delay test.",
			InputSchema: obj(map[string]any{"host": str("Domain, host:port or URL of the site")}, "host"),
			Annotations: map[string]any{"readOnlyHint": true}},
			composite: func(_ context.Context, c *remote.Client, a map[string]json.RawMessage) (any, error) {
				host := argStr(a, "host")
				if host == "" {
					return nil, errors.New("host is required")
				}
				return ctl.DiagnoseSite(c, host)
			}},
		{Tool: Tool{Name: "diagnose", Title: "Overall diagnosis",
			Description: "Snapshot of Lanflow's state with findings: core, system proxy/TUN, mode, subscription, network, DNS in force, site connectivity, DNS/IPv6 leak check, recent warnings. With run=true the site and leak tests run first (takes a few seconds).",
			InputSchema: obj(map[string]any{"run": boolean("Run the site connectivity and leak tests first")}),
			Annotations: map[string]any{"readOnlyHint": true}},
			composite: func(_ context.Context, c *remote.Client, a map[string]json.RawMessage) (any, error) {
				return ctl.Diagnose(c, argBool(a, "run"))
			}},
		{Tool: Tool{Name: "switch_node", Title: "Switch node and test its delay",
			Description: "Select a node in a proxy group and measure it. Without node, tests every member of the group and picks the fastest. Returns the previous and new selection, the delay and the fastest members. [write: the first write asks the user in Lanflow; revert with undo]",
			InputSchema: obj(map[string]any{
				"group": str("Proxy group to change (a select group, see proxies); default: the main group"),
				"node":  str("Member to select; empty = the fastest after a delay test"),
			})},
			composite: switchNode},
		searchTool(), // search.go
	}
}

func argStr(a map[string]json.RawMessage, k string) string {
	var s string
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &s)
	}
	return strings.TrimSpace(s)
}

func argBool(a map[string]json.RawMessage, k string) bool {
	var b bool
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &b)
	}
	return b
}

// RouteResult is the result of route_domain.
type RouteResult struct {
	Before   model.RuleMatch  `json:"before"`
	Rule     model.CustomRule `json:"rule"`
	Diff     []string         `json:"diff"`
	Applied  bool             `json:"applied"`
	After    *model.RuleMatch `json:"after,omitempty"`
	Verified bool             `json:"verified"` // the domain now hits the new rule and goes to target
	Exit     string           `json:"exit,omitempty"`
	Delay    *int             `json:"delay,omitempty"` // exit node delay, ms; -1 failed
	Notes    []string         `json:"notes,omitempty"`
}

func routeDomain(ctx context.Context, c *remote.Client, a map[string]json.RawMessage) (any, error) {
	domain := ctl.CleanHost(argStr(a, "domain"))
	target := argStr(a, "target")
	if domain == "" || target == "" {
		return nil, errors.New("domain and target are required")
	}
	typ := strings.ToUpper(argStr(a, "rule_type"))
	if typ == "" {
		typ = "DOMAIN-SUFFIX"
	}
	if typ != "DOMAIN-SUFFIX" && typ != "DOMAIN" && typ != "DOMAIN-KEYWORD" {
		return nil, fmt.Errorf("rule_type must be DOMAIN-SUFFIX, DOMAIN or DOMAIN-KEYWORD")
	}
	useServiceLanguage(ctx, c)
	// The rule as saving it stores it; the domain is tested in that form too
	// (*.example.com is no host).
	rule, err := app.NormalizeCustomRule(model.CustomRule{Type: typ, Payload: domain, Target: target})
	if err != nil {
		return nil, err
	}
	domain = rule.Payload
	// 1. The target must exist.
	// Reads go through ctl.ReadContext: the client's LastError may be the
	// error of an earlier tool call of this session.
	var px model.ProxySnapshot
	if err := ctl.ReadContext(ctx, c, "Proxies", &px); err != nil {
		return nil, err
	}
	up := strings.ToUpper(target)
	if up == "DIRECT" || up == "REJECT" {
		target = up
	} else if _, ok := px.Proxies[target]; !ok {
		return nil, fmt.Errorf("no node or group named %q; call proxies to see the names", target)
	}
	rule.Target = target
	// 2. Where it goes now.
	before, err := c.TestRule(domain)
	if err != nil {
		return nil, err
	}
	res := RouteResult{Before: before}
	// 3. The rule: update the custom rule in effect for the same domain where
	// it is rather than stacking a second one. One that never matched stays as
	// it is and the new rule goes first: in the old one's place an earlier rule
	// could take the domain, and adding is one write, undone at once.
	var cur []model.CustomRule
	if err := ctl.ReadContext(ctx, c, "CustomRules", &cur); err != nil {
		return nil, err
	}
	i, live := findDomainRule(cur, rule)
	switch {
	case i >= 0 && live:
		r := cur[i]
		if r.Target == target {
			res.Notes = append(res.Notes, "an identical custom rule already exists; nothing to change")
			res.Rule, res.Verified = r, before.CustomID == r.ID && before.Policy == target
			res.After = &before
			return res, nil
		}
		rule.ID = r.ID
		res.Notes = append(res.Notes, fmt.Sprintf("updating the existing custom rule (was → %s)", r.Target))
		res.Diff = updateDiff(cur, i, rule)
	default:
		if i >= 0 {
			r := cur[i]
			res.Notes = append(res.Notes, fmt.Sprintf("the existing custom rule %s,%s → %s (id %s) never matches as written; it is left as it is and can be deleted", r.Type, r.Payload, r.Target, r.ID))
		}
		res.Diff = ctl.DiffText(ctl.RulesDiff(cur, rule))
	}
	res.Rule = rule
	if argBool(a, "dry_run") {
		return res, nil
	}
	// 4. Apply.
	saved, err := c.SaveCustomRule(rule)
	if err != nil {
		return nil, err
	}
	res.Rule, res.Applied = saved, true
	// 5. Verify: the rule test, then the exit.
	after, err := c.TestRule(domain)
	if err != nil {
		res.Notes = append(res.Notes, "rule test after applying failed: "+err.Error())
		return res, nil
	}
	res.After = &after
	inChain := after.Policy == target
	for _, h := range after.Chain {
		inChain = inChain || h == target
	}
	res.Verified = after.CustomID == saved.ID && inChain
	if !res.Verified {
		res.Notes = append(res.Notes, "the domain does not hit the new rule yet: an earlier rule (or the core reload) may take precedence")
	}
	if n := len(after.Chain); n > 0 {
		res.Exit = after.Chain[n-1]
	} else {
		res.Exit = target
	}
	if res.Exit != "DIRECT" && res.Exit != "REJECT" {
		if err := c.TestProxyDelay(res.Exit); err != nil {
			res.Notes = append(res.Notes, "delay test failed: "+err.Error())
		} else {
			d := -1
			var after model.ProxySnapshot
			if err := ctl.ReadContext(ctx, c, "Proxies", &after); err == nil {
				d = after.Proxies[res.Exit].Delay
			}
			res.Delay = &d
			if d < 0 {
				res.Notes = append(res.Notes, fmt.Sprintf("the exit node %q did not answer the delay test: the site may not load; consider another node", res.Exit))
			}
		}
	}
	res.Notes = append(res.Notes, "call undo to revert this rule")
	return res, nil
}

// useServiceLanguage makes this process say what it checks itself
// (app.NormalizeCustomRule) in the language set in Lanflow, as the service
// does. It is read for each call: the user may change it during a session.
// When it cannot be read the language stays as it is.
func useServiceLanguage(ctx context.Context, c *remote.Client) {
	var set struct{ Language string }
	if err := ctl.ReadContext(ctx, c, "Settings", &set); err == nil {
		i18n.SetLang(set.Language)
	}
}

// updateDiff is the custom rule list with the rule at i replaced by r in its
// place, as ctl.DiffText renders it.
func updateDiff(cur []model.CustomRule, i int, r model.CustomRule) []string {
	text := func(r model.CustomRule) string { return r.Type + "," + r.Payload + "," + r.Target }
	out := make([]string, 0, len(cur)+1)
	for j, c := range cur {
		if j == i {
			out = append(out, "- "+text(c), "+ "+text(r))
		} else {
			out = append(out, "  "+text(c))
		}
	}
	return out
}

// findDomainRule finds the custom rule for the same domain as rule (as
// app.NormalizeCustomRule returns it), however it is written, -1 for none.
// live is false when the core never matches it in that spelling
// (*.example.com, saved by an earlier version); the first live one is
// preferred, being the one in effect.
func findDomainRule(cur []model.CustomRule, rule model.CustomRule) (at int, live bool) {
	at = -1
	for i, r := range cur {
		if r.Type != rule.Type {
			continue
		}
		if app.CoreRulePayload(r) == rule.Payload {
			return i, true
		}
		if at < 0 {
			if n, err := app.NormalizeCustomRule(r); err == nil && n.Payload == rule.Payload {
				at = i
			}
		}
	}
	return at, false
}

// SwitchResult is the result of switch_node.
type SwitchResult struct {
	Group    string           `json:"group"`
	Previous string           `json:"previous"`
	Selected string           `json:"selected"`
	Delay    int              `json:"delay"` // ms; -1 failed
	Fastest  []ctl.MemberView `json:"fastest,omitempty"`
}

func switchNode(ctx context.Context, c *remote.Client, a map[string]json.RawMessage) (any, error) {
	var px model.ProxySnapshot
	if err := ctl.ReadContext(ctx, c, "Proxies", &px); err != nil {
		return nil, err
	}
	group := argStr(a, "group")
	if group == "" {
		group = px.MainGroup
	}
	var g *model.ProxyGroup
	for i := range px.Groups {
		if px.Groups[i].Name == group {
			g = &px.Groups[i]
		}
	}
	if g == nil {
		return nil, fmt.Errorf("no proxy group named %q", group)
	}
	if g.Type != model.GroupSelect {
		return nil, fmt.Errorf("%q is a %s group: only select groups can be switched", group, g.Type)
	}
	res := SwitchResult{Group: group, Previous: g.Now}
	node := argStr(a, "node")
	if node == "" {
		if err := c.TestGroupDelay(group); err != nil {
			return nil, err
		}
		if err := ctl.ReadContext(ctx, c, "Proxies", &px); err != nil {
			return nil, err
		}
		var ms []ctl.MemberView
		for _, m := range g.All {
			p := px.Proxies[m]
			if p.Delay > 0 {
				ms = append(ms, ctl.MemberView{Name: m, Type: p.Type, Delay: p.Delay})
			}
		}
		if len(ms) == 0 {
			return nil, fmt.Errorf("no member of %q answered the delay test", group)
		}
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].Delay < ms[j].Delay })
		node = ms[0].Name
		if len(ms) > 5 {
			ms = ms[:5]
		}
		res.Fastest = ms
	} else {
		found := false
		for _, m := range g.All {
			found = found || m == node
		}
		if !found {
			return nil, fmt.Errorf("%q is not a member of %q", node, group)
		}
	}
	if err := c.SelectProxy(group, node); err != nil {
		return nil, err
	}
	res.Selected = node
	// -1 unless the node answered and its delay could be read.
	res.Delay = -1
	if err := c.TestProxyDelay(node); err == nil {
		var after model.ProxySnapshot
		if err := ctl.ReadContext(ctx, c, "Proxies", &after); err == nil {
			res.Delay = after.Proxies[node].Delay
		}
	}
	return res, nil
}
