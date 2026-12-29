package view

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// trayAPI is the fake in whatever state a test of the panel wants it.
type trayAPI struct {
	*envtest.Perms
	edit     func(st *model.Status)        // what the status is besides; nil for nothing
	proxies  func(px *model.ProxySnapshot) // and the groups
	noSubs   bool
	subs     int // how many subscriptions; 0 for the fake's
	download model.CoreDownload
	port     int           // SuggestPort; 0 for an error
	portWait chan struct{} // which it waits for; nil for nothing
	install  func() error  // how installing it ends; nil: well
	installs atomic.Int32
}

func newTrayAPI(t *testing.T) *trayAPI {
	t.Helper()
	a := &trayAPI{Perms: envtest.NewPerms(), port: 7891}
	if err := a.StartCore(); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *trayAPI) Status() model.Status {
	st := a.Perms.Status()
	if a.edit != nil {
		a.edit(&st)
	}
	return st
}

func (a *trayAPI) Proxies() model.ProxySnapshot {
	px := a.Perms.Proxies()
	if a.proxies != nil {
		a.proxies(&px)
	}
	return px
}

func (a *trayAPI) Subscriptions() []model.Subscription {
	if a.noSubs {
		return nil
	}
	subs := a.Perms.Subscriptions()
	if a.subs == 0 {
		return subs
	}
	subs = subs[:1:1]
	for i := range a.subs - 1 {
		subs = append(subs, model.Subscription{ID: fmt.Sprint("more-", i), Name: fmt.Sprintf("机场 %02d", i)})
	}
	return subs
}

func (a *trayAPI) CoreDownload() model.CoreDownload { return a.download }

func (a *trayAPI) SuggestPort() (int, error) {
	if a.portWait != nil {
		<-a.portWait
	}
	if a.port == 0 {
		return 0, errors.New("no port")
	}
	return a.port, nil
}

func (a *trayAPI) RequestPermissions(ids []app.Permission) error {
	if slices.Contains(ids, perm.Helper) {
		a.installs.Add(1)
	}
	if a.install != nil {
		if err := a.install(); err != nil {
			return err
		}
	}
	return a.Perms.RequestPermissions(ids)
}

// traySnap is a state of the panel to look at.
type traySnap struct {
	name string
	os   string // "" is the Mac, linux X11, wayland the other Linux
	pref ui.Preferences
	set  func(t *testing.T, a *trayAPI)
	prep func(t *testing.T, h *panelTestHost, p *trayPanel, tt *ui.Tester)
}

func trayCore(core model.CoreState, reason, kind string) func(*testing.T, *trayAPI) {
	return func(_ *testing.T, a *trayAPI) {
		a.edit = func(st *model.Status) {
			st.Core, st.CoreError, st.CoreErrorKind = core, reason, kind
			st.SystemProxy, st.TUN, st.Up, st.Down = false, false, 0, 0
		}
	}
}

func trayNeedsKeychain(_ *testing.T, a *trayAPI) {
	a.NeedKeychain(app.PermissionStatus{State: perm.Denied})
}

func trayNoSubscription(_ *testing.T, a *trayAPI) {
	a.noSubs = true
	a.edit = func(st *model.Status) { st.Core, st.HasSubscriptions = model.CoreStopped, false }
}

func trayDecrypts(t *testing.T, a *trayAPI) {
	t.Helper()
	if err := app.EditSettings(a, func(s *model.Settings) { s.CaptureEnabled = true }); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"example.com"}, Acknowledged: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetCapture(true); err != nil {
		t.Fatal(err)
	}
}

// trayRequests has n agents wait for an answer.
func trayRequests(h *panelTestHost, n int) {
	for range n {
		req := AgentConsent{Agent: "claude"}
		h.extra = append(h.extra, &mygo.MenuItem{Label: i18n.Tf("待授权：%s…", consentWho(req)), ToolTip: consentTitle(req)})
	}
}

