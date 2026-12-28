// Package subs is the 订阅 page (docs/design.md §5.3): the subscription
// table, import (URL, file, drag & drop), update, edit and delete.
package subs

import (
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// Page holds page-local UI state.
type Page struct {
	e *env.Env

	list ui.ListState
	sel  int
	sort ui.SortOrder // column the table is sorted by; zero keeps the store's order

	imp  importDialog
	edit editDialog
	agg  aggEditor // the aggregate subscription editor, shown instead of the table
	raw  rawDialog
	// rawBig: 查看配置 fills the window (its 放大 button), kept for the next one.
	rawBig bool

	// impSeq numbers the imports started (importDialog.session).
	impSeq int
	// editSeq numbers the saves of 编辑订阅 (editDialog.session).
	editSeq int
	// shown: the page is on the screen, where an import's outcome shows
	// without a notification.
	shown bool

	refused env.Refusals // for KeyBanner
	refill  bool         // the list of what is to be entered again is open (refill.go)

	mu        sync.Mutex
	switching string // subscription being switched to
	updating  bool   // 全部更新 running

	// async runs fn off the UI thread; tests make it synchronous.
	async func(fn func())
	// pickFile opens the system file dialog; tests replace it.
	pickFile func() (string, bool)
	// reveal opens a file's folder in the system file manager; tests replace it.
	reveal func(path string)
	// copyText copies once the link can be read; tests replace it.
	copyText func(s string)

	// readClip reads the clipboard for 粘贴, and nothing else does: iOS and
	// Android tell the user of each time.
	readClip func(c *ui.Context) string

	// aggOnly: this is the 聚合订阅 page (NewAggregates), not 订阅.
	aggOnly bool
	// aggSum is what the 聚合订阅 cards show of each spec, read for the
	// list aggSumSig describes; aggSumBusy while a read runs.
	aggSum     map[string]aggSummary
	aggSumSig  string
	aggSumBusy bool

	// refresh is the phone's pull to refresh of the cards (全部更新).
	refresh ui.RefreshState
	// swipes are the phone's cards' swipe states, by subscription ID.
	swipes map[string]*mobile.SwipeState
	// show is the subscription just imported, by its ID: its row comes into
	// view once it is in the list.
	show string
}

// New returns the page.
func New(e *env.Env) *Page {
	p := &Page{e: e, sel: -1}
	p.list.Sort = &p.sort
	p.async = func(fn func()) { go fn() }
	p.reveal, p.copyText = env.RevealInFolder, copyText
	p.readClip = func(c *ui.Context) string { return c.ReadClipboard() }
	p.pickFile = PickFile
	return p
}

// PickFile has the user choose a YAML file to import, in the system's dialog;
// ok is false when they chose none. Not for the UI thread.
func PickFile() (path string, ok bool) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("从文件导入订阅"),
		Filters: []mygo.FileFilter{{Name: i18n.T("YAML 配置"), Extensions: []string{"yaml", "yml"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", false
	}
	return paths[0], true
}

// SetCopy replaces what copies a link that had to be waited for (tests).
func (p *Page) SetCopy(copyText func(s string)) { p.copyText = copyText }

// SetAsync replaces how background work runs (tests run it inline) and
// how a file is picked.
func (p *Page) SetAsync(async func(fn func()), pickFile func() (string, bool)) {
	if async != nil {
		p.async = async
	}
	if pickFile != nil {
		p.pickFile = pickFile
	}
}

// showArg, before a subscription's ID, is the page's argument that brings its
// row into view.
const showArg = "show:"

// toShow returns the place in subs of the subscription just imported, once: -1
// when there is none, or it is not there yet.
func (p *Page) toShow(subs []model.Subscription) int {
	if p.show == "" {
		return -1
	}
	i := slices.IndexFunc(subs, func(s model.Subscription) bool { return s.ID == p.show })
	if i >= 0 {
		p.show = ""
	}
	return i
}

// View draws the whole content area including the header.
func (p *Page) View(c *ui.Context) {
	if p.aggOnly {
		p.aggregatesView(c)
		return
	}
	p.shown = true
	subs := p.listed()
	switching := p.switchingTo()
	switch arg := p.e.Arg(env.Subs); {
	case arg == env.EnterAgain:
		p.refill = true
	case arg == "import-file":
		p.importFile()
	case arg == env.ImportFirst || arg == env.ImportNoLink:
		p.openFirst(arg)
	case arg == "aggregate":
		// The editor lives on the 聚合订阅 page.
		p.e.Navigate(env.Aggregate, "new")
	case strings.HasPrefix(arg, "aggregate:"):
		// "aggregate:<id>": the editor of that aggregate subscription
		// ("aggregate" alone: a new one)
		p.e.Navigate(env.Aggregate, strings.TrimPrefix(arg, "aggregate:"))
	case strings.HasPrefix(arg, showArg):
		p.show = strings.TrimPrefix(arg, showArg)
	default:
		// "import-url", or a deep link's "import-url:<url>[\n<name>]": the
		// dialog opens prefilled; nothing imports by itself (docs/design.md §6.1).
		if u, name, ok := env.ParseImportURL(arg); ok {
			p.openImport()
			if u != "" {
				p.imp.url, p.imp.name = u, name
				p.imp.opened = p.imp.form()
			}
		}
	}

	if p.agg.open {
		p.aggregateView(c)
		return
	}

	if Updatable(subs) && c.Shortcut(ui.Cmd, ui.KeyR) {
		p.updateAll()
	}
	if env.PhoneUI && p.e.Phone {
		p.phoneView(c, subs, switching)
		p.dialogs(c)
		return
	}

	p.e.Kit.Header(c, i18n.T("订阅"), "", func() {
		tools := env.Tools{Buttons: []env.Btn{p.updateButton()}}
		if len(subs) > 0 { // the empty state has its own
			b := p.importButton()
			tools.Primary = &b
		}
		env.HeaderTools(c, tools)
	})
	pad := env.Sizes(c).PagePad
	p.keyBanner(c, env.BannerPlace{Side: pad, Bottom: 14}) // also of what is not a subscription
	if len(subs) == 0 {
		p.empty(c)
	} else {
		ui.Column(c).Grow(1).Basis(0).MinHeight(0).Padding(0, pad, pad, pad).Children(func() {
			p.table(c, subs, switching)
		})
	}
	p.dialogs(c)
}

// Hidden tells the page that it is off the screen.
func (p *Page) Hidden() { p.shown, p.show = false, "" }

// listed returns the subscriptions the page shows, in its order: without
// those deleted that 撤销 can still bring back.
func (p *Page) listed() []model.Subscription {
	return sortSubs(p.kept(p.e.API.Subscriptions()), p.sort)
}

// kept leaves out of subs those deleted that 撤销 can still bring back.
func (p *Page) kept(subs []model.Subscription) []model.Subscription {
	out := make([]model.Subscription, 0, len(subs))
	for _, s := range subs {
		if !p.e.Undoing(undoKey(s.ID)) {
			out = append(out, s)
		}
	}
	return out
}

// switchingTo is the subscription being switched to, "" for none.
func (p *Page) switchingTo() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.switching
}

func (p *Page) setSwitching(id string) {
	p.mu.Lock()
	p.switching = id
	p.mu.Unlock()
}

// Updatable reports whether 全部更新 has any of subs to update: not one from a
// file, which has nowhere to come from again.
func Updatable(subs []model.Subscription) bool {
	return slices.ContainsFunc(subs, func(s model.Subscription) bool { return s.Source == "url" || s.Source == model.SourceAggregate })
}

// updateButton is 全部更新, which counts while it runs.
func (p *Page) updateButton() env.Btn {
	st := p.e.API.Status()
	p.mu.Lock()
	busy := p.updating || st.SubsUpdatingTotal > 0
	p.mu.Unlock()
	b := env.Btn{Icon: "refresh", Label: i18n.T("全部更新"), Busy: busy, Disabled: busy || !Updatable(p.kept(p.e.API.Subscriptions())), OnClick: p.updateAll}
	if !b.Disabled {
		b.Tip = p.e.KeyTip("R")
	}
	if st.SubsUpdatingTotal > 1 {
		b.Label = i18n.Tf("更新中 (%d/%d)…", st.SubsUpdatingDone, st.SubsUpdatingTotal)
	}
	return b
}

// importButton opens the 导入 menu.
func (p *Page) importButton() env.Btn {
	return env.Btn{Icon: "plus", Label: i18n.T("导入"), Menu: p.importMenu}
}

// empty is the page without subscriptions: the ways to get one.
func (p *Page) empty(c *ui.Context) {
	hint := i18n.T("也可以把 .yaml / .yml 文件拖到这个窗口。")
	if p.e.Mobile { // nothing to drag from
		hint = ""
	}
	p.e.Kit.Empty(c, "subs", i18n.T("还没有订阅"), hint, func() {
		env.Button(c, env.Btn{Label: i18n.T("从链接导入"), OnClick: p.openImport})
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("从文件导入"), OnClick: p.importFile})
		env.Button(c, env.Btn{Kind: env.Secondary, Label: i18n.T("新建聚合订阅"), OnClick: func() { p.e.Navigate(env.Aggregate, "new") }})
	})
}

