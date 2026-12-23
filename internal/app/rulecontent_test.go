package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// The contents are what mihomo v1.19.35 matches with (rules/common): domains
// in lowercase and compared as they are, IP ranges by netip.Prefix.Contains
// against an unmapped address.
func TestNormalizeCustomRule(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ typ, in, want string }{
		{"DOMAIN-SUFFIX", "OpenAI.com", "openai.com"},
		{"domain-suffix", " openai.com ", "openai.com"},
		{"DOMAIN-SUFFIX", "*.google.com", "google.com"},
		{"DOMAIN-SUFFIX", "+.google.com", "google.com"},
		{"DOMAIN-SUFFIX", ".google.com", "google.com"},
		{"DOMAIN-SUFFIX", "google.com.", "google.com"},
		{"DOMAIN-SUFFIX", "*.Google.com.", "google.com"},
		{"DOMAIN-SUFFIX", "例子.中国", "xn--fsqu00a.xn--fiqs8s"},
		{"DOMAIN-SUFFIX", "*.例子。中国。", "xn--fsqu00a.xn--fiqs8s"},
		{"DOMAIN-SUFFIX", "XN--FSQU00A.xn--fiqs8s", "xn--fsqu00a.xn--fiqs8s"},
		{"DOMAIN-SUFFIX", "cn", "cn"},
		{"DOMAIN-SUFFIX", "x", "x"},
		{"DOMAIN", "WWW.Google.com", "www.google.com"},
		{"DOMAIN", "www.google.com.", "www.google.com"},
		{"DOMAIN", "例子.中国", "xn--fsqu00a.xn--fiqs8s"},
		{"DOMAIN", "Bücher.example", "xn--bcher-kva.example"},
		{"DOMAIN", "r3---sn-i3b7kn7s.googlevideo.com", "r3---sn-i3b7kn7s.googlevideo.com"},
		{"DOMAIN", "_dmarc.my_host.example", "_dmarc.my_host.example"},
		{"DOMAIN-SUFFIX", "1.2.3", "1.2.3"}, // no address
		{"DOMAIN", "1.2.3.4.nip.io", "1.2.3.4.nip.io"},
		{"DOMAIN-KEYWORD", "GooGle", "google"},
		{"DOMAIN-KEYWORD", "google.", "google."},
		{"DOMAIN-KEYWORD", "-cdn_2.a", "-cdn_2.a"},
		{"IP-CIDR", "192.168.1.5/24", "192.168.1.5/24"},
		{"IP-CIDR", "10.0.0.1", "10.0.0.1/32"},
		{"IP-CIDR", "2001:DB8:0:0::1/32", "2001:db8::1/32"},
		{"IP-CIDR", "2001:0db8::1", "2001:db8::1/128"},
		{"IP-CIDR", "::ffff:1.2.3.4", "1.2.3.4/32"},
		{"IP-CIDR", "::ffff:1.2.3.4/128", "1.2.3.4/32"},
		{"IP-CIDR", "::FFFF:102:304/120", "1.2.3.4/24"},
		{"PROCESS-NAME", "Steam", "Steam"},
		{"PROCESS-NAME", "网易云音乐", "网易云音乐"},
	} {
		r, err := NormalizeCustomRule(model.CustomRule{ID: "c1", Type: c.typ, Payload: c.in, Target: " DIRECT "})
		if err != nil || r.Payload != c.want || r.Type != strings.ToUpper(c.typ) || r.Target != "DIRECT" || r.ID != "c1" {
			t.Errorf("%s,%s = %+v, %v; want %s", c.typ, c.in, r, err, c.want)
			continue
		}
		// what is stored stays the same when it is saved again, and is
		// what the core reads
		if again, err := NormalizeCustomRule(r); err != nil || again != r {
			t.Errorf("%s,%s again = %+v, %v", r.Type, r.Payload, again, err)
		}
		if p := CoreRulePayload(r); p != r.Payload {
			t.Errorf("the core reads %s,%s as %s", r.Type, r.Payload, p)
		}
	}
	for _, c := range []struct{ typ, in, want string }{
		{"DOMAIN-SUFFIX", "", "请填写规则内容"},
		{"DOMAIN-SUFFIX", "www.*.com", "不支持通配符"},
		{"DOMAIN-SUFFIX", "*", "不支持通配符"},
		{"DOMAIN-SUFFIX", "https://a.com", "域名格式不正确"},
		{"DOMAIN-SUFFIX", "a.com:443", "域名格式不正确"},
		{"DOMAIN-SUFFIX", "a..com", "域名格式不正确"},
		{"DOMAIN-SUFFIX", ".", "域名格式不正确"},
		{"DOMAIN-SUFFIX", "a.com,b.com", "域名格式不正确"},
		{"DOMAIN-SUFFIX", strings.Repeat("a", 64) + ".com", "域名格式不正确"},
		{"DOMAIN", "*.Google.com", "请把类型改为「域名后缀」，内容写 google.com"},
		{"DOMAIN", "+.例子.中国", "内容写 xn--fsqu00a.xn--fiqs8s"},
		{"DOMAIN", "www.*.com", "或把类型改为「域名后缀」"},
		{"DOMAIN", "a b.com", "域名格式不正确"},
		{"DOMAIN-KEYWORD", "谷歌", "请把类型改为「域名后缀」"},
		{"DOMAIN-KEYWORD", "a b", "关键字不能包含空格"},
		{"DOMAIN-KEYWORD", "a,b", "关键字不能包含空格"},
		{"DOMAIN-KEYWORD", "*google*", "请只写关键字"},
		{"DOMAIN-KEYWORD", "+.google.com", "请只写关键字"},
		{"DOMAIN-KEYWORD", "https://google.com", "请只写关键字"},
		{"DOMAIN-KEYWORD", "google.com:443", "请只写关键字"},
		{"DOMAIN-KEYWORD", "google/a", "请只写关键字"},
		{"DOMAIN-SUFFIX", "1.2.3.4", "请把类型改为「IP 段」，内容写 1.2.3.4/32"},
		{"DOMAIN-SUFFIX", "*.1.2.3.4.", "内容写 1.2.3.4/32"},
		{"DOMAIN-SUFFIX", "10.0.0.0/8", "内容写 10.0.0.0/8"},
		{"DOMAIN-SUFFIX", "2001:DB8::1", "内容写 2001:db8::1/128"},
		{"DOMAIN", "1.2.3.4", "内容写 1.2.3.4/32"},
		{"DOMAIN", "１.2。3.4", "内容写 1.2.3.4/32"},
		{"DOMAIN", "*.1.2.3.4", "内容写 1.2.3.4/32"},
		{"DOMAIN", "[::1]", "内容写 ::1/128"},
		{"DOMAIN", "::ffff:1.2.3.4", "内容写 1.2.3.4/32"},
		{"IP-CIDR", "10.0.0", "IP 段格式不正确"},
		{"IP-CIDR", "1.2.3.4/33", "IP 段格式不正确"},
		{"IP-CIDR", "1.2.3.0/08", "IP 段格式不正确"}, // net.ParseCIDR takes it, the core does not
		{"IP-CIDR", "fe80::1%en0", "IP 段格式不正确"},
		{"IP-CIDR", "::ffff:1.2.3.4/32", "例如 1.2.3.4/32"},
		{"PROCESS-NAME", "a,b", "进程名不能包含空格或逗号"},
		{"PROCESS-NAME", "Google Chrome", "进程名不能包含空格或逗号"},
		{"GEOSITE", "cn", "不支持的规则类型「GEOSITE」"},
	} {
		if r, err := NormalizeCustomRule(model.CustomRule{Type: c.typ, Payload: c.in, Target: "DIRECT"}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s,%s = %+v, %v; want an error with %q", c.typ, c.in, r, err, c.want)
		}
	}
	if _, err := NormalizeCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "a.com"}); err == nil || err.Error() != "请选择走向" {
		t.Errorf("no target: %v", err)
	}
}

