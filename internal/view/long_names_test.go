package view

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// longWays make the fake's names of nodes, a region and a number, longer than
// a line.
var longWays = map[string]string{
	"zh":   "$1 高级专线 流媒体解锁 原生住宅 低延迟 游戏加速 三网优化 全平台通用 企业宽带 不限设备 $2",
	"en":   "$1 Premium IEPL Dedicated Streaming Unlocked Residential Low Latency Unlimited Devices $2",
	"flag": "🇸🇬 $1 高级 IEPL 专线 Netflix/ChatGPT 解锁 倍率 x3.0 | 原生住宅 三网优化 低延迟 游戏加速 | Premium 👨‍👩‍👧 $2",
}

var shortName = regexp.MustCompile(`(香港|东京|新加坡|台湾|美国|英国|日本) (\d+)`)

// longNodes is the fake with all its nodes named in a long way.
type longNodes struct {
	*fake.Fake
	way string
}

func (a longNodes) name(s string) string { return shortName.ReplaceAllString(s, longWays[a.way]) }

// lengthen is v, a copy, with the names in it long.
func lengthen[T any](a longNodes, v T) T {
	return a.copy(reflect.ValueOf(&v).Elem()).Interface().(T)
}

func (a longNodes) copy(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	switch v.Kind() {
	case reflect.String:
		out.SetString(a.name(v.String()))
	case reflect.Slice:
		if v.IsNil() {
			break
		}
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		for i := range v.Len() {
			out.Index(i).Set(a.copy(v.Index(i)))
		}
	case reflect.Map:
		if v.IsNil() {
			break
		}
		out.Set(reflect.MakeMap(v.Type()))
		for _, k := range v.MapKeys() {
			out.SetMapIndex(a.copy(k), a.copy(v.MapIndex(k)))
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			break
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				out.Field(i).Set(a.copy(v.Field(i)))
			}
		}
	}
	return out
}

func (a longNodes) Proxies() model.ProxySnapshot    { return lengthen(a, a.Fake.Proxies()) }
func (a longNodes) Connections() []model.Connection { return lengthen(a, a.Fake.Connections()) }
func (a longNodes) ExitRoutes() []model.ExitRoute   { return lengthen(a, a.Fake.ExitRoutes()) }
func (a longNodes) ManualNodes() []model.ManualNode { return lengthen(a, a.Fake.ManualNodes()) }
func (a longNodes) ProxyChains() []model.ProxyChain { return lengthen(a, a.Fake.ProxyChains()) }
func (a longNodes) TrafficStats(r string) model.TrafficStats {
	st := lengthen(a, a.Fake.TrafficStats(r))
	// A rule names a node itself: no group is before it.
	direct := st.Buckets[model.StatsProxy][0]
	direct.Key = a.name("东京 05")
	direct.Detail = direct.Key
	st.Buckets[model.StatsProxy] = append(st.Buckets[model.StatsProxy], direct)
	return st
}
func (a longNodes) CustomRules() []model.CustomRule {
	rules := a.Fake.CustomRules()
	rules[0].Target = "东京 03"
	return lengthen(a, rules)
}
func (a longNodes) PreviewAggregate(sub model.Subscription, spec model.AggregateSpec) (model.AggregatePreview, error) {
	pv, err := a.Fake.PreviewAggregate(sub, spec)
	return lengthen(a, pv), err
}