// columns of the subscription table; every data column sorts.
var columns = []ui.TableColumn{
	{Title: "名称", ID: "name", Sortable: true, Fixed: true},
	{Title: "用量", ID: "usage", Sortable: true, Fixed: true},
	{Title: "到期", ID: "expire", Sortable: true, Fixed: true},
	{Title: "更新于", ID: "updated", Sortable: true, Fixed: true},
	{Title: "", ID: "menu", Fixed: true},
}

// The columns' widths: at least these, and more in a wide table, as a share
// of it. 名称 takes what they leave.
const (
	usageWidth, usageShare     = 150, 0.26
	expireWidth, expireShare   = 126, 0.16
	updatedWidth, updatedShare = 118, 0.20
	menuWidth                  = 64
)

// tableHead is the height of the table's header, and tableHeadTouch where
// fingers sort by it.
const (
	tableHead      = 42
	tableHeadTouch = 48
)

// table is the subscriptions in a card as high as they need.
func (p *Page) table(c *ui.Context, subs []model.Subscription, switching string) {
	k, s := env.Tokens(c), env.Sizes(c)
	head := float32(tableHead)
	if env.FormOf(c) != env.FormDesktop {
		head = tableHeadTouch
	}
	// A table's header is 8 units of the theme's spacing high.
	th := *c.Theme()
	th.Spacing, th.Border = head/8, env.Edge(c)
	p.list.Selected, p.list.RowHeight, p.list.SelectionColor = &p.sel, s.SubRow*env.TextScale(c), k.Hover
	p.list.Key = func(i int) any {
		if i < len(subs) {
			return subs[i].ID
		}
		return i
	}
	p.list.Label = func(i int) string {
		if i < len(subs) {
			return subs[i].Name
		}
		return ""
	}
	if i := p.toShow(subs); i >= 0 {
		p.list.ScrollIntoView(i)
	}
	card := env.Card(c)
	card.Height(head + 1 + float32(len(subs))*p.list.RowHeight).Shrink(1).MinHeight(0).Clip()
	room := card.Bounds().W // of the last frame
	card.Children(func() {
		ui.Themed(c, &th).Background(ui.Transparent).Grow(1).Basis(0).MinHeight(0).Children(func() {
			cols := env.I18nColumns(columns)
			scale := env.TextScale(c)
			cols[1].Width = max(usageWidth, room*usageShare)
			cols[2].Width = max(expireWidth*scale, room*expireShare)
			cols[3].Width = max(updatedWidth*scale, room*updatedShare)
			cols[4].Width = menuWidth
			env.TableHead(c, &p.list, nil)
			tbl := ui.Table(c, &p.list, colwidth.Fit(c, cols), len(subs), func(row, col int) {
				if row < len(subs) {
					p.cell(c, subs[row], columns[col].ID, switching, row > 0)
				}
			}).Grow(1).Label(i18n.T("订阅"))
			if tbl.Submitted() && p.sel >= 0 && p.sel < len(subs) {
				p.use(subs[p.sel])
			}
		})
	})
}

