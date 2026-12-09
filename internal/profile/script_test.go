package profile

import (
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
)

// scriptInput composes the test subscription with script as one JavaScript
// override layer, plus the given layers in list order.
func scriptInput(layers ...Layer) Input {
	return Input{
		Subscription: []byte(testSub),
		SubName:      "我的机场",
		Overrides:    layers,
		Managed:      Managed{MixedPort: 7890, Mode: model.ModeRule, LogLevel: "info", IPv6: true},
	}
}

// lineSource returns the layer of the first runtime line with prefix.
func lineSource(t *testing.T, lines []model.RuntimeLine, prefix string) string {
	t.Helper()
	for _, l := range lines {
		if strings.HasPrefix(l.Text, prefix) {
			return l.Source
		}
	}
	t.Fatalf("no line %q in %+v", prefix, lines)
	return ""
}

func TestComposeScriptOverride(t *testing.T) {
	script := `
function main(config, profileName) {
  config["unified-delay"] = true;
  config["script-saw"] = profileName;
  config.rules.push("DOMAIN-SUFFIX,example.com,DIRECT");
  return config;
}`
	out, err := Compose(scriptInput(Layer{Name: "脚本", Type: model.OverrideJS, Text: script}))
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	m := decode(t, out.YAML)
	if m["unified-delay"] != true || m["script-saw"] != "我的机场" {
		t.Fatalf("script result = %v", m)
	}
	rules, _ := m["rules"].([]any)
	if len(rules) == 0 || rules[len(rules)-1] != "DOMAIN-SUFFIX,example.com,DIRECT" {
		t.Fatalf("rules = %v", rules)
	}
	// Lanflow's own settings still win: the script cannot change them.
	if m["mode"] != "rule" || m["log-level"] != "info" {
		t.Fatalf("managed fields = %v %v", m["mode"], m["log-level"])
	}
}

// TestComposeScriptPostLayer is the regression test for the document a script
// layer hands back: everything Lanflow applies after the layers must work on
// the script's document, so the keys it always strips stay stripped and a dns
// the script writes is not replaced by the default one.
func TestComposeScriptPostLayer(t *testing.T) {
	script := `
function main(config, profileName) {
  config.dns = {enable: true, "enhanced-mode": "fake-ip", nameserver: ["https://dns.example.com/dns-query"]};
  return config;
}`
	in := scriptInput(Layer{Name: "脚本", Type: model.OverrideJS, Text: script})
	in.Managed.TUN = true // with TUN on, a missing or disabled dns gets Lanflow's
	out, err := Compose(in)
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	m := decode(t, out.YAML)
	for _, k := range []string{"external-controller", "external-controller-tls", "external-controller-unix",
		"external-controller-pipe", "external-ui", "external-ui-url", "external-ui-name", "secret",
		"port", "socks-port", "redir-port", "tproxy-port"} {
		if v, ok := m[k]; ok {
			t.Fatalf("%s must be stripped after a script layer, got %v", k, v)
		}
	}
	dns, _ := m["dns"].(map[string]any)
	ns, _ := dns["nameserver"].([]any)
	if len(ns) != 1 || ns[0] != "https://dns.example.com/dns-query" {
		t.Fatalf("the script's dns was replaced: %v", m["dns"])
	}
}

func TestComposeScriptOrder(t *testing.T) {
	yamlLayer := "unified-delay: false\n"
	script := `
function main(config) {
  config["script-saw"] = config["unified-delay"];
  config["unified-delay"] = "脚本";
  return config;
}`
	after := "unified-delay: 后面的覆写\n"
	out, err := Compose(scriptInput(
		Layer{Name: "第一个", Text: yamlLayer},
		Layer{Name: "脚本", Type: model.OverrideJS, Text: script},
		Layer{Name: "最后", Text: after},
	))
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	m := decode(t, out.YAML)
	if m["script-saw"] != false {
		t.Fatalf("the script did not see the YAML layer before it: %v", m["script-saw"])
	}
	if m["unified-delay"] != "后面的覆写" {
		t.Fatalf("a layer after the script did not win: %v", m["unified-delay"])
	}
}

