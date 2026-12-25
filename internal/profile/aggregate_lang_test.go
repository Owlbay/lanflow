package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// aggOldSpec is a stored spec from before AggregateSpec.Lang: the full
// template, a region group and a moved module of an earlier catalog, a
// renamed group, chosen and excluded members, relays and custom rules.
const aggOldSpec = `{"version":2,
"sources":[{"id":"a","kind":"links","links":"x"}],
"exclude":"剩余",
"template":"","ruleSource":"","listenBase":42000,"base":"mode: rule\n",
"relays":[{"name":"🔗 新加坡中转","relay":"Singapore","landing":"洛杉矶"}],
"groups":[{"id":"select","default":"group:region-hk","excluded":["REJECT"]},{"id":"auto"},{"id":"hk"},{"id":"us"},{"id":"ads"},
{"id":"ai","name":"🤖 我的 AI","default":"relay:🔗 新加坡中转"},{"id":"youtube"},{"id":"google"},{"id":"microsoft"},{"id":"apple"},{"id":"telegram","excluded":["group:auto"]},
{"id":"twitter"},{"id":"meta"},{"id":"discord"},{"id":"tiktok"},{"id":"netflix"},{"id":"disney"},{"id":"western"},{"id":"asian"},{"id":"steam"},{"id":"pcgames"},{"id":"console"},
{"id":"github"},{"id":"cloud"},{"id":"dev"},{"id":"storage"},{"id":"paypal"},{"id":"crypto"},{"id":"gscholar"},{"id":"edu"},{"id":"news"},{"id":"shopping"},{"id":"porn"},
{"id":"private"},{"id":"cn"},{"id":"global"},{"id":"final"},{"id":"c-1","custom":true,"name":"💼 工作","type":"select","rules":["geosite:slack"]}],
"rules":[{"type":"DOMAIN-SUFFIX","value":"example.com","target":"us"},{"type":"GEOSITE","value":"notion","target":"telegram"},{"type":"DOMAIN","value":"a.example.org","target":"DIRECT"}]}`

func aggFromJSON(t *testing.T, text string) model.AggregateSpec {
	t.Helper()
	var spec model.AggregateSpec
	if err := json.Unmarshal([]byte(text), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

// What a spec without Lang generates never changes: the proxies page's
// choices, the user's rules and overrides refer to its group names. The
// file was written by the build before Lang.
func TestAggregateWithoutLangUnchanged(t *testing.T) {
	spec := aggFromJSON(t, aggOldSpec)
	_, got, err := BuildAggregate(spec, aggInputs(spec, aggLinks()), nil)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join("testdata", "aggregate_zh.yaml")
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("the profile of a spec without Lang changed:\n%s", got)
	}
}

// aggEnglishNames are the group names of an English profile. They are a
// contract, as the Chinese ones are: a profile is generated again on every
// update, so a new translation of a module's label would rename the groups
// of the subscriptions people have.
const aggEnglishNames = `select 🚀 Proxy
auto ⚡ Auto select
ads 🛑 Ad blocking
ai 🤖 AI services
gemini ✨ Gemini
youtube 📹 YouTube
google 🔍 Google
microsoft Ⓜ️ Microsoft
apple 🍏 Apple
telegram 📲 Telegram
twitter 🐦 Twitter/X
meta 📘 Meta
discord 🎙️ Discord
social 💬 Other social
netflix 🎬 Netflix
disney 🏰 Disney+
western 📺 Western streaming
asian 🎌 Asian streaming
steam 🎮 Steam
pcgames 🖥️ PC games
console 🎯 Console games
github 🐱 Code hosting
cloud ☁️ Cloud services
dev 🛠️ Developer tools
storage 💾 Cloud storage
paypal 💳 Payments
crypto ₿ Crypto
gscholar 🎓 Google Scholar
edu 📚 Education
news 📰 News
shopping 🛒 Overseas shopping
porn 🔞 Adult content
private 🏠 Private network
cn 🔒 China services
global 🌍 Outside China
final 🐟 Final
`

func TestAggregateEnglishNames(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	seen := map[string]bool{}
	use := func(name string) {
		t.Helper()
		if seen[name] || strings.ContainsAny(name, ",\n") || strings.TrimSpace(name) != name || hasHan(name) {
			t.Errorf("group name %q: repeated, or not fit for a rule", name)
		}
		seen[name] = true
	}
	for _, m := range AggregateModules {
		b.WriteString(m.ID + " " + m.Name(i18n.EN) + "\n")
		use(m.Name(i18n.EN))
	}
	if b.String() != aggEnglishNames {
		t.Errorf("the English group names changed, which renames the groups of existing subscriptions:\n%s", b.String())
	}
	for _, r := range AggRelayPresets(i18n.EN) {
		use(r.Name)
	}
	use(AggRelayName(i18n.EN))
	for id := range aggRegionGroups {
		up := UpgradeAggregateSpec(model.AggregateSpec{Version: model.AggregateSpecVersion, Lang: i18n.EN, Groups: []model.AggregateGroup{{ID: id}}})
		use(up.Groups[0].Name)
	}
}

func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.Is(unicode.Han, r) || r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFFEF
	})
}