func TestCoreRulePayloadKeepsDeadSpellings(t *testing.T) {
	t.Parallel()
	for _, r := range []model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "*.google.com"},
		{Type: "DOMAIN", Payload: "google.com."},
		{Type: "DOMAIN-SUFFIX", Payload: "例子.中国"},
		{Type: "IP-CIDR", Payload: "::ffff:1.2.3.4/128"},
		{Type: "IP-CIDR", Payload: "bad"},
	} {
		if p := CoreRulePayload(r); p != r.Payload {
			t.Errorf("%s,%s = %s", r.Type, r.Payload, p)
		}
	}
	if p := CoreRulePayload(model.CustomRule{Type: "IP-CIDR", Payload: "2001:DB8::1/32"}); p != "2001:db8::1/32" {
		t.Errorf("IPv6 = %s", p)
	}
}

func TestSaveCustomRuleNormalizes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	r, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: "*.OpenAI.com.", Target: "DIRECT"})
	if err != nil || r.ID == "" || r.Payload != "openai.com" {
		t.Fatalf("save = %+v, %v", r, err)
	}
	if _, err := h.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "*.a.com", Target: "DIRECT"}); err == nil {
		t.Fatal("a wildcard in a full domain was saved")
	}
	// A stored rule stays as it is until it is saved itself; then the new
	// spelling applies, even when only the target changed.
	stored, err := h.s.d.store.SetCustomRules([]model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "+.a.com", Target: "DIRECT"}, {Type: "DOMAIN", Payload: "*.b.com", Target: "DIRECT"}, r})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.MoveCustomRule(r.ID, -1); err != nil {
		t.Fatal(err)
	}
	if got := h.s.d.store.CustomRules(); got[0].Payload != "+.a.com" || got[1].ID != r.ID || got[2].Payload != "*.b.com" {
		t.Fatalf("moving another rule rewrote the stored ones: %+v", got)
	}
	a, b := stored[0], stored[1]
	a.Target, b.Target = "REJECT", "REJECT"
	if a, err = h.s.SaveCustomRule(a); err != nil || a.Payload != "a.com" || a.ID != stored[0].ID {
		t.Fatalf("editing the target = %+v, %v", a, err)
	}
	if _, err = h.s.SaveCustomRule(b); err == nil || !strings.Contains(err.Error(), "内容写 b.com") {
		t.Fatalf("editing the target = %v", err)
	}
}