func trayTaps(labels ...string) func(*testing.T, *panelTestHost, *trayPanel, *ui.Tester) {
	return func(t *testing.T, _ *panelTestHost, _ *trayPanel, tt *ui.Tester) {
		for _, l := range labels {
			if _, ok := tt.AccessByRole(ui.RoleSwitch, i18n.T(l)); ok {
				trayTap(t, tt, i18n.T(l))
			} else {
				trayClick(t, tt, i18n.T(l))
			}
		}
	}
}

func trayLongName(_ *testing.T, a *trayAPI) {
	long := longNodes{a.Fake, "en"}
	a.proxies = func(px *model.ProxySnapshot) { *px = long.Proxies() }
}

func trayEverything(t *testing.T, h *panelTestHost, _ *trayPanel, tt *ui.Tester) {
	trayRequests(h, 2)
	tt.Frame()
	trayTap(t, tt, i18n.T("TUN 模式"))
}

// trayAuto has the group of the fake that chooses by itself be fixed to its
// at-th member, which does not work if down. It is the second.
func trayAuto(at int, down bool) func(*testing.T, *trayAPI) {
	return func(_ *testing.T, a *trayAPI) {
		a.proxies = func(px *model.ProxySnapshot) {
			g := &px.Groups[1]
			g.Fixed = g.All[at]
			if g.Now = g.Fixed; down {
				g.Now = g.All[0]
				pr := px.Proxies[g.Fixed]
				pr.Delay = -1
				px.Proxies[g.Fixed] = pr
			}
		}
	}
}

func trayBalance(_ *testing.T, a *trayAPI) {
	a.proxies = func(px *model.ProxySnapshot) {
		g := &px.Groups[1]
		g.Type, g.Now, g.Fixed = model.GroupLoadBalance, "", ""
	}
}

// trayTesting has the main group's nodes measured, 5 of 13 so far.
func trayTesting(_ *testing.T, a *trayAPI) {
	a.proxies = func(px *model.ProxySnapshot) {
		px.TestDone, px.TestTotal = 5, 13
		for i, n := range px.Groups[0].All {
			if pr := px.Proxies[n]; i > 0 {
				if pr.Testing = true; i%2 == 0 {
					pr.Delay = 0
				}
				px.Proxies[n] = pr
			}
		}
	}
}

// trayGroupAt shows the i-th group's nodes.
func trayGroupAt(i int) func(*testing.T, *panelTestHost, *trayPanel, *ui.Tester) {
	return func(_ *testing.T, h *panelTestHost, p *trayPanel, tt *ui.Tester) {
		p.selectGroup(h.api.Proxies().Groups[i].Name)
		tt.Frame()
	}
}

// trayFinds searches for q.
func trayFinds(q string) func(*testing.T, *panelTestHost, *trayPanel, *ui.Tester) {
	return func(t *testing.T, _ *panelTestHost, _ *trayPanel, tt *ui.Tester) {
		trayClick(t, tt, i18n.T("搜索"))
		tt.Type(q)
		tt.Frame()
	}
}

func trayShowGroups(_ *testing.T, _ *panelTestHost, p *trayPanel, tt *ui.Tester) {
	p.showGroups(true)
	tt.Frame()
}