const aggEnglishNodes = `proxies:
  - {name: "HK relay 01", type: ss, server: hk.example.com, port: 8388, password: p, cipher: aes-128-gcm}
  - {name: "US 02", type: ss, server: us.example.com, port: 8388, password: p, cipher: aes-128-gcm}
`

// A spec made in English gives a profile without any Chinese whose
// references all exist, whatever language the interface shows later.
func TestAggregateEnglish(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, tp := range AggregateTemplates {
		for _, source := range []string{model.AggRulesGeo, model.AggRulesRemote} {
			t.Run(tp.ID+"/"+source, func(t *testing.T) {
				relay := AggRelayPresets(i18n.EN)[0]
				relay.Relay, relay.Landing = "relay", "US"
				spec := model.AggregateSpec{
					Version: model.AggregateSpecVersion, Lang: i18n.EN, Template: tp.ID, Groups: tp.Groups(), RuleSource: source, ListenBase: 42000,
					Sources: []model.AggregateSource{{ID: "a", Kind: model.AggSourceYAML, YAML: aggEnglishNodes}},
					Relays:  []model.AggregateRelay{relay},
					Rules: []model.AggregateRule{
						{Type: model.AggRuleDomainSuffix, Value: "example.com", Target: "global"},
						{Type: model.AggRuleGeoSite, Value: "notion", Target: "us"},
					},
				}
				spec.Groups = append(spec.Groups, model.AggregateGroup{ID: "us"})
				for i := range spec.Groups {
					switch spec.Groups[i].ID {
					case "global":
						spec.Groups[i].Default = model.AggMemberRelay + ":" + relay.Name
					case AggModFinal:
						spec.Groups[i].Default, spec.Groups[i].Excluded = model.AggMemberGroup+":auto", []string{model.AggMemberGroup + ":select"}
					}
				}
				i18n.SetLang(i18n.EN)
				pv, data, err := BuildAggregate(spec, aggInputs(spec, aggEnglishNodes), i18n.Tf)
				if err != nil {
					t.Fatal(err)
				}
				if hasHan(string(data)) || pv.YAML != string(data) || len(pv.Warnings) > 0 {
					t.Fatalf("warnings %q, profile:\n%s", pv.Warnings, data)
				}
				i18n.SetLang(i18n.ZH)
				if _, again, err := BuildAggregate(spec, aggInputs(spec, aggEnglishNodes), i18n.Tf); err != nil || string(again) != string(data) {
					t.Errorf("another interface language changed the profile (%v):\n%s", err, again)
				}

				var doc aggDoc
				if err := yaml.Unmarshal(data, &doc); err != nil {
					t.Fatal(err)
				}
				known := map[string]bool{"DIRECT": true, "REJECT": true}
				add := func(name string) {
					if known[name] {
						t.Errorf("%q is there twice", name)
					}
					known[name] = true
				}
				for _, p := range doc.Proxies {
					add(p["name"].(string))
				}
				groups := map[string][]string{}
				for _, g := range doc.Groups {
					add(g.Name)
					groups[g.Name] = g.Proxies
				}
				for _, g := range doc.Groups {
					for _, m := range g.Proxies {
						if !known[m] {
							t.Errorf("group %q has the unknown member %q", g.Name, m)
						}
					}
				}
				for _, r := range doc.Rules {
					parts := strings.Split(strings.TrimSuffix(r, ",no-resolve"), ",")
					if target := parts[len(parts)-1]; !known[target] {
						t.Errorf("rule %q goes to an unknown group", r)
					}
				}
				for _, p := range doc.Proxies {
					if d, ok := p["dialer-proxy"]; ok && !known[d.(string)] {
						t.Errorf("node %v connects through the unknown %v", p["name"], d)
					}
				}
				for _, v := range AggregateRuleViews(spec, i18n.Tf) {
					if !known[v.Group] {
						t.Errorf("the rule list names the unknown group %q", v.Group)
					}
				}
				if g := groups["🌍 Outside China"]; g[0] != "🔗 Hong Kong relay" {
					t.Errorf("the default member was not found: %q", g)
				}
				if g := groups["🐟 Final"]; g[0] != "⚡ Auto select" || slices.Contains(g, "🚀 Proxy") {
					t.Errorf("the chosen members were not found: %q", g)
				}
				if !slices.Contains(doc.Rules, "DOMAIN-SUFFIX,example.com,🌍 Outside China") || doc.Rules[len(doc.Rules)-1] != "MATCH,🐟 Final" {
					t.Errorf("rules = %q", doc.Rules)
				}
				checkAggregateWithCore(t, data)
			})
		}
	}
}