// sortSubs returns the subscriptions in the table's order: the store's
// when no column is chosen, else by that column with the current one
// first on ties. Unknown values (no quota, no expiry) sort last.
func sortSubs(subs []model.Subscription, s ui.SortOrder) []model.Subscription {
	out := append([]model.Subscription(nil), subs...)
	if s.Column == "" {
		return out
	}
	// unknown reports whether the column's value is missing for s.
	unknown := func(x model.Subscription) bool {
		switch s.Column {
		case "usage":
			return x.Total <= 0
		case "expire":
			return x.Expire.IsZero()
		case "updated":
			return x.UpdatedAt.IsZero()
		}
		return false
	}
	// less orders a before b ascending; ok=false when they tie.
	less := func(a, b model.Subscription) (lt, ok bool) {
		switch s.Column {
		case "name":
			return a.Name < b.Name, a.Name != b.Name
		case "usage":
			fa, fb := usedFraction(a), usedFraction(b)
			return fa < fb, fa != fb
		case "expire":
			return a.Expire.Before(b.Expire), !a.Expire.Equal(b.Expire)
		default: // "updated"
			return a.UpdatedAt.Before(b.UpdatedAt), !a.UpdatedAt.Equal(b.UpdatedAt)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ua, ub := unknown(a), unknown(b); ua != ub {
			return ub // unknown values last, whatever the direction
		}
		if s.Descending {
			a, b = b, a
		}
		if lt, ok := less(a, b); ok {
			return lt
		}
		return out[i].Current && !out[j].Current
	})
	return out
}