// longNamesOn are the places that show the name of a node.
var longNamesOn = []struct {
	name  string
	page  env.Page
	arg   string
	prep  func(*testing.T, *fake.Fake, *Shell, *ui.Tester)
	forms string // where a name is surely cut in the usual size: d, t and p
	large string // and in twice that, where most wrap instead
}{
	{name: "overview", page: env.Overview, forms: "dtp", large: "dtp"},
	{name: "proxies-grid", page: env.Proxies, prep: proxyGrid, forms: "dtp"},
	{name: "proxies-list", page: env.Proxies, prep: clickSegment("列表"), forms: "dtp"},
	{name: "proxies-chain", page: env.Proxies, prep: proxyChain, forms: "dtp"},
	{name: "proxies-chains", page: env.Proxies, prep: chainsDialog, forms: "dtp"},
	{name: "proxies-hop", page: env.Proxies, prep: chooseHop, forms: "p"},
	{name: "proxies-hops", page: env.Proxies, prep: chosenHops, forms: "dtp"},
	{name: "proxies-stopped", page: env.Proxies, prep: stoppedLong, forms: "dtp"},
	{name: "conns", page: env.Conns, forms: "dtp", large: "dt"},
	{name: "rules", page: env.Rules, forms: "dtp", large: "dtp"},
	{name: "stats", page: env.Stats, prep: clickSegment("出口"), forms: "dtp"},
	{name: "net", page: env.Net, forms: "dtp"},
	{name: "probe-exits", page: env.Probe, prep: listExits, forms: "p", large: "p"},
	{name: "aggregate", page: env.Aggregate, prep: aggregatePrep("生成配置"), forms: "dtp", large: "dtp"},
	{name: "aggregate-members", page: env.Aggregate, prep: aggregateMembers, forms: "dtp", large: "dtp"},
	{name: "aggregate-nodes", page: env.Aggregate, prep: aggregateNodes, forms: "dt", large: "dt"},
	{name: "aggregate-batch", page: env.Aggregate, prep: aggregateBatch, forms: "dtp", large: "dtp"},
	{name: "dialog-palette", page: env.Overview, prep: openPalette("03"), forms: "dt", large: "dt"},
}

