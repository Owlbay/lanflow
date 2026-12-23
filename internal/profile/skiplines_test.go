package profile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"lanflow/internal/model"
)

// The core runs what Compose writes with SkipLines; the runtime view and
// most tests of this package compose without it. Both must be the same
// config: the layers tell their own items from the subscription's by the
// attribution that the runtime view shows, and once lost it with SkipLines,
// which removed the whole decryption layer from the config the core ran.
func TestSkipLinesSameConfig(t *testing.T) {
	t.Parallel()
	const js = "function main(config) { config.rules.unshift('DOMAIN,js.example,LANFLOW-MITM-abcd', 'DOMAIN,js.example,DIRECT'); return config }"
	chains := []model.ProxyChain{{ID: "c1", Name: "中转", Hops: []string{"n1", "chained"}, Enabled: true}}
	script := []Layer{{Name: "脚本", Type: model.OverrideJS, Text: js}}
	for _, tc := range []struct {
		name   string
		script bool
		in     func(*Input)
	}{
		{"capture", false, func(*Input) {}},
		{"capture off", false, func(in *Input) { in.Capture = Capture{} }},
		{"capture and aTrust", false, func(in *Input) {
			in.Coexist = Coexist{Processes: []string{"aTrustAgent"}, CorpDomains: []string{"corp.example"}, ExcludeCIDRs: []string{"10.0.0.0/8"}}
		}},
		{"capture and Tailscale", false, func(in *Input) { in.Tailscale = fullTailscale }},
		{"capture and excluded processes", false, func(in *Input) { in.Advanced.TUNExcludeProcess = []string{"Foo"} }},
		{"capture and intranet", false, func(in *Input) {
			in.Capture.AllowPrivate = []string{"api.example.com"}
			in.Capture.Private = []string{"10.0.0.0/8", "+.corp"}
		}},
		{"chains", false, func(in *Input) { in.Capture, in.ProxyChains = Capture{}, chains }},
		{"capture and chains", false, func(in *Input) { in.ProxyChains = chains }},
		{"script", true, func(in *Input) { in.Overrides = script }},
		{"override entry", false, func(in *Input) {
			in.Overrides = []Layer{{Name: "条目", Text: "+rules:\n  - DOMAIN,o.example,LANFLOW-MITM-abcd\n"}}
		}},
		{"everything", true, func(in *Input) {
			in.Managed.TUN = true
			in.Coexist = Coexist{Processes: []string{"aTrustAgent"}, CorpDomains: []string{"corp.example"}}
			in.Tailscale, in.ProxyChains = fullTailscale, chains
			in.DNS.TakeOver, in.Sniffer.TakeOver = true, true
			in.Overrides = script
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := func(skip bool) (Output, map[string]string) {
				in := captureInput()
				tc.in(&in)
				in.SkipLines = skip
				out, err := compose(in)
				if err != nil {
					t.Fatal(err)
				}
				return out, sections(t, out.YAML)
			}
			shown, want := run(false)
			ran, got := run(true)
			for k := range want {
				if got[k] != want[k] {
					t.Errorf("%s:\n run   %s\n shown %s", k, got[k], want[k])
				}
			}
			for k := range got {
				if _, ok := want[k]; !ok {
					t.Errorf("%s only in the config that runs", k)
				}
			}
			if !slices.Equal(ran.Groups, shown.Groups) || !slices.Equal(ran.CustomIndex, shown.CustomIndex) {
				t.Errorf("groups %v, custom rules at %v; shown %v, %v", ran.Groups, ran.CustomIndex, shown.Groups, shown.CustomIndex)
			}
			// Which layer a line comes from is not worked out after a script
			// with SkipLines, for its cost: the warnings name another one.
			a, b := ran.Warnings, shown.Warnings
			if tc.script {
				a, b = withoutLayer(a), withoutLayer(b)
			}
			if !slices.Equal(a, b) {
				t.Errorf("warnings:\n run   %s\n shown %s", strings.Join(a, "\n       "), strings.Join(b, "\n       "))
			}
			if len(ran.Lines) != 0 {
				t.Errorf("%d lines with SkipLines", len(ran.Lines))
			}
			checkWithCore(t, ran.YAML)
		})
	}
}