// usedFraction is the share of the quota used.
func usedFraction(s model.Subscription) float64 {
	if s.Total <= 0 {
		return 0
	}
	return float64(s.Upload+s.Download) / float64(s.Total)
}

// cell builds one table cell; col is the column's ID, and line draws the
// line over the row.
func (p *Page) cell(c *ui.Context, s model.Subscription, col, switching string, line bool) {
	k := env.Tokens(c)
	// All of the cell, its padding too, for the row's menu.
	box := ui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).AlignItems(ui.Center).Padding(0, 14)
	env.ContextMenu(c, box, func(m *ui.Menu) { p.rowMenu(c, m, s) })
	if line {
		box.DrawOver(func(p *ui.Painter, r ui.Rect) { p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, k.Hair, 0) })
	}
	box.Children(func() {
		switch col {
		case "name":
			row := ui.Row(c)
			if !s.Current {
				row = env.ClickableRow(c, s.Name).Description(i18n.T("使用此订阅"))
				if row.Clicked() {
					p.use(s)
				}
			}
			row.Gap(12).AlignItems(ui.Center).AlignSelf(ui.Stretch).Shrink(1).MinWidth(0).Children(func() {
				p.currentMark(c, s, switching)
				names(c, s)
			})
		case "usage":
			if s.Total <= 0 {
				env.Text(c, env.TextBody, "—").TextColor(k.Muted)
				return
			}
			usage(c, s)
		case "expire":
			if s.Expire.IsZero() {
				env.Text(c, env.TextBody, "—").TextColor(k.Muted)
				return
			}
			text, col := expiry(c, s)
			if s.Expire.Before(time.Now()) {
				text = i18n.T("已过期")
			}
			env.Num(c, env.TextBody, text).TextColor(col).SingleLine()
		case "updated":
			p.updated(c, s, env.FmtAgo(s.UpdatedAt))
		case "menu":
			ui.Spacer(c)
			p.moreButton(c, s)
		}
	})
}

// moreButton is the ⋯ of a row, or of a phone's card.
func (p *Page) moreButton(c *ui.Context, s model.Subscription) {
	b := env.Button(c, env.Btn{Kind: env.Plain, Icon: "more", IconOnly: true, Label: i18n.Tf("更多 %s", s.Name)}).Shrink(0)
	if env.FormOf(c) == env.FormDesktop {
		b.Tooltip(i18n.T("更多"))
	}
	env.Menu(c, b, func(m *ui.Menu) { p.rowMenu(c, m, s) }, env.MenuOptions{End: true})
}

// markSize is the circle before a name.
const markSize = 22

// currentMark is the circle before a name: ticked for the subscription in
// use, a spinner while it is being switched to.
func (p *Page) currentMark(c *ui.Context, s model.Subscription, switching string) {
	k := env.Tokens(c)
	box := ui.Box(c).Size(markSize, markSize).Shrink(0).Center()
	switch {
	case switching == s.ID:
		box.Children(func() { env.Spinner(c, env.Sizes(c).Icon, i18n.T("切换中")) })
	case s.Current:
		box.Radius(env.RadiusFull).Background(k.Accent).TextColor(k.OnAccent).Label(i18n.T("当前")).
			Children(func() { p.e.Kit.Icon(c, "check", env.Sizes(c).IconInline) })
	default:
		box.Radius(env.RadiusFull).Border(1.5, k.Off).AccessHidden(true)
	}
}

// names is a subscription's name, over where it is from when not a link.
func names(c *ui.Context, s model.Subscription) {
	ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
		env.OneLine(c, env.Text(c, env.TextBodyStrong, s.Name)).MinWidth(0).Tooltip(env.Shown(s.Name))
		from := ""
		switch s.Source {
		case "file":
			from = i18n.T("本地文件")
		case model.SourceAggregate:
			from = i18n.T("聚合订阅|类型")
		}
		if from != "" {
			env.OneLine(c, env.Text(c, env.TextCaption, from)).TextColor(env.Tokens(c).Muted)
		}
	})
}

// How much of its traffic a subscription has used when the bar warns.
const (
	usageHigh = 0.80
	usageFull = 0.95
)

// usage is the traffic used of the quota, over a bar.
func usage(c *ui.Context, s model.Subscription) {
	k := env.Tokens(c)
	frac := min(1, usedFraction(s))
	col := k.Main
	switch {
	case frac >= usageFull:
		col = k.Bad
	case frac >= usageHigh:
		col = k.Warn
	}
	ui.Column(c).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
		env.Num(c, env.TextBodyStrong, usedOf(s)).SingleLine()
		env.Progress(c, frac, i18n.T("已用流量")).FillWidth().TextColor(col)
	})
}