// Files: content is rewritten, a rule that could never match is left out and
// named, the rest still applies.
func TestImportNormalizesRules(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	if _, err := h.s.d.store.SetCustomRules([]model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "*.dead.com", Target: "DIRECT"}, {Type: "DOMAIN", Payload: "Live.com", Target: "DIRECT"}}); err != nil {
		t.Fatal(err)
	}
	in := []model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "*.dead.com", Target: "DIRECT"}, // stored as is: this machine's own backup
		{Type: "DOMAIN", Payload: "live.com", Target: "DIRECT"},          // the same to the core
		{Type: "DOMAIN-SUFFIX", Payload: "+.New.com", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "new.com", Target: "DIRECT"}, // the same as the one before
		{Type: "DOMAIN", Payload: "*.bad.com", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "dead.com", Target: "DIRECT"}, // unlike *.dead.com it matches
	}
	data, err := json.Marshal(model.SettingsExport{App: exportApp, Format: exportFormat, CustomRules: in})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	summary, err := h.s.ImportSettings(path)
	if err != nil || !strings.Contains(summary, "2 条自定义规则") || !strings.Contains(summary, "第 5 条自定义规则「*.bad.com」") {
		t.Fatalf("import = %q, %v", summary, err)
	}
	var got []string
	for _, r := range h.s.CustomRules() {
		got = append(got, r.Payload)
	}
	if s := strings.Join(got, " "); s != "*.dead.com Live.com new.com dead.com" {
		t.Fatalf("rules = %s", s)
	}
}