// sections is the content of each top-level key. Mappings keep their order,
// which the core minds (nameserver-policy: the first match wins).
func sections(t *testing.T, y []byte) map[string]string {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(y, &doc); err != nil {
		t.Fatal(err)
	}
	var text func(*yaml.Node) string
	text = func(n *yaml.Node) string {
		n = deref(n)
		if n.Kind == yaml.ScalarNode {
			return n.ShortTag() + " " + n.Value
		}
		var l []string
		for _, x := range n.Content {
			l = append(l, text(x))
		}
		return fmt.Sprintf("%s[%s]", n.ShortTag(), strings.Join(l, "; "))
	}
	out := map[string]string{}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		out[root.Content[i].Value] = text(root.Content[i+1])
	}
	return out
}

// The user names the override entries: one called like a layer of Lanflow's
// is still the user's, and the config is the same under any other name.
func TestOverrideNamedLikeLayer(t *testing.T) {
	t.Parallel()
	entries := map[string]Layer{
		"rules":   {Text: "rules:\n  - DOMAIN,o.example,LANFLOW-MITM-abcd\n  - PROCESS-NAME,Foo,sel\n  - MATCH,sel\n"},
		"prepend": {Text: "+rules:\n  - PROCESS-NAME,Foo,sel\n"},
		"first":   {Text: "+rules:\n  - PROCESS-NAME,Foo,sel\n"},
		"groups":  {Text: "proxy-groups+:\n  - {name: LANFLOW-MITM-x, type: select, proxies: [n1]}\n  - {name: own, type: select, proxies: [LANFLOW-MITM-abcd, n1]}\n"},
		"script":  {Type: model.OverrideJS, Text: "function main(config) { config.rules.unshift('PROCESS-NAME,Foo,sel', 'DOMAIN,js.example,LANFLOW-MITM-abcd'); return config }"},
	}
	for kind, l := range entries {
		for _, name := range []string{layerCapture, layerCoexist, layerChains, layerCustom, layerLanflow} {
			for _, capture := range []bool{true, false} {
				for _, skip := range []bool{true, false} {
					t.Run(fmt.Sprintf("%s/%s/capture=%v/skip=%v", kind, name, capture, skip), func(t *testing.T) {
						t.Parallel()
						run := func(name string) map[string]string {
							in := captureInput()
							in.SkipLines = skip
							in.ProxyChains = []model.ProxyChain{{ID: "c1", Name: "中转", Hops: []string{"n1", "chained"}, Enabled: true}}
							if !capture {
								in.Capture = Capture{}
							}
							if kind == "first" { // nothing of Lanflow's in front of the entry's rule
								in.CustomRules, in.Coexist, in.Managed.IPv6 = nil, Coexist{}, true
							}
							l := l
							l.Name = name
							in.Overrides = []Layer{l}
							out, err := compose(in)
							if err != nil {
								t.Fatal(err)
							}
							return sections(t, out.YAML)
						}
						got, want := run(name), run("我的覆写")
						for k := range want {
							if got[k] != want[k] {
								t.Errorf("%s:\n got  %s\n want %s", k, got[k], want[k])
							}
						}
					})
				}
			}
		}
	}
}

func withoutLayer(warns []string) []string {
	out := make([]string, len(warns))
	for i, w := range warns {
		out[i] = w
		if _, s, ok := strings.Cut(w, "："); ok {
			out[i] = s
		}
	}
	return out
}

// What runs while decryption is on, spelled out: the outbounds, the return
// listener, the rule sets and the rules that use them.
func TestSkipLinesKeepsCapture(t *testing.T) {
	t.Parallel()
	in := captureInput()
	in.SkipLines = true
	out, err := compose(in)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Proxies   []struct{ Name string }
		Listeners []struct{ Name string }
		Sets      map[string]any `yaml:"rule-providers"`
		Rules     []string
	}
	if err := yaml.Unmarshal(out.YAML, &doc); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"LANFLOW-MITM-abcd", "LANFLOW-MITM-abcd-A0"} {
		if !slices.ContainsFunc(doc.Proxies, func(p struct{ Name string }) bool { return p.Name == n }) {
			t.Errorf("no outbound %s", n)
		}
		if !slices.ContainsFunc(doc.Rules, func(r string) bool { return strings.HasPrefix(r, "AND,") && strings.HasSuffix(r, ","+n) }) {
			t.Errorf("no rule to %s", n)
		}
	}
	if !slices.ContainsFunc(doc.Listeners, func(l struct{ Name string }) bool { return l.Name == CaptureUpListener }) {
		t.Error("no return listener")
	}
	for _, n := range []string{captureSelSet, captureAppSet + "0", captureBypassSet} {
		if doc.Sets[n] == nil {
			t.Errorf("no rule set %s", n)
		}
	}
	for _, w := range out.Warnings {
		if strings.Contains(w, "AND,((") {
			t.Errorf("removed its own: %s", w)
		}
	}
}