func TestSettleAggregateLang(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	stored := func(lang string) *model.AggregateSpec { return &model.AggregateSpec{Lang: lang} }
	for _, tc := range []struct {
		ui, lang string
		stored   *model.AggregateSpec
		want     string
	}{
		{i18n.EN, "", nil, i18n.EN},
		{i18n.ZH, "", nil, ""},
		{i18n.JA, "", nil, i18n.EN}, // v0.2.0 knows only Chinese and English
		{i18n.KO, "", nil, i18n.EN},
		{i18n.JA, i18n.JA, nil, i18n.EN},
		{i18n.EN, i18n.ZH, nil, ""}, // the editor opened before the interface changed
		{i18n.ZH, i18n.EN, nil, i18n.EN},
		{i18n.EN, "", stored(""), ""}, // one from before Lang stays Chinese
		{i18n.EN, i18n.EN, stored(""), ""},
		{i18n.ZH, "", stored(i18n.EN), i18n.EN},
		{i18n.JA, i18n.JA, stored(""), ""},
		{i18n.KO, "", stored(i18n.EN), i18n.EN},
	} {
		i18n.SetLang(tc.ui)
		if got := SettleAggregateLang(model.AggregateSpec{Lang: tc.lang}, tc.stored).Lang; got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}

// The names offered to a new spec, which it then stores, are English in the
// Japanese and the Korean interface too.
func TestAggregateNamesOfOtherLanguages(t *testing.T) {
	g := model.AggregateGroup{ID: AggModSelect}
	for _, lang := range []string{i18n.JA, i18n.KO} {
		if got, want := AggGroupName(g, lang), AggGroupName(g, i18n.EN); got != want {
			t.Errorf("%s: group %q, want %q", lang, got, want)
		}
		if got, want := AggRelayName(lang), AggRelayName(i18n.EN); got != want {
			t.Errorf("%s: relay %q, want %q", lang, got, want)
		}
		if got, want := AggRelayPresets(lang), AggRelayPresets(i18n.EN); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: presets %v, want %v", lang, got, want)
		}
	}
}

// The data bundle (sync, backup, import, a copy) keeps the language, also
// when the item comes back from a version that drops it.
func TestBundleKeepsAggregateLang(t *testing.T) {
	s, err := OpenWithVault(t.TempDir(), testVault(t))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Put(model.Subscription{Name: "All", Source: model.SourceAggregate})
	if err != nil {
		t.Fatal(err)
	}
	spec := DefaultAggregateSpec()
	spec.Lang, spec.Sources = i18n.EN, []model.AggregateSource{{ID: "a", Kind: model.AggSourceLinks, Links: "x"}}
	if err := s.SetAggregateSpec(sub.ID, spec); err != nil {
		t.Fatal(err)
	}
	items, err := s.BundleItems(false)
	if err != nil || len(items) != 1 {
		t.Fatalf("%d items, %v", len(items), err)
	}
	dropped := items[0]
	dropped.Plain = []byte(strings.Replace(string(dropped.Plain), `"lang":"en",`, "", 1))
	if len(dropped.Plain) == len(items[0].Plain) {
		t.Fatalf("no language in %s", items[0].Plain)
	}
	other, err := OpenWithVault(t.TempDir(), testVault(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name string
		to   *Store
		it   BundleItem
		id   string
	}{
		{"another device", other, items[0], ""},
		{"a copy", s, items[0], "ffff"},
		{"back from an old version", s, dropped, ""},
	} {
		if err := step.to.ApplyBundleItem(step.it, step.id); err != nil {
			t.Fatal(err)
		}
		id := step.id
		if id == "" {
			id = sub.ID
		}
		if got, ok := step.to.AggregateSpec(id); !ok || got.Lang != i18n.EN {
			t.Errorf("%s: language %q", step.name, got.Lang)
		}
	}
}