// trayKeys has the keyboard move to the second row under the current one.
func trayKeys(t *testing.T, h *panelTestHost, p *trayPanel, tt *ui.Tester) {
	trayClick(t, tt, i18n.T("搜索"))
	for range 3 {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
}

func trayDirect(t *testing.T, a *trayAPI) {
	if err := a.SetMode(model.ModeDirect); err != nil {
		t.Fatal(err)
	}
}

func trayMany(_ *testing.T, a *trayAPI) { trayNodes(a, 100) }

// traySnaps are the panel's states (specs/tray-panel §3).
var traySnaps = []traySnap{
	{name: "running"},
	{name: "idle", set: func(_ *testing.T, a *trayAPI) { a.edit = func(st *model.Status) { st.SystemProxy = false } }},
	{name: "stopped", set: trayCore(model.CoreStopped, "", "")},
	{name: "keychain", set: trayNeedsKeychain},
	{name: "windows-keychain", os: "windows", set: trayNeedsKeychain},
	{name: "starting", set: trayCore(model.CoreStarting, "", "")},
	{name: "switching", set: func(_ *testing.T, a *trayAPI) { a.edit = func(st *model.Status) { st.TUNChanging = "on" } }},
	{name: "error-port", set: trayCore(model.CoreError, "端口 7890 被占用（ClashX Pro，PID 5120）。", model.CoreErrorPort),
		prep: func(t *testing.T, _ *panelTestHost, _ *trayPanel, tt *ui.Tester) { trayWait(t, tt, "7891") }},
	{name: "error", set: trayCore(model.CoreError, "配置解析失败：proxies[3]: unsupport proxy type: hysteria3", "")},
	{name: "missing", set: trayCore(model.CoreMissing, "", "")},
	{name: "downloading", set: func(t *testing.T, a *trayAPI) {
		trayCore(model.CoreMissing, "", "")(t, a)
		a.download = model.CoreDownload{Active: true, Phase: "下载", Version: "v1.19.33", Bytes: 12 << 20, Total: 30 << 20}
	}},
	{name: "no-subscription", set: trayNoSubscription},
	{name: "tun-install", prep: trayTaps("TUN 模式")},
	{name: "tun-reinstall", set: func(_ *testing.T, a *trayAPI) { a.SetHelperStale() }, prep: trayTaps("TUN 模式")},
	{name: "tun-outdated", set: func(_ *testing.T, a *trayAPI) { a.SetHelperStale() }},
	{name: "tun-waiting", set: func(_ *testing.T, a *trayAPI) {
		a.SetPermission(perm.Helper, perm.NotAsked, false)
		a.SetWaiting(perm.Helper, true)
	}},
	{name: "tun-refused", set: func(_ *testing.T, a *trayAPI) { a.SetPermission(perm.Helper, perm.Restricted, false) }},
	{name: "agent-request", prep: func(_ *testing.T, h *panelTestHost, _ *trayPanel, _ *ui.Tester) { trayRequests(h, 1) }},
	{name: "agent-requests", prep: func(_ *testing.T, h *panelTestHost, _ *trayPanel, _ *ui.Tester) { trayRequests(h, 3) }},
	{name: "decrypting", set: trayDecrypts},
	{name: "direct", set: trayDirect},
	{name: "long-name", set: trayLongName},
	{name: "search", prep: trayFinds("0")},
	{name: "search-none", prep: trayFinds("zz")},
	{name: "groups", prep: trayShowGroups},
	{name: "auto-group", prep: trayGroupAt(1)},
	{name: "auto-fixed", set: trayAuto(1, false), prep: trayGroupAt(1)},
	{name: "auto-fixed-down", set: trayAuto(1, true), prep: trayGroupAt(1)},
	{name: "load-balance", set: trayBalance, prep: trayGroupAt(1)},
	{name: "testing", set: trayTesting},
	{name: "many-nodes", set: trayMany},
	{name: "keys", set: trayMany, prep: trayKeys},
	{name: "everything", set: trayDecrypts, prep: trayEverything},
	{name: "more-menu", set: func(t *testing.T, a *trayAPI) {
		if err := app.EditSettings(a, func(s *model.Settings) { s.CaptureEnabled = true }); err != nil {
			t.Fatal(err)
		}
	}, prep: trayTaps("更多")},
	{name: "more-commands", prep: trayTaps("更多", "复制终端代理命令")},
	{name: "subscription-menu", prep: trayTaps("切换订阅")},
	{name: "no-subscription-menu", set: trayNoSubscription, prep: trayTaps("更多")},
	{name: "no-subscription-commands", set: trayNoSubscription, prep: trayTaps("更多", "复制终端代理命令")},
	{name: "contrast", pref: ui.Preferences{HighContrast: true}, set: trayDecrypts, prep: trayEverything},
	{name: "contrast-stopped", pref: ui.Preferences{HighContrast: true}, set: trayCore(model.CoreStopped, "", "")},
	{name: "contrast-nodes", pref: ui.Preferences{HighContrast: true}, set: trayMany, prep: trayKeys},
	{name: "large", pref: ui.Preferences{TextScale: 1.5}},
	{name: "larger", pref: ui.Preferences{TextScale: 2}},
	{name: "large-groups", pref: ui.Preferences{TextScale: 2}, prep: trayShowGroups},
	{name: "large-search", pref: ui.Preferences{TextScale: 2}, prep: trayFinds("0")},
	{name: "large-testing", pref: ui.Preferences{TextScale: 2}, set: trayTesting},
	{name: "large-direct", pref: ui.Preferences{TextScale: 2}, set: trayDirect},
	{name: "large-error", pref: ui.Preferences{TextScale: 1.5}, set: trayCore(model.CoreError, "配置解析失败：proxies[3]: unsupport proxy type: hysteria3", "")},
	{name: "large-tun", pref: ui.Preferences{TextScale: 2}, prep: trayTaps("TUN 模式")},
	{name: "windows", os: "windows"},
	{name: "windows-top-menu", os: "windows-top", set: trayNoSubscription, prep: trayTaps("更多")},
	{name: "windows-menu", os: "windows", prep: trayTaps("更多")},
	{name: "linux-no-subscription-menu", os: "linux", set: trayNoSubscription, prep: trayTaps("更多")},
	{name: "windows-no-subscription-menu", os: "windows", set: trayNoSubscription, prep: trayTaps("更多")},
	{name: "windows-stopped-menu", os: "windows", set: trayCore(model.CoreStopped, "", ""), prep: trayTaps("更多")},
	{name: "linux", os: "linux"},
	{name: "linux-stopped", os: "linux", set: trayCore(model.CoreStopped, "", "")},
}

// trayWait draws until the panel shows text.
func trayWait(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !tt.HasText(text); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %q: %q", text, tt.Texts())
		}
		tt.Frame()
	}
}