// usedOf is 「32.5 / 200 GB」.
func usedOf(s model.Subscription) string {
	gb := func(b int64) string { return strings.TrimSuffix(env.FmtGB(b), ".0") }
	return gb(s.Upload+s.Download) + " / " + gb(s.Total) + " GB"
}

// expiry is the day a subscription ends, in the color of how soon that is.
func expiry(c *ui.Context, s model.Subscription) (string, ui.Color) {
	k := env.Tokens(c)
	col := k.Text
	switch {
	case s.Expire.Before(time.Now()):
		col = k.BadText
	case time.Until(s.Expire) < 7*24*time.Hour:
		col = k.WarnText
	}
	return env.FmtDate(s.Expire), col
}

// updated says when a subscription was updated, in the words of when, or what
// is wrong with it.
func (p *Page) updated(c *ui.Context, s model.Subscription, when string) {
	k, level := env.Tokens(c), env.TextBody
	if env.FormOf(c) == env.FormPhone {
		level = env.TextCaption
	}
	switch {
	case s.Updating:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			env.Spinner(c, env.Sizes(c).IconInline, i18n.T("更新中"))
			env.OneLine(c, env.Text(c, level, i18n.T("更新中…"))).TextColor(k.Muted)
		})
	case s.LinkLocked: // keyBanner says why
		text := i18n.T("需要重新输入链接")
		if p.e.API.Unreadable().Reason == model.UnreadableWaiting {
			text = i18n.T("链接暂时读不到")
		}
		env.Text(c, env.TextCaption, text).TextColor(k.WarnText)
	case p.sourcesLocked(s):
		env.Text(c, env.TextCaption, i18n.T("来源读不到")).TextColor(k.WarnText)
	case s.NeedsURL:
		// From lanflow.yaml with a keychain reference this machine
		// does not have (docs/config-sync.md): 编辑 asks for the link.
		env.Text(c, env.TextCaption, i18n.T("需要重新输入链接")).TextColor(k.WarnText).Tooltip(p.needsURLTip())
	case s.LastError != "":
		env.Tag(c, i18n.T("更新失败"), "orange").Tooltip(s.LastError)
	case when != "":
		env.OneLine(c, env.Num(c, level, when)).TextColor(k.Muted)
	}
}

// needsURLTip says why the link has to be entered again.
func (p *Page) needsURLTip() string {
	if !p.e.Windows {
		return i18n.T("这个订阅来自配置同步，本机的安全存储里没有它的链接。请在「编辑」中重新输入订阅链接。")
	}
	return i18n.T("这个订阅来自配置同步，本机凭据管理器里没有它的链接。请在「编辑」中重新输入订阅链接。")
}

// importMenu is the 导入 menu: from a link, from a file, a new aggregate
// subscription.
func (p *Page) importMenu(c *ui.Context, m *ui.Menu) {
	if env.Item(m, i18n.T("从链接导入…")).Chosen() {
		p.openImport()
	}
	if env.Item(m, i18n.T("从文件导入…")).Chosen() {
		p.importFile()
	}
	m.Separator()
	if env.Item(m, i18n.T("新建聚合订阅…")).Chosen() {
		p.e.Navigate(env.Aggregate, "new")
	}
}

// openEdit opens the editor of a subscription: the aggregate editor for
// an aggregate one, else the 编辑 dialog.
func (p *Page) openEdit(sub model.Subscription) {
	if sub.Source == model.SourceAggregate {
		p.e.Navigate(env.Aggregate, sub.ID)
		return
	}
	if sub.LinkLocked {
		p.reading("edit:"+sub.ID, sub.ID, p.showEdit, p.showEdit)
		return
	}
	p.showEdit(sub)
}

// showEdit opens the 编辑 dialog.
func (p *Page) showEdit(sub model.Subscription) {
	p.edit = editDialog{open: true, id: sub.ID, name: sub.Name, url: sub.URL, isURL: sub.Source == "url",
		auto: autoIndex(sub.AutoUpdateHours), ua: sub.UserAgent, viaProxy: sub.ViaProxy, timeout: timeoutText(sub.TimeoutSec)}
	p.edit.opened = p.edit.form()
}

