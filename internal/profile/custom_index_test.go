package profile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"lanflow/internal/model"
)

const customIndexSub = `proxies:
  - {name: n1, type: socks5, server: 127.0.0.1, port: 1}
proxy-groups:
  - {name: sel, type: select, proxies: [n1, DIRECT]}
rules:
  - DOMAIN-SUFFIX,example.org,sel
  - MATCH,sel
`

// ruleLines returns the final rules as the core reads them.
func ruleLines(t *testing.T, y []byte) []string {
	t.Helper()
	var doc struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(y, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Rules
}

func customLine(r model.CustomRule) string { return r.Type + "," + r.Payload + "," + r.Target }

// TestCustomIndex: whatever the other layers put in front of the custom
// rules, move or drop, Output.CustomIndex says where each one is.
func TestCustomIndex(t *testing.T) {
	t.Parallel()
	a := model.CustomRule{ID: "a", Type: "DOMAIN-SUFFIX", Payload: "OpenAI.com", Target: "sel"}
	corp := model.CustomRule{ID: "corp", Type: "DOMAIN-SUFFIX", Payload: "corp.example", Target: "DIRECT"}
	foo := model.CustomRule{ID: "foo", Type: "PROCESS-NAME", Payload: "Foo", Target: "DIRECT"}
	z := model.CustomRule{ID: "z", Type: "DOMAIN", Payload: "z.com", Target: "sel"}
	z2 := z
	z2.ID, z2.Target = "z2", "DIRECT" // the same content, another target
	corp2 := corp
	corp2.ID = "corp2"

	atrust := Coexist{Processes: []string{"aTrustAgent"}, CorpDomains: []string{"other.corp", "corp.example"}, ExcludeCIDRs: []string{"10.0.0.0/8"}}
	ts := fullTailscale
	excluded := model.AdvancedSettings{TUNExcludeProcess: []string{"Foo", "Bar"}}
	rules := []model.CustomRule{a, corp, foo, z, z2}

	cases := []struct {
		name  string
		rules []model.CustomRule
		in    func(*Input)
		first int   // where the first custom rule is; 0 only when nothing is in front
		want  []int // nil = check the lines only
	}{
		{name: "none in front", rules: rules, in: func(*Input) {}, want: []int{0, 1, 2, 3, 4}},
		{name: "tailscale", rules: rules, in: func(in *Input) { in.Tailscale = ts }, first: 1},
		{name: "atrust", rules: rules, in: func(in *Input) { in.Coexist = atrust }, first: 4},
		{name: "excluded processes", rules: rules, in: func(in *Input) { in.Advanced = excluded }, first: 2},
		{name: "all three", rules: rules, in: func(in *Input) { in.Tailscale, in.Coexist, in.Advanced = ts, atrust, excluded }, first: 6},
		{name: "dropped as duplicates", rules: []model.CustomRule{corp, foo, corp2, z},
			in: func(in *Input) {
				in.Coexist = Coexist{Processes: []string{"aTrustAgent"}, CorpDomains: []string{"corp.example"}}
				in.Advanced = excluded
			},
			// 0 aTrustAgent, 1 corp.example, 2 Foo, 3 Bar, 4 z.com
			want: []int{1, 2, -1, 4}},
		// Nothing dropped them: each has a line of its own.
		{name: "identical", rules: []model.CustomRule{corp, corp2, z}, in: func(*Input) {}, want: []int{0, 1, 2}},
		{name: "ipv6 off", rules: rules, in: func(in *Input) { in.Managed.IPv6 = false }, want: []int{0, 1, 2, 3, 4}},
		// The rules are an alias whose anchor an override removed: they are
		// written out as a copy, made after the custom rules were added.
		{name: "aliased rules", rules: rules, in: func(in *Input) {
			in.Subscription = []byte(strings.Replace(customIndexSub, "rules:\n", "base: &r\n", 1) + "rules: *r\n")
			in.GlobalOverride = "base!: []\n"
		}, want: []int{0, 1, 2, 3, 4}},
	}
	for _, tc := range cases {
		for _, skip := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/skip=%v", tc.name, skip), func(t *testing.T) {
				in := Input{Subscription: []byte(customIndexSub), CustomRules: tc.rules,
					Managed: Managed{MixedPort: 7890, TUN: true, IPv6: true}, SkipLines: skip}
				tc.in(&in)
				out, err := Compose(in)
				if err != nil {
					t.Fatal(err)
				}
				lines := ruleLines(t, out.YAML)
				if len(out.CustomIndex) != len(tc.rules) {
					t.Fatalf("CustomIndex = %v for %d rules\n%s", out.CustomIndex, len(tc.rules), strings.Join(lines, "\n"))
				}
				if tc.want != nil && !slices.Equal(out.CustomIndex, tc.want) {
					t.Fatalf("CustomIndex = %v, want %v\n%s", out.CustomIndex, tc.want, strings.Join(lines, "\n"))
				}
				seen := map[int]bool{}
				for i, idx := range out.CustomIndex {
					if idx < 0 {
						if tc.want == nil {
							t.Errorf("rule %s has no line", tc.rules[i].ID)
						}
						continue
					}
					if seen[idx] {
						t.Errorf("line %d stands for two custom rules", idx)
					}
					seen[idx] = true
					if lines[idx] != customLine(tc.rules[i]) {
						t.Errorf("rule %s: line %d is %q", tc.rules[i].ID, idx, lines[idx])
					}
				}
				if out.CustomIndex[0] < tc.first {
					t.Errorf("first custom rule at %d, want at least %d in front:\n%s", out.CustomIndex[0], tc.first, strings.Join(lines, "\n"))
				}
			})
		}
	}
}

// TestCustomIndexCapture: the decryption rules, in front of everything but
// the VPN's processes, move the custom rules too.
func TestCustomIndexCapture(t *testing.T) {
	t.Parallel()
	in := captureInput()
	in.CustomRules = append(in.CustomRules, model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "corp.example", Target: "DIRECT"})
	out, err := Compose(in)
	if err != nil {
		t.Fatal(err)
	}
	lines := ruleLines(t, out.YAML)
	if len(out.CustomIndex) != 2 || out.CustomIndex[0] < 5 || out.CustomIndex[1] < 4 {
		t.Fatalf("CustomIndex = %v\n%s", out.CustomIndex, strings.Join(lines, "\n"))
	}
	for i, idx := range out.CustomIndex {
		if lines[idx] != customLine(in.CustomRules[i]) {
			t.Errorf("custom rule %d: line %d is %q", i, idx, lines[idx])
		}
	}
}