// open is sh in a window that takes the panel's height, as the flyout does.
func (sh traySnap) open(t *testing.T, dark bool) *ui.Tester {
	t.Helper()
	_, tt := sh.show(t, dark, false)
	return tt
}

// sketch is open for a test of the layout alone: its window is sketched.
func (sh traySnap) sketch(t *testing.T) (*trayPanel, *ui.Tester) {
	t.Helper()
	return sh.show(t, false, true)
}

func (sh traySnap) show(t *testing.T, dark, sketched bool) (*trayPanel, *ui.Tester) {
	t.Helper()
	a := newTrayAPI(t)
	speak(t, a.Fake, i18n.Lang())
	if sh.set != nil {
		sh.set(t, a)
	}
	h := &panelTestHost{api: a, macOS: sh.os == ""}
	p := newTrayPanel(&tray{h: panelHostAdapter{h}}, panelHostAdapter{h})
	switch sh.os {
	case "":
	case "wayland":
		p.setOS("linux")
		p.centered = false
	case "windows-top": // under a taskbar at the top
		p.setOS("windows")
		p.hangs = true
	default:
		p.setOS(sh.os)
	}
	shown := !sketched // it first shows once it is drawn small, as in newSketchTester
	tt := ui.NewTesterWith(func(c *ui.Context) {
		if shown {
			p.View(c)
		}
	}, trayPanelWidth, trayPanelMaxH, ui.TesterOptions{Dark: dark, Preferences: sh.pref})
	if sketched {
		sketch(t, tt)
		shown = true
	}
	tt.SetVibrancy(sh.os == "")
	win := trayFlyout(tt)
	win.fit(t)
	if sh.prep != nil {
		sh.prep(t, h, p, tt)
	}
	win.fit(t)
	pass(tt, time.Second)
	win.fit(t)
	return p, tt
}

// trayPanelH is how high the window of tt is.
func trayPanelH(_ *testing.T, tt *ui.Tester) float32 { _, h := windowSize(tt); return h }