// A rule that would only match once its content is rewritten is left out when
// a rule with that content works already, in the file (before or after it) or
// here: the traffic keeps going where it went.
func TestImportLeavesRevivedRulesOut(t *testing.T) {
	t.Parallel()
	rule := func(typ, payload, target string) model.CustomRule {
		return model.CustomRule{Type: typ, Payload: payload, Target: target}
	}
	dead, works := rule("DOMAIN-SUFFIX", "*.Google.com", "DIRECT"), rule("DOMAIN-SUFFIX", "Google.com", "REJECT")
	const left = "第 1 条自定义规则「*.Google.com」"
	for _, c := range []struct {
		name      string
		local, in []model.CustomRule
		want      string // "payload>target" of the rules afterwards
		skipped   string
	}{
		{"works after it", nil, []model.CustomRule{dead, works}, "google.com>REJECT", left},
		{"works before it", nil, []model.CustomRule{works, dead}, "google.com>REJECT", "第 2 条自定义规则「*.Google.com」"},
		{"same target", nil, []model.CustomRule{dead, rule("DOMAIN", "x.com", "REJECT"), rule("DOMAIN-SUFFIX", "google.com", "DIRECT")}, "x.com>REJECT google.com>DIRECT", left},
		{"works here", []model.CustomRule{works}, []model.CustomRule{dead, rule("DOMAIN", "x.com", "DIRECT")}, "Google.com>REJECT x.com>DIRECT", left},
		{"dead here too", []model.CustomRule{rule("DOMAIN-SUFFIX", "+.google.com", "REJECT")}, []model.CustomRule{dead}, "+.google.com>REJECT google.com>DIRECT", ""},
		{"here already", []model.CustomRule{rule("DOMAIN-SUFFIX", "google.com", "DIRECT")}, []model.CustomRule{dead, rule("DOMAIN", "x.com", "DIRECT")}, "google.com>DIRECT x.com>DIRECT", ""},
		{"another type", nil, []model.CustomRule{dead, rule("DOMAIN", "google.com", "REJECT")}, "google.com>DIRECT google.com>REJECT", ""},
		{"addresses", nil, []model.CustomRule{rule("IP-CIDR", "::ffff:1.2.3.4/128", "DIRECT"), rule("IP-CIDR", "1.2.3.4", "REJECT")}, "1.2.3.4/32>REJECT", "第 1 条自定义规则「::ffff:1.2.3.4/128」"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			if _, err := h.s.d.store.SetCustomRules(c.local); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(model.SettingsExport{App: exportApp, Format: exportFormat, CustomRules: c.in})
			if err != nil {
				t.Fatal(err)
			}
			summary, err := h.s.importSettingsBytes("old.json", data)
			if err != nil {
				t.Fatal(err)
			}
			if c.skipped == "" && strings.Contains(summary, "未导入") ||
				c.skipped != "" && (!strings.Contains(summary, c.skipped) || !strings.Contains(summary, "与另一条生效的规则内容相同") || strings.Count(summary, "第 ") != 1) {
				t.Errorf("summary = %q", summary)
			}
			var got []string
			for _, r := range h.s.CustomRules() {
				got = append(got, r.Payload+">"+r.Target)
			}
			if s := strings.Join(got, " "); s != c.want {
				t.Errorf("rules = %s, want %s", s, c.want)
			}
		})
	}
}

// Configuration another device synced is taken as it is, also what this
// version would no longer save.
func TestSyncedRulesKeepTheirContent(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	doc := buildDoc(h.s.snapshotLocal(), linksKeychain)
	want := []string{"*.google.com", "Google.com.", "谷歌", "::ffff:1.2.3.4/32", "Steam"}
	for i, typ := range []string{"DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "PROCESS-NAME"} {
		doc.CustomRules = append(doc.CustomRules, syncfile.Rule{Type: typ, Payload: want[i], Target: "DIRECT"})
	}
	if _, err := h.s.applyDoc(doc, false); err != nil {
		t.Fatal(err)
	}
	got := h.s.CustomRules()
	if len(got) != len(want) {
		t.Fatalf("rules = %+v", got)
	}
	for i, r := range got {
		if r.Payload != want[i] {
			t.Errorf("rule %d = %s, want %s", i, r.Payload, want[i])
		}
	}
}

// So are the rules of a data pack (.lanflow).
func TestPackRulesKeepTheirContent(t *testing.T) {
	t.Parallel()
	src, _ := packDevice(t, false)
	dst, _ := packDevice(t, false)
	if _, err := src.s.d.store.SetCustomRules([]model.CustomRule{
		{Type: "DOMAIN", Payload: "*.google.com", Target: "DIRECT"}, {Type: "DOMAIN-SUFFIX", Payload: "+.A.com", Target: "DIRECT"}}); err != nil {
		t.Fatal(err)
	}
	src.s.refreshStore(TopicRules)
	path := filepath.Join(t.TempDir(), "p.lanflow")
	if err := src.s.ExportLanflowPack(path, packPass, false); err != nil {
		t.Fatal(err)
	}
	plan, err := dst.s.ImportLanflowPackPlan(path, packPass)
	if err != nil {
		t.Fatal(err)
	}
	res, err := dst.s.ImportLanflowPackApply(plan.ID, nil)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("apply = %+v, %v", res, err)
	}
	if got := dst.s.CustomRules(); len(got) != 2 || got[0].Payload != "*.google.com" || got[1].Payload != "+.A.com" {
		t.Fatalf("rules = %+v", got)
	}
}