// chainsDialog opens the list of chains, of long nodes, one named as they are
// (and off: it is no group of the page behind).
func chainsDialog(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	proxyChain(t, api, s, tt)
	if _, err := api.SetProxyChains(append(api.ProxyChains(), model.ProxyChain{Name: "香港 09", Hops: []string{"香港 01", "东京 03"}})); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	more, ok := tt.AccessByRole(ui.RoleMenuButton, i18n.T("更多"))
	if !ok {
		t.Fatalf("no menu of the page: %q", tt.Texts())
	}
	tt.ClickAt(more.Bounds.X+more.Bounds.W/2, more.Bounds.Y+more.Bounds.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem(i18n.T("链式代理…")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// chooseHop opens the nodes to choose a new chain's first hop from.
func chooseHop(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	chainError(t, api, s, tt)
	tt.Frame()
	hop, ok := tt.AccessByRole(ui.RolePopUpButton, i18n.T("入口"))
	if !ok {
		t.Fatalf("no hop to choose: %q", tt.Texts())
	}
	tt.ClickAt(hop.Bounds.X+hop.Bounds.W/2, hop.Bounds.Y+hop.Bounds.H/2)
	tt.Frame()
}

// chosenHops edits a chain of two long nodes.
func chosenHops(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	chainsDialog(t, api, s, tt)
	pass(tt, time.Second)
	row, ok := tt.AccessByRole(ui.RoleButton, "中转") // which is no node's name
	if !ok {
		t.Fatalf("no chain: %q", tt.Texts())
	}
	tt.ClickAt(row.Bounds.X+row.Bounds.W/4, row.Bounds.Y+row.Bounds.H/2)
	settleFrames(tt)
}

// aggregateMembers opens a group of the preview of an aggregate.
func aggregateMembers(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	aggregatePrep("生成配置")(t, api, s, tt)
	click(t, tt, "🚀 "+i18n.T("节点选择"))
	settleFrames(tt)
}

// aggregateNodes lists an aggregate's nodes, to arrange them.
func aggregateNodes(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	aggregatePrep("生成配置")(t, api, s, tt)
	if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("配置")); ok { // in the preview's place
		clickSegment("配置")(t, api, s, tt)
		settleFrames(tt)
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, i18n.T("高级模式")); !ok { // a phone's row
		click(t, tt, i18n.T("快捷模式"))
		settleFrames(tt)
	}
	click(t, tt, i18n.T("高级模式"))
	settleFrames(tt)
}

// aggregateBatch opens the dialog that renames an aggregate's nodes.
func aggregateBatch(t *testing.T, api *fake.Fake, s *Shell, tt *ui.Tester) {
	aggregateNodes(t, api, s, tt)
	batch := i18n.T("批量编辑")
	for range 20 {
		if tt.Click(batch) == nil {
			settleFrames(tt)
			return
		}
		r, _ := tt.Find(batch)
		tt.Scroll(max(r.X, 20), 400, 0, 200)
		tt.Frame()
	}
	t.Fatalf("no %q in sight: %q", batch, tt.Texts())
}

// listExits opens the list of the exits to check, on a phone a page.
func listExits(t *testing.T, _ *fake.Fake, _ *Shell, tt *ui.Tester) {
	if row, ok := tt.AccessByRole(ui.RoleButton, i18n.T("出口")); ok {
		tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
	} else {
		click(t, tt, exitButton(tt))
	}
	tt.Frame()
}

// stoppedLong lists the user's own nodes, the core stopped.
func stoppedLong(t *testing.T, api *fake.Fake, _ *Shell, tt *ui.Tester) {
	n := model.ManualNode{Name: "香港 09", Type: "ss", Server: "hk.example.com", Port: 443, Cipher: "aes-128-gcm", Password: "x"}
	if _, err := api.SaveManualNode(n); err != nil {
		t.Fatal(err)
	}
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// TestLongNodeNames: wherever a node's name has no room, it loses its middle,
// never the number at its end, on every device, in either size of text.
func TestLongNodeNames(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	wayOrder := []string{"zh", "en", "flag"}
	devs := []struct {
		key  string
		w, h int
		opts Options
	}{{"d", MinWidth, DefaultHeight, Options{Mac: true}}, {"t", 744, 1133, Options{Mobile: true}}, {"p", 360, 780, Options{Mobile: true}}}
	for di, dev := range devs {
		for si, scale := range []float32{1, 2} {
			for ai, at := range longNamesOn {
				// Representative pages run all three name styles; every other
				// page rotates through zh/en/flag across devices and text sizes
				// so every style, page, device, and scale is still verified.
				ways := []string{wayOrder[(di+si+ai)%len(wayOrder)]}
				if at.name == "overview" || at.name == "proxies-list" || at.name == "rules" {
					ways = wayOrder
				}
				for _, way := range ways {
					t.Run(strings.Join([]string{at.name, dev.key, map[float32]string{1: "usual", 2: "large"}[scale], way}, "-"), func(t *testing.T) {
						lang := i18n.ZH
						if way == "en" {
							lang = i18n.EN
						}
						i18n.SetLang(lang)
						api := longNodes{fake.NewInstant(), way}
						opts := dev.opts
						opts.Sync = true
						s := New(api, opts)
						t.Cleanup(s.Close)
						tt := newSketchTester(t, s.View, dev.w, dev.h)
						speak(t, api.Fake, lang)
						s.navigate(at.page, at.arg)
						tt.Frame()
						if at.prep != nil {
							at.prep(t, api.Fake, s, tt)
						}
						tt.SetPreferences(ui.Preferences{TextScale: scale})
						pass(tt, time.Second)
						settleFrames(tt)
						for _, e := range layoutOf(tt) {
							if e.role == ui.RoleMenu && (e.box.X < 0 || e.box.X+e.box.W > float32(dev.w)) {
								t.Errorf("the menu is out of the window: %+v", e.box)
							}
						}
						longOnes := regexp.MustCompile(strings.NewReplacer("$1", shortName.String()[:strings.Index(shortName.String(), " ")], "$2", `\d+`, "|", `\|`).Replace(strings.ReplaceAll(longWays[way], ".", `\.`)))
						cut, whole := 0, 0
						for _, e := range layoutOf(tt) {
							if longOnes.MatchString(e.text) && !e.scrolls && e.box.X+e.box.W > e.to+0.5 {
								t.Errorf("%v, to %v, is clipped at %v", e, e.box.X+e.box.W, e.to)
							}
							switch {
							case !longOnes.MatchString(e.text):
							case !e.cut:
								whole++
							case e.middle:
								cut++
							default:
								t.Errorf("%v loses its end", e)
							}
						}
						want := at.forms
						if scale > 1 {
							want = at.large
						}
						if cut+whole == 0 {
							t.Errorf("no node: %q", tt.Texts())
						}
						if strings.Contains(want, dev.key) && cut == 0 {
							t.Errorf("no name is cut, %d are whole: nothing tested", whole)
						}
					})
				}
			}
		}
	}
}