// TestTrayPanelSnapshots goes through the panel's states in each language:
// it fits its window, no text is under a control or cut short, and there is no
// Chinese in the others. With LANFLOW_SNAP_DIR set it writes them there as
// tray-*.png, in light and dark, as TestSnapshots does.
func TestTrayPanelSnapshots(t *testing.T) {
	langs := i18n.Languages
	if lang := snapLang(t); lang != "" {
		langs = []string{lang}
	} else if raceEnabled || (runtime.GOOS == "linux" && os.Getenv("LANFLOW_SNAP_DIR") == "") {
		langs = langs[:1] // the same again, in other words (macOS and Windows check all languages)
	}
	dir, only := os.Getenv("LANFLOW_SNAP_DIR"), os.Getenv("LANFLOW_SNAP_ONLY")
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, sh := range traySnaps {
		if name := "tray-" + sh.name; !strings.Contains(name, only) {
			continue
		}
		for _, lang := range langs {
			t.Run(sh.name+"-"+lang, func(t *testing.T) {
				i18n.SetLang(lang)
				tt := sh.open(t, false)
				noChinese(t, tt, lang)
				trayLaidOut(t, tt)
				if dir == "" || lang != langs[0] && os.Getenv("LANFLOW_SNAP_LANG") == "" {
					return
				}
				writeTraySnap(t, filepath.Join(dir, "tray-"+sh.name+"-light.png"), tt, sh.os == "", false)
				writeTraySnap(t, filepath.Join(dir, "tray-"+sh.name+"-dark.png"), sh.open(t, true), sh.os == "", true)
			})
		}
	}
}

// trayLaidOut checks what is true of the panel in each of its states.
func trayLaidOut(t *testing.T, tt *ui.Tester) {
	t.Helper()
	h := trayPanelH(t, tt)
	if b, ok := tt.AccessByRole(ui.RoleButton, i18n.T("打开 Lanflow")); h > trayPanelMaxH || !ok || b.Bounds.Y+b.Bounds.H > h || b.Bounds.H < 31.9 {
		t.Errorf("the panel is %.0f high, its footer at %+v", h, b.Bounds)
	}
	page := layoutOf(tt)
	var menu ui.Rect // over the rest on purpose
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenu {
			menu = a.Bounds
		}
	}
	for _, sw := range tt.AccessAll() {
		if sw.Role != ui.RoleSwitch || sw.Bounds.H < 1 { // or scrolled out of sight
			continue
		}
		for _, e := range page {
			b := e.box
			if b.X >= menu.X && b.X+b.W <= menu.X+menu.W && b.Y >= menu.Y && b.Y+b.H <= menu.Y+menu.H {
				continue
			}
			if e.text != "" && b.X < sw.Bounds.X+sw.Bounds.W && b.X+b.W > sw.Bounds.X+0.5 && b.Y < sw.Bounds.Y+sw.Bounds.H && b.Y+b.H > sw.Bounds.Y {
				t.Errorf("%v is over the switch %q", e, sw.Name)
			}
		}
	}
	wordsWhole(t, tt)

	// Whole rows of the list, each with a name to read.
	all := tt.AccessAll()
	i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleList })
	if i < 0 || all[i].Bounds.H < 1 { // or scrolled out of sight
		return
	}
	list, named := all[i].Bounds, 0
	for _, a := range all {
		if a.Role != ui.RoleButton && a.Role != ui.RoleListItem || a.Bounds.X > list.X+1 || a.Bounds.Y < list.Y-1 || a.Bounds.Y+a.Bounds.H > list.Y+list.H+1 {
			continue
		}
		for _, e := range page {
			if e.text != "" && strings.HasPrefix(a.Name, e.text) && e.box.Y > a.Bounds.Y && e.box.Y+e.box.H < a.Bounds.Y+a.Bounds.H && e.box.W >= 40 {
				named++
				break
			}
		}
	}
	if named < 2 {
		t.Errorf("%d names show in the list at %+v", named, list)
	}
}

// writeTraySnap writes the panel in tt, as high as it is. Where the window's
// material shows, a plain ground takes its place.
func writeTraySnap(t *testing.T, name string, tt *ui.Tester, material, dark bool) {
	t.Helper()
	panel := tt.Image()
	out := image.NewRGBA(image.Rect(0, 0, trayPanelWidth, int(trayPanelH(t, tt))))
	if material {
		ground := env.TokensFor(dark, false).Track
		draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{ground.R, ground.G, ground.B, 255}), image.Point{}, draw.Src)
	}
	draw.Draw(out, out.Bounds(), panel, image.Point{}, draw.Over)
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
	}
}