func TestTestTarget(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]string{
		"API.OpenAI.com":                {"api.openai.com", "https://api.openai.com:443/"},
		"www.google.com.":               {"www.google.com", "https://www.google.com:443/"},
		"例子.中国":                         {"xn--fsqu00a.xn--fiqs8s", "https://xn--fsqu00a.xn--fiqs8s:443/"},
		"http://例子。中国/a?b":              {"xn--fsqu00a.xn--fiqs8s", "http://xn--fsqu00a.xn--fiqs8s:80/"},
		"example.com:8443":              {"example.com", "https://example.com:8443/"},
		"1.1.1.1":                       {"1.1.1.1", "https://1.1.1.1:443/"},
		"2001:DB8:0::1":                 {"2001:db8::1", "https://[2001:db8::1]:443/"},
		"[2001:db8::1]":                 {"2001:db8::1", "https://[2001:db8::1]:443/"},
		"http://[2001:DB8::1]:8080/x":   {"2001:db8::1", "http://[2001:db8::1]:8080/"},
		"::1":                           {"::1", "https://[::1]:443/"},
		"::ffff:1.2.3.4":                {"1.2.3.4", "https://1.2.3.4:443/"},
		"r3---sn-x.googlevideo.com:443": {"r3---sn-x.googlevideo.com", "https://r3---sn-x.googlevideo.com:443/"},
	} {
		host, u, err := testTarget(in)
		if err != nil || host != want[0] || u != want[1] {
			t.Errorf("%s = %s %s %v, want %v", in, host, u, err, want)
		}
	}
	for _, in := range []string{"", "https://", "a b.com", "*.google.com", "a..com", "[::1"} {
		if host, u, err := testTarget(in); err == nil {
			t.Errorf("%q = %s %s, want an error", in, host, u)
		}
	}
}

// The core reports a host the way the program asked for it.
func TestPickTestConnStateComparesHosts(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, c := range []struct {
		host string
		conn model.Connection
		want bool
	}{
		{"www.google.com", model.Connection{Host: "WWW.Google.com.:443"}, true},
		{"xn--fsqu00a.xn--fiqs8s", model.Connection{Host: "例子.中国:443"}, true},
		{"2001:db8::1", model.Connection{Host: "[2001:DB8:0::1]:443"}, true},
		{"2001:db8::1", model.Connection{Host: "a.com:443", DstIP: "2001:0db8::1"}, true},
		{"1.2.3.4", model.Connection{Host: "a.com:443", DstIP: "::ffff:1.2.3.4"}, true},
		{"google.com", model.Connection{Host: "www.google.com:443"}, false},
	} {
		closed := newRing[model.Connection](4)
		c.conn.Start = now
		got, open := pickTestConnState([]model.Connection{c.conn}, &closed, c.host, now)
		if (got != nil) != c.want || open != c.want {
			t.Errorf("open %s ~ %+v = %v", c.host, c.conn, got)
		}
		closed.Push(c.conn)
		if got, open = pickTestConnState(nil, &closed, c.host, now); (got != nil) != c.want || open {
			t.Errorf("closed %s ~ %+v = %v", c.host, c.conn, got)
		}
		if got, _ = pickTestConnState([]model.Connection{c.conn}, &closed, c.host, now.Add(time.Minute)); got != nil {
			t.Errorf("an old connection to %s was taken", c.host)
		}
	}
}

// Undo puts the rules back as they were, or leaves the present ones.
func TestRestoreCustomRules(t *testing.T) {
	t.Parallel()
	h, rc := newRuleHarness(t)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	addRule(t, h, "DOMAIN", "now.com", "DIRECT")
	reloads := 0
	rc.set(func() { rc.onReload = func() { reloads++ } })
	now := h.s.CustomRules()
	if err := h.s.RestoreCustomRules(now); err != nil || reloads != 0 {
		t.Fatalf("the same rules: %v, %d reloads", err, reloads)
	}
	old := []model.CustomRule{{ID: "x2", Type: "DOMAIN", Payload: "*.a.com", Target: "DIRECT"}, {ID: "x1", Type: "DOMAIN-SUFFIX", Payload: "+.B.com", Target: "DIRECT"}}
	rc.set(func() { rc.reject = func(string) error { return errors.New("refused") } })
	if err := h.s.RestoreCustomRules(old); err == nil || !slices.Equal(h.s.CustomRules(), now) {
		t.Fatalf("a refused reload: %v, rules %+v", err, h.s.CustomRules())
	}
	rc.set(func() { rc.reject = nil })
	if err := h.s.RestoreCustomRules(old); err != nil || !slices.Equal(h.s.CustomRules(), old) {
		t.Fatalf("restore: %v, rules %+v", err, h.s.CustomRules())
	}
	if got := listed(h.s); got[0] != "Domain,*.a.com,DIRECT =x2" || got[1] != "DomainSuffix,+.b.com,DIRECT =x1" {
		t.Fatalf("running rules = %q", got)
	}
}