// rowMenu is the menu of a row, or of a phone's card.
func (p *Page) rowMenu(c *ui.Context, m *ui.Menu, s model.Subscription) {
	sub := s
	if env.Item(m, i18n.T("使用此订阅")).Disabled(sub.Current).Chosen() {
		p.use(sub)
	}
	if p.e.CanUpdate(sub) && env.Item(m, i18n.T("更新")).Disabled(sub.Updating).Chosen() {
		p.update(sub)
	}
	m.Separator()
	if sub.Source == model.SourceAggregate {
		if env.Item(m, i18n.T("编辑聚合…")).Chosen() {
			p.openEdit(sub)
		}
	} else if env.Item(m, i18n.T("编辑…")).Chosen() {
		p.openEdit(sub)
	}
	if env.Item(m, i18n.T("编辑覆写…")).Chosen() {
		p.e.Navigate(env.Settings, "override:"+sub.ID)
	}
	if env.Item(m, i18n.T("查看配置")).Chosen() {
		p.openRaw(sub)
	}
	if env.Item(m, i18n.T("复制链接")).Disabled(sub.Source != "url" || sub.NeedsURL && !p.linkWaits(sub)).Chosen() {
		if !sub.LinkLocked {
			c.WriteClipboard(sub.URL)
			p.e.Toast(i18n.T("已复制"), false)
			return
		}
		p.reading("copy:"+sub.ID, sub.ID, func(sub model.Subscription) {
			p.copyText(sub.URL)
			p.e.Toast(i18n.T("已复制"), false)
		}, nil)
	}
	if sub.HomePage != "" && env.Item(m, i18n.T("打开官网")).Tooltip(sub.HomePage).Chosen() {
		_ = mygo.Shell.OpenExternal(sub.HomePage)
	}
	if !p.e.Mobile { // no file manager to show it in
		show := i18n.T("在资源管理器中显示")
		switch {
		case p.e.Mac:
			show = i18n.T("在访达中显示")
		case p.e.Linux:
			show = i18n.T("在文件管理器中显示")
		}
		revealPath := subRevealPath(sub, p.e.API.ConfigDir())
		if env.Item(m, show).Disabled(revealPath == "").Chosen() {
			p.reveal(revealPath)
		}
	}
	p.deleteItem(m, sub)
}

// deleteItem ends a subscription's menu with 删除, which the only one there
// is does not have.
func (p *Page) deleteItem(m *ui.Menu, s model.Subscription) {
	label := i18n.T("删除")
	del := env.DeleteItem(m, label)
	switch {
	case p.only():
		env.Explain(del, label, i18n.T("这是唯一的订阅")).Disabled(true)
	case p.held(s):
		del.Disabled(true)
	}
	if del.Chosen() {
		p.askDelete(s)
	}
}

// held reports whether s is being switched to or away from: it cannot be
// deleted until that is over.
func (p *Page) held(s model.Subscription) bool {
	to := p.switchingTo()
	return to != "" && (s.Current || s.ID == to)
}

// only reports whether there is a single subscription, which stays.
func (p *Page) only() bool { return len(p.kept(p.e.API.Subscriptions())) < 2 }

// undoKey names a subscription whose deletion can be taken back.
func undoKey(id string) string { return "sub:" + id }

// AskDelete deletes the subscription with that ID, as the ⋯ menu's 删除.
func (p *Page) AskDelete(id string) {
	for _, s := range p.e.API.Subscriptions() {
		if s.ID == id {
			p.askDelete(s)
			return
		}
	}
}

// askDelete deletes a subscription, which 撤销 brings back. The one in use
// makes place for the next in the list first, or the one before it; where
// that cannot be used, nothing is deleted. The only one stays.
func (p *Page) askDelete(s model.Subscription) {
	if p.only() || p.held(s) {
		return
	}
	if !s.Current {
		p.undoable(s, nil)
		return
	}
	next := p.neighbour(s.ID)
	p.switchTo(next, func() { p.undoable(s, func() { p.switchTo(s.ID, nil) }) })
}

func (p *Page) undoable(s model.Subscription, revert func()) {
	p.e.Undoable(env.Undo{
		Key:    undoKey(s.ID),
		Title:  i18n.Tf("已删除「%s」", s.Name),
		Commit: func() error { return p.e.API.DeleteSubscription(s.ID) },
		Revert: revert,
	})
}

// neighbour is the subscription after id in the page's list, or before it
// when it is the last.
func (p *Page) neighbour(id string) string {
	subs := p.listed()
	for i, s := range subs {
		switch {
		case s.ID != id:
		case i+1 < len(subs):
			return subs[i+1].ID
		case i > 0:
			return subs[i-1].ID
		}
	}
	return ""
}

