package profile

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"lanflow/internal/model"
)

func TestComposeBlockQUICAndCustomIPCIDR(t *testing.T) {
	t.Parallel()
	out, err := Compose(Input{
		Subscription: []byte(testSub),
		Advanced:     model.AdvancedSettings{BlockQUIC: true},
		CustomRules: []model.CustomRule{
			{Type: "IP-CIDR", Payload: "198.51.100.0/24", Target: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := decode(t, out.YAML)["rules"].([]any)
	if len(rules) < 3 {
		t.Fatalf("too few rules: %v", rules)
	}
	if rules[0] != "IP-CIDR,198.51.100.0/24,DIRECT,no-resolve" {
		t.Errorf("rules[0] = %v, want IP-CIDR with no-resolve", rules[0])
	}
	if rules[1] != blockProxiedQUICRule {
		t.Errorf("rules[1] = %v, want %s", rules[1], blockProxiedQUICRule)
	}
}

func TestDNSNodeDefaultsAndBootstrap(t *testing.T) {
	t.Parallel()
	t.Run("domain resolver injects default-nameserver and arc", func(t *testing.T) {
		n := dnsNode(model.DNSSettings{
			TakeOver:   true,
			Nameserver: []string{"https://doh.pub/dns-query"},
		}, false)
		b, err := yaml.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		m := decode(t, b)
		if m["cache-algorithm"] != "arc" {
			t.Errorf("cache-algorithm = %v, want arc", m["cache-algorithm"])
		}
		if _, ok := m["default-nameserver"]; !ok {
			t.Errorf("expected default-nameserver to be injected for DoH hostname, got %v", m)
		}
	})

	t.Run("pure IP resolver omits default-nameserver", func(t *testing.T) {
		n := dnsNode(model.DNSSettings{
			TakeOver:   true,
			Nameserver: []string{"223.5.5.5", "https://1.1.1.1/dns-query"},
		}, false)
		b, err := yaml.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		m := decode(t, b)
		if m["cache-algorithm"] != "arc" {
			t.Errorf("cache-algorithm = %v, want arc", m["cache-algorithm"])
		}
		if _, ok := m["default-nameserver"]; ok {
			t.Errorf("did not expect default-nameserver for pure IP resolvers, got %v", m["default-nameserver"])
		}
	})

	t.Run("TUN fallback DNS includes fake-ip-filter and direct-nameserver", func(t *testing.T) {
		out, err := Compose(Input{
			Subscription: []byte(testSub),
			Managed:      Managed{TUN: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		dns, _ := decode(t, out.YAML)["dns"].(map[string]any)
		if dns["cache-algorithm"] != "arc" {
			t.Errorf("cache-algorithm = %v, want arc", dns["cache-algorithm"])
		}
		if _, ok := dns["fake-ip-filter"]; !ok {
			t.Error("expected fake-ip-filter on TUN fallback DNS")
		}
		if _, ok := dns["default-nameserver"]; !ok {
			t.Error("expected default-nameserver on TUN fallback DNS")
		}
		if d, _ := dns["direct-nameserver"].([]any); len(d) != 1 || d[0] != "system" {
			t.Errorf("direct-nameserver = %v, want [system]", dns["direct-nameserver"])
		}
	})
}

func TestFastRuleStringFingerprintParity(t *testing.T) {
	t.Parallel()
	slowFingerprint := func(n *yaml.Node) string {
		var v any
		if err := n.Decode(&v); err != nil {
			return "?" + n.Value
		}
		data, err := json.Marshal(jsonSafe(v))
		if err != nil {
			return "?" + n.Value
		}
		return string(data)
	}
	cases := []*yaml.Node{
		strNode("DOMAIN-SUFFIX,google.com,PROXY"),
		strNode("IP-CIDR,10.0.0.0/8,DIRECT,no-resolve"),
		strNode("MATCH,PROXY"),
		strNode("DOMAIN,a<b>c.com,DIRECT"),
		strNode("DOMAIN,a&b.com,DIRECT"),
		strNode("DOMAIN,a\u2028b.com,DIRECT"),
		strNode("DOMAIN,a\"b.com,DIRECT"),
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "012345"},
		{Kind: yaml.ScalarNode, Tag: "!!int", Value: "012345"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "DOMAIN,ok.com,DIRECT", Style: yaml.LiteralStyle},
	}
	for _, n := range cases {
		got := fingerprint(n)
		want := slowFingerprint(n)
		if got != want {
			t.Errorf("fingerprint(%q/%s) = %q, want %q", n.Value, n.Tag, got, want)
		}
	}
}

func TestManualNodeTFOSmuxValidationAndParse(t *testing.T) {
	t.Parallel()
	// VLESS with Flow rejects Smux.
	_, err := ValidateManualNode(model.ManualNode{
		Name:   "vless-flow",
		Type:   model.ProxyTypeVLESS,
		Server: "example.com",
		Port:   443,
		UUID:   "12345678-1234-1234-1234-1234567890ab",
		Flow:   "xtls-rprx-vision",
		Smux:   true,
	})
	if err == nil {
		t.Fatal("expected error for VLESS with Flow and Smux")
	}

	// Hysteria2 clears Smux silently.
	hy2, err := ValidateManualNode(model.ManualNode{
		Name:     "hy2",
		Type:     model.ProxyTypeHysteria2,
		Server:   "example.com",
		Port:     443,
		Password: "pw",
		Smux:     true,
		TFO:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if hy2.Smux {
		t.Error("expected Hysteria2 Smux to be cleared")
	}
	node, err := BuildManualProxyNode(hy2)
	if err != nil {
		t.Fatal(err)
	}
	if mapGet(node, "tfo") != nil {
		t.Error("expected Hysteria2 to omit tfo")
	}

	// Shadowsocks emits tfo and smux.
	ss, err := BuildManualProxyNode(model.ManualNode{
		Name:     "ss1",
		Type:     model.ProxyTypeSS,
		Server:   "example.com",
		Port:     8388,
		Cipher:   "aes-256-gcm",
		Password: "pw",
		TFO:      true,
		Smux:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := yaml.Marshal(ss)
	m := decode(t, b)
	if m["tfo"] != true {
		t.Errorf("ss tfo = %v, want true", m["tfo"])
	}
	if sm, _ := m["smux"].(map[string]any); sm["enabled"] != true {
		t.Errorf("ss smux = %v, want enabled: true", m["smux"])
	}

	// YAML parsing picks up tfo/fast-open and smux.enabled.
	parsed, err := ParseManualNodeClipboard(`name: s
type: ss
server: 1.2.3.4
port: 8388
cipher: aes-256-gcm
password: pw
fast-open: true
smux:
  enabled: true
`)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.TFO || !parsed.Smux {
		t.Errorf("parsed YAML TFO=%v Smux=%v, want true/true", parsed.TFO, parsed.Smux)
	}

	// URI parsing picks up tfo and smux query params.
	parsedURI, err := ParseManualNodeClipboard("vless://12345678-1234-1234-1234-1234567890ab@example.com:443?tfo=1&smux=true#v")
	if err != nil {
		t.Fatal(err)
	}
	if !parsedURI.TFO || !parsedURI.Smux {
		t.Errorf("parsed URI TFO=%v Smux=%v, want true/true", parsedURI.TFO, parsedURI.Smux)
	}
}

func TestComposeMihomoValidationWithTrafficShaping(t *testing.T) {
	bin := filepath.Join("..", "..", "bin", "mihomo.exe")
	geo := filepath.Join("..", "..", "bin", "geo")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("bin/mihomo.exe not present")
	}
	if _, err := os.Stat(geo); err != nil {
		t.Skip("bin/geo not present")
	}
	out, err := Compose(Input{
		Subscription: []byte(testSub),
		Advanced: model.AdvancedSettings{
			TCPConcurrent: true,
			UnifiedDelay:  true,
			BlockQUIC:     true,
		},
		DNS: model.DNSSettings{
			TakeOver:     true,
			EnhancedMode: "fake-ip",
			Nameserver:   []string{"https://doh.pub/dns-query"},
			FakeIPFilter: DefaultFakeIPFilter,
		},
		Sniffer: model.SnifferSettings{
			TakeOver:   true,
			Enable:     true,
			HTTP:       true,
			TLS:        true,
			QUIC:       true,
			SkipDomain: DefaultSnifferSkipDomains,
		},
		CustomRules: []model.CustomRule{
			{Type: "IP-CIDR", Payload: "10.0.0.0/8", Target: "DIRECT"},
		},
		ManualNodes: []model.ManualNode{
			{
				Name:     "ss-tuned",
				Type:     model.ProxyTypeSS,
				Server:   "198.51.100.1",
				Port:     8388,
				Cipher:   "aes-256-gcm",
				Password: "pw",
				TFO:      true,
				Smux:     true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	cfg := filepath.Join(tmp, "config.yaml")
	if err := os.WriteFile(cfg, out.YAML, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-d", geo, "-t", "-f", cfg)
	if res, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mihomo -t failed: %v\n%s\nconfig:\n%s", err, res, out.YAML)
	}
}