func TestComposeScriptAttribution(t *testing.T) {
	script := `
function main(config) {
  config["script-key"] = 1;
  config.rules.push("DOMAIN-SUFFIX,example.com,DIRECT");
  config.proxies.shift();
  return config;
}`
	out, err := Compose(scriptInput(Layer{Name: "脚本", Type: model.OverrideJS, Text: script}))
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	// Lines the script did not touch keep their layer.
	if got := lineSource(t, out.Lines, "mode:"); got != layerLanflow {
		t.Errorf("mode line source = %q, want %q", got, layerLanflow)
	}
	if got := lineSource(t, out.Lines, "bind-address:"); got != layerSub {
		t.Errorf("bind-address line source = %q, want %q", got, layerSub)
	}
	// What the script wrote belongs to its entry.
	if got := lineSource(t, out.Lines, "script-key:"); got != "脚本" {
		t.Errorf("script-key line source = %q, want 脚本", got)
	}
	// A sequence the script edited: the key line is the script's, the items
	// it left alone keep theirs.
	if got := lineSource(t, out.Lines, "  - DOMAIN-SUFFIX,google.com,节点选择"); got != layerSub {
		t.Errorf("untouched rule source = %q, want %q", got, layerSub)
	}
	if got := lineSource(t, out.Lines, "  - DOMAIN-SUFFIX,example.com,DIRECT"); got != "脚本" {
		t.Errorf("added rule source = %q, want 脚本", got)
	}
}

func TestComposeScriptErrors(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{"syntax", "function main( {", "脚本语法错误"},
		{"no main", "function other(config) { return config; }", "脚本没有定义 main 函数"},
		{"throws", "function main() { throw new Error('boom'); }", "脚本出错"},
		{"not an object", "function main() { return 42; }", "main 应返回配置对象"},
		{"null", "function main() { return null; }", "main 应返回配置对象"},
		{"no return", "function main() {}", "main 应返回配置对象"},
		{"async function", "async function main(config) { return config; }", "不支持 async"},
		{"returns promise", "function main(config) { return Promise.resolve(config); }", "不支持 async"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Compose(scriptInput(Layer{Name: "脚本", Type: model.OverrideJS, Text: c.script}))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			// The message names the layer, like a YAML override's.
			if !strings.HasPrefix(err.Error(), "脚本") {
				t.Fatalf("err = %v, want the layer's name first", err)
			}
		})
	}
}

func TestComposeScriptTimeout(t *testing.T) {
	old := scriptTimeout
	scriptTimeout = 50 * time.Millisecond
	t.Cleanup(func() { scriptTimeout = old })
	_, err := Compose(scriptInput(Layer{Name: "脚本", Type: model.OverrideJS,
		Text: "function main(config) { while (true) {} }"}))
	if err == nil || !strings.Contains(err.Error(), "脚本运行超过") {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestComposeScriptPrintLimit(t *testing.T) {
	script := `function main(config) {
  for (let i = 0; i < 200000; i++) { console.log("xxxxxxxxxxxxxxxxxxxx"); }
  return config;
}`
	_, err := Compose(scriptInput(Layer{Name: "脚本", Type: model.OverrideJS, Text: script}))
	if err == nil || !strings.Contains(err.Error(), "脚本打印了太多内容") {
		t.Fatalf("err = %v, want the print cap", err)
	}
}

func TestCheckOverrideScript(t *testing.T) {
	if err := CheckOverrideScript(ScriptTemplate); err != nil {
		t.Fatalf("template: %v", err)
	}
	if err := CheckOverrideScript(""); err != nil {
		t.Fatalf("empty: %v", err)
	}
	err := CheckOverrideScript("function main( {")
	if err == nil || !strings.Contains(err.Error(), "脚本语法错误") {
		t.Fatalf("err = %v", err)
	}
}

func TestComposeEmptyScriptSkipped(t *testing.T) {
	out, err := Compose(scriptInput(Layer{Name: "空脚本", Type: model.OverrideJS, Text: "   \n\t "}))
	if err != nil {
		t.Fatalf("empty script layer should be skipped, got: %v", err)
	}
	m := decode(t, out.YAML)
	if m["mode"] != "rule" {
		t.Fatalf("mode = %v, want rule", m["mode"])
	}
}