// switchTo uses the subscription id, with a spinner on its row meanwhile,
// and then calls done (nil for none), unless it could not be used.
func (p *Page) switchTo(id string, done func()) {
	p.e.WithKey(env.KeyWork{Name: "use", Do: func() error { return p.e.API.UseSubscription(id) }, Busy: func(on bool) {
		p.setSwitching("")
		if on {
			p.setSwitching(id)
		}
	}, Refused: p.refuses("use"), Done: func(err error) {
		title := i18n.T("订阅没有切换")
		if p.e.API.Status().CurrentSubscription == id { // the first one: only the core did not start
			title = i18n.T("内核没有启动")
		}
		p.e.Ended(title, done)(err)
	}})
}

// update re-downloads a link subscription or re-reads a file one. A
// validation failure is reported by the service as the §6.3 dialog, so it
// is not toasted again.
func (p *Page) update(s model.Subscription) {
	p.e.FlushUndo()
	name := "update:" + s.ID
	p.e.WithKey(env.KeyWork{Name: name, Failed: i18n.Tf("「%s」没有更新", s.Name), Refused: p.refuses(name), Do: func() error {
		err := p.e.API.UpdateSubscription(s.ID)
		if errors.Is(err, app.ErrInvalidConfig) {
			return nil
		}
		return err
	}})
}

// use switches to a subscription, one at a time.
func (p *Page) use(s model.Subscription) {
	if s.Current || p.switchingTo() != "" {
		return
	}
	p.e.FlushUndo()
	p.switchTo(s.ID, nil)
}

func (p *Page) updateAll() {
	p.mu.Lock()
	if p.updating {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.e.FlushUndo()
	p.e.WithKey(env.KeyWork{Name: "update-all", Do: p.e.API.UpdateAllSubscriptions, Failed: i18n.T("有订阅没有更新"), Refused: p.refuses("update-all"), Busy: func(on bool) {
		p.mu.Lock()
		p.updating = on
		p.mu.Unlock()
	}})
}

// importFile picks a YAML file and imports it.
func (p *Page) importFile() {
	first := !p.e.API.Status().HasSubscriptions
	p.e.FlushUndo()
	p.async(func() {
		path, ok := p.pickFile()
		if !ok {
			return
		}
		var r Imported
		p.e.OnUI(func() {
			p.e.WithKey(env.KeyWork{Do: func() (err error) {
				r, err = ImportFile(p.e, path, first)
				p.e.UsedTemp(path, err)
				return err
			}, Refused: func(err error, again func()) { p.e.NoteRefused("import:"+path, err, again) }, Done: func(err error) { ToastFile(p.e, path, r, err, p.shown) }})
		})
	})
}

// Imported is an import that succeeded: the subscription is there, whatever
// became of the core.
type Imported struct {
	Sub model.Subscription
	// Started: the core runs, started for the first subscription. When it
	// does not and StartErr is nil, the user cancelled the start, or none was
	// due: there were subscriptions before.
	Started bool
	// StartErr is why the core does not run, though it was started for this
	// subscription.
	StartErr error
}

// NotStarted is the card of StartErr.
func (r Imported) NotStarted() env.Note { return importedNotStarted(r.Sub.Name, r.StartErr) }

// Link is a subscription link to import.
type Link struct {
	URL       string
	Name      string // "" for the name the subscription gives
	UserAgent string // "" for the default
	ViaProxy  bool   // download it through the proxy
	Use       bool   // use it at once; the first one is used anyway
}

// CheckLink returns what is wrong with a subscription link as typed or
// pasted, nil when it can be imported.
func CheckLink(url string) error {
	if !isURL(url) {
		return errors.New(i18n.T("链接须以 http:// 或 https:// 开头。"))
	}
	return nil
}

// ImportLink downloads a subscription, checks it and saves it. The first
// subscription ever is used and, but on a phone, the core is started right
// away (docs/design.md §8.1 首次启动). The error is why nothing was imported; a
// core that then does not start is no error (Imported.StartErr). Not for the
// UI thread.
func ImportLink(e *env.Env, l Link) (Imported, error) {
	api := e.API
	if err := CheckLink(l.URL); err != nil {
		return Imported{}, err
	}
	return importSub(e, !api.Status().HasSubscriptions, func() (model.Subscription, error) {
		return api.ImportSubscriptionURL(strings.TrimSpace(l.URL), strings.TrimSpace(l.Name), strings.TrimSpace(l.UserAgent), l.ViaProxy, l.Use)
	})
}

// ImportFile imports a YAML file as a subscription, as ImportLink does a
// link; first tells that there was none before, for the first of several
// files imported at once.
func ImportFile(e *env.Env, path string, first bool) (Imported, error) {
	return importSub(e, first, func() (model.Subscription, error) { return e.API.ImportSubscriptionFile(path, first) })
}

// importSub adds a subscription and, when it is the first, starts the core. On
// a phone that is the VPN, which only connecting starts
// (specs/permission-on-use/spec.md §3.2).
func importSub(e *env.Env, first bool, add func() (model.Subscription, error)) (Imported, error) {
	api := e.API
	before := api.Status()
	// Whether the service started the core for it already.
	var started atomic.Bool
	off := api.OnChange(func(t app.Topic) {
		if t == app.TopicStatus && api.Status().Core == model.CoreStarting {
			started.Store(true)
		}
	})
	sub, err := add()
	off()
	if err != nil {
		return Imported{}, err
	}
	r := Imported{Sub: sub}
	switch {
	case e.Mobile:
	case first:
		r.Started, r.StartErr = startFirst(e, before, started.Load())
	default:
		r.StartErr = coreNotStarted(api, before, sub.ID)
	}
	return r, nil
}

// importedNotStarted says that the subscription name is in but the core does
// not run, for err. The service's error starts by saying that too: it is said
// once.
func importedNotStarted(name string, err error) env.Note {
	words, _, _ := strings.Cut(i18n.T("内核启动失败：%v。可在「日志」中查看详情，或重新启动。"), "%v")
	n := env.Failure(i18n.Tf("已导入 %s，但内核没有启动", name), err)
	n.Detail = strings.TrimPrefix(n.Detail, words)
	return n
}

// coreNotStarted is the error of the core that the service started with the
// subscription id, just saved, because there was none in use before (manual
// nodes only, or a first aggregate); nil when it runs or was left alone.
// The service reports no error then: the subscription is saved and in use.
func coreNotStarted(api app.API, before model.Status, id string) error {
	st := api.Status()
	if before.CurrentSubscription != "" || st.CurrentSubscription != id {
		return nil
	}
	switch st.Core {
	case model.CoreError:
		return errors.New(st.CoreError)
	case model.CoreMissing:
		return errors.New(i18n.T("未找到内核文件"))
	}
	return nil
}

// startFirst starts the core for the first subscription, just imported, and
// reports whether it runs; before is the status before the import. The
// import has started it already: StartCore would then restart a core that
// runs. When that start (tried) failed, or the user cancelled it, it is not
// tried again. A start cancelled is no error, nor is one that waits for the
// keychain: the user is asked about that.
func startFirst(e *env.Env, before model.Status, tried bool) (running bool, err error) {
	api := e.API
	switch st := api.Status(); {
	case st.Core == model.CoreRunning:
		return true, nil
	case st.Core == model.CoreError && (tried || before.Core != model.CoreError):
		return false, errors.New(st.CoreError)
	case tried && st.Core == model.CoreStopped && !st.NeedsKeychain:
		return false, nil
	}
	if err := e.StartCore(nil); err != nil {
		return false, err
	}
	return api.Status().Core == model.CoreRunning, nil
}

// ToastFile says what became of ImportFile: why it failed, 「已导入并启动」 for
// the first subscription, else 「已导入 <file>」, unless shown: the 订阅 page is
// on the screen, and its list shows that already, scrolled to the new row.
func ToastFile(e *env.Env, path string, r Imported, err error, shown bool) {
	switch {
	case err != nil:
		e.Failed(i18n.T("文件没有导入"), err)
	case r.StartErr != nil:
		e.Note(r.NotStarted())
	case r.Started:
		e.Toast(i18n.T("已导入并启动"), false)
	case !shown:
		e.Toast(i18n.Tf("已导入 %s", filepath.Base(path)), false)
	}
	if err == nil && shown {
		e.Navigate(env.Subs, showArg+r.Sub.ID)
	}
}

// subRevealPath returns the file to reveal in the system file manager for sub:
// the imported source file when present, otherwise the downloaded/stored YAML
// under <ConfigDir>/profiles/<id>.yaml (for URL and aggregate subscriptions).
func subRevealPath(sub model.Subscription, configDir string) string {
	if sub.FilePath != "" {
		return sub.FilePath
	}
	if sub.ID == "" || sub.NeedsURL || configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "profiles", sub.ID+".yaml")
}

// isURL reports whether s looks like a subscription link.
func isURL(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// Topics are the service topics this page's view reads; the shell
// rebuilds it only for these (and its own).
func (p *Page) Topics() []app.Topic {
	return []app.Topic{app.TopicStatus, app.TopicSubs, app.TopicPerms}
}
