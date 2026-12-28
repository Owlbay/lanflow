package env

// The list to choose from where there are more choices than a menu is for, or
// who knows how many, as nodes and groups (specs/dialogs §2): with a search
// field. It opens out of its row on a computer and a tablet. On a phone it is
// the next layer of the dialog its row is in, or a sheet over a page.

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
)

// PickItem is one of the choices.
type PickItem struct {
	Value string // what choosing it gives; Label if empty
	Label string
	Code  string // a country's code, for its flag before it, or a tile with the code; a search finds it too
	Note  string // at its end: a node's delay
	Tone  string // the color of Note (ToneOf); gray if empty
}

func (it *PickItem) value() string {
	if it.Value != "" {
		return it.Value
	}
	return it.Label
}

// PickOptions are what a Pick offers.
type PickOptions struct {
	Title  string // a phone's title, and the list's name: 「选择节点」
	Search string // what the search field says: 「搜索节点」; 搜索 if empty
	Items  []PickItem

	// One of the two: Value is the choice, and choosing closes the list. Values
	// are the choices of a list that lets several be chosen, which stays open:
	// each counts at once, and a new one goes last. Give it a field of the
	// page's own, not a copy: pulled down, a phone's sheet closes with all of
	// the dialog, and Changed no longer tells of what was chosen in it.
	Value  *string
	Values *[]string
}

func (o *PickOptions) has(v string) bool {
	if o.Values != nil {
		return slices.Contains(*o.Values, v)
	}
	return o.Value != nil && *o.Value == v
}

// choices are what is chosen, and set chooses v.
func (o *PickOptions) choices() []string {
	switch {
	case o.Values != nil:
		return slices.Clone(*o.Values)
	case o.Value != nil:
		return []string{*o.Value}
	}
	return nil
}

func (o *PickOptions) set(v []string) {
	switch {
	case o.Values != nil:
		*o.Values = slices.Clone(v)
	case o.Value != nil && len(v) > 0:
		*o.Value = v[0]
	}
}

const (
	pickPad    = 8
	pickGap    = 6 // from its row, and between its parts
	pickRow    = 52
	pickHeight = 264                    // of the rows, at most, where the list opens out of its row
	pickTap    = 150 * time.Millisecond // longer than MyGo waits for a finger to scroll
	pickRoom   = 160                    // the least height it has, whatever is over and under its row
)

// pickWidth is how wide the list is where it opens out of its row.
var pickWidth = [3]float32{FormDesktop: 300, FormTablet: 340}

// pickKey keys what is built for the list of a trigger.
type pickKey struct {
	trigger uint64
	part    string
}

// picking is the list of the window that is open: one at a time.
type picking struct {
	trigger uint64 // what opened it; 0 for none
	opened  time.Time
	inside  bool        // the focus is in it
	o       PickOptions // as its trigger was built last
	in      *bool       // the dialog it is the next layer of (its open); nil elsewhere

	query string
	at    pickAt // the item the keys are on, wherever it goes
	sel   int    // its row in this build; -1 for none
	rows  []pickAt
	since time.Time // rows are others than before; zero for since the list opened
	list  ui.ListState
	tall  float32 // how high all the rows are together, before anything is searched for

	// A layer takes the place of its trigger, which learns once it is back, owed,
	// of what was chosen, and then gets the focus. Meanwhile the choice is kept
	// here, where o points: the page's own is what its model says in every build.
	owed  uint64
	was   []string // the choices as the list opened
	one   string
	more  []string
	page  PickOptions // as the trigger gave them
	focus uint64
	soon  bool // focus waits for the next build

	host *bool // the dialog being built, if a list can be its next layer
}

// pickAt tells an item from the others while they come, go and move: by its
// value, and which it is of those with the same.
type pickAt struct {
	value string
	nth   int
}

// places are those of the items that show.
func (o *PickOptions) places(shown []int) []pickAt {
	all, seen := make([]pickAt, len(shown)), make(map[string]int, len(shown))
	for i, n := range shown {
		v := o.Items[n].value()
		all[i] = pickAt{v, seen[v]}
		seen[v]++
	}
	return all
}

func pickingOf(c *ui.Context) *picking {
	type key struct{}
	return ui.Local(c.Root(), key{}, func() picking { return picking{sel: -1} })
}

// pickHeld closes the list of a trigger once what holds it is gone: a layer,
// with its dialog, and any other list with the trigger.
type pickHeld struct {
	st    *picking
	id    uint64
	layer bool
}

func (p *pickHeld) Close() error {
	st := p.st
	if st.trigger == p.id && p.layer == (st.in != nil) {
		st.trigger, st.in = 0, nil
	}
	// The trigger was not there again where the layer was, or not for long: what
	// it did not take is not for when it comes back some day.
	if p.layer && st.owed == p.id {
		st.owed, st.focus, st.soon = 0, 0, false
	}
	if !p.layer && st.focus == p.id && !st.soon {
		st.focus = 0
	}
	return nil
}

// with reports whether the list is that of the trigger id, or was and has yet
// to give it the focus back, and before that what was chosen.
func (st *picking) with(id uint64) bool { return st.trigger == id || st.focus == id }

// Pick has trigger, a button or a row that shows the choice, open a list to
// choose from with a search field. Changed on trigger, which it returns, tells
// of a new choice, as for Select; the page has nothing else to do: the list
// opens with a click, Enter, Space or ↓, closes by itself, and gives the focus
// back to trigger. Give trigger its key before, and call Pick in every build.
//
//	row := env.Button(c.Key("exit"), env.Btn{Kind: env.Secondary, OnCard: true, Chevron: true, Label: p.exit})
//	if env.Pick(c, row, env.PickOptions{Title: i18n.T("选择节点"), Items: nodes, Value: &p.exit}).Changed() { … }
func Pick(c *ui.Context, trigger ui.Element, o PickOptions) ui.Element {
	return pick(c, trigger, trigger.Clicked(), o)
}

// pick is Pick for a trigger that says by itself when it was pressed.
func pick(c *ui.Context, trigger ui.Element, pressed bool, o PickOptions) ui.Element {
	st, id := pickingOf(c), trigger.ID()
	ui.Local(trigger, "pick", func() pickHeld { return pickHeld{st: st, id: id} })
	if st.owed == id {
		if v := st.kept(&o); st.moved() {
			o.set(v)
			if (o.Values != nil || len(v) > 0) && !slices.Equal(v, st.was) {
				trigger.SetChanged()
			}
		}
		st.owed = 0
		c.Invalidate() // trigger is built with the choice before
	}
	if st.focus == id {
		// A dialog gives the focus to its panel in the build another layer
		// comes in.
		if st.soon {
			st.soon = false
			c.Invalidate()
		} else {
			st.focus = 0
			trigger.Focus()
		}
	}
	open := st.trigger == id
	trigger.Role(ui.RolePopUpButton).HasPopup(ui.PopupListBox)
	if pressed || !open && trigger.Shortcut(0, ui.KeyDown) {
		if open = !open; open {
			st.begin(c, id, o)
		} else {
			st.trigger = 0
		}
		c.Invalidate()
	}
	trigger.Expanded(open)
	if list := (floating{id, true}); open && st.in == nil && !sheets(c) || floatPressOf(c).pressed(list) {
		// A press beside it closes it and nothing else, as with a menu.
		ui.Overlay(c, func() { floatBack(c, list) })
	}
	switch {
	case !open, st.in != nil:
	case sheets(c):
		st.o = o
		st.sheet(c, trigger)
	default:
		st.o = o
		st.popover(c, trigger)
	}
	return trigger
}

// begin opens the list of the trigger id.
func (st *picking) begin(c *ui.Context, id uint64, o PickOptions) {
	*st = picking{trigger: id, opened: c.Now(), o: o, was: o.choices(), sel: -1, host: st.host}
	if sheets(c) && st.host != nil {
		st.in, st.page = st.host, o
		st.o.Items = slices.Clone(o.Items) // the page may fill the same slice anew
		switch {
		case o.Values != nil:
			st.more, st.o.Values = slices.Clone(*o.Values), &st.more
		case o.Value != nil:
			st.one, st.o.Value = *o.Value, &st.one
		}
	}
	if o.Values != nil {
		return
	}
	if at := slices.IndexFunc(o.Items, func(it PickItem) bool { return o.has(it.value()) }); at >= 0 {
		st.list.ScrollTo(at, ui.Center)
		if FormOf(c) == FormDesktop { // where the keys are at hand
			st.sel, st.at = at, pickAt{value: o.Items[at].value()}
		}
	}
}

// PickSheet reports whether the list of a Pick covers a phone's page.
func PickSheet(c *ui.Context) bool { return sheets(c) && pickingOf(c).trigger != 0 }

// moved reports whether other than what was chosen as the list opened is.
func (st *picking) moved() bool { return !slices.Equal(st.was, st.o.choices()) }

// kept are the choices to go back to the page, but for new ones of items that o,
// which has those of now, is without. Nothing is left of a single one: the page
// keeps its own.
func (st *picking) kept(o *PickOptions) []string {
	return slices.DeleteFunc(st.o.choices(), func(v string) bool {
		return !slices.Contains(st.was, v) && !slices.ContainsFunc(o.Items, func(it PickItem) bool { return it.value() == v })
	})
}

// popover shows the list out of trigger, whose start it lines up with, or the
// end of a row wider than it: the choice shows there.
func (st *picking) popover(c *ui.Context, trigger ui.Element) {
	k, s, form := Tokens(c), Sizes(c), FormOf(c)
	open := true
	w, h := c.Size()
	top, _, bottom, _ := c.SafeArea()
	b := trigger.Bounds()
	above, below := b.Y-top-pickGap-menuEdge, h-bottom-b.Y-b.H-pickGap-menuEdge
	at, self := ui.AnchorBottomStart, ui.AnchorTopStart
	wide := min(pickWidth[form], w-2*menuEdge)
	end := b.W > wide
	if end {
		at, self = ui.AnchorBottomEnd, ui.AnchorTopEnd
	}
	margin := [2]float32{pickGap, 0}
	if up := below < pickHeight+s.Control+2*pickPad+pickGap && above > below; up {
		below = above
		margin = [2]float32{0, pickGap}
		at, self = ui.AnchorTopStart, ui.AnchorBottomStart
		if end {
			at, self = ui.AnchorTopEnd, ui.AnchorBottomEnd
		}
	}
	p := ui.PopoverBase(c, trigger, &open, func(p ui.Element) {
		Elevate(c, p.Radius(s.MenuRadius).Background(k.Float).TextColor(k.Text), ElevPopup)
		p.AttachTo(trigger, at, self).AttachEdgeMargin(menuEdge).AttachedOrigin().Margin(margin[0], 0, margin[1], 0).
			Label(st.o.Title).Padding(pickPad).Gap(pickGap).Width(wide).MaxHeight(max(below, pickRoom))
		p.Transition(ui.ElementTransition{
			Duration: MotionMenu.Duration, Ease: ui.EaseOut, Position: true,
			Enter: &ui.Motion{Scale: MenuScale}, Exit: &ui.Motion{Scale: MenuScale},
		})
		if st.pane(c, true, false, func() { trigger.SetChanged() }) {
			open = false
			trigger.Focus() // which a row did not take as it was pressed
		}
		// Tab went on to what is after trigger. A field may still get the focus
		// back that the press on trigger took from it.
		if p.FocusLeft() && st.inside {
			open = false
		}
		st.inside = p.FocusWithin()
	})
	if p.Dismissed() {
		trigger.Focus()
	}
	if !open {
		st.trigger = 0
		c.Invalidate()
	}
}

// sheet shows the list in a sheet of its own over a phone's page.
func (st *picking) sheet(c *ui.Context, trigger ui.Element) {
	open := true
	// The second of two taps on trigger was not meant for a row coming up.
	soon := c.Now().Sub(st.opened) < MotionSheetIn.Duration
	Dialog(c.Key(pickKey{st.trigger, "sheet"}), &open, DialogOptions{Title: st.o.Title, fieldFirst: true}, func() {
		if st.pane(c, false, soon, func() { trigger.SetChanged() }) {
			open = false
		}
	}, nil)
	if !open {
		trigger.Focus()
		st.trigger = 0
		c.Invalidate()
	}
}

// pickLayer has the list opened from a row of a phone's dialog take its place
// as the dialog's next layer. An open Dialog calls it first thing.
func pickLayer(c *ui.Context, open *bool, o DialogOptions, body, footer func()) (DialogOptions, func(), func()) {
	st := pickingOf(c)
	if st.trigger == 0 || st.in != open {
		inside := func(fn func()) func() {
			if fn == nil {
				return nil
			}
			return func() {
				defer func(was *bool) { st.host = was }(st.host)
				st.host = open
				fn()
			}
		}
		return o, inside(body), inside(footer)
	}
	id := st.trigger // once back it is none, in what is left of the build
	back := func() {
		st.owed, st.focus, st.soon = id, id, true
		st.trigger, st.in = 0, nil
		c.Invalidate()
	}
	// The page does not know yet of what is chosen in a form.
	next := DialogOptions{Title: st.o.Title, Width: o.Width, Layer: o.Layer + 1, Back: back, fieldFirst: true,
		Unsaved: o.Unsaved || o.OK != nil && st.moved()}
	return next, func() {
		held := ui.Box(c.Key(pickKey{id, "held"})).Absolute()
		ui.Local(held, "pick", func() pickHeld { return pickHeld{st: st, id: id, layer: true} })
		if st.pane(c, false, false, func() {
			if st.o.Values != nil { // one goes back with the layer
				st.page.set(st.o.choices())
			}
		}) {
			back()
		}
	}, nil
}

// pane is the search field and the rows under it, and reports whether the list
// is done with. It tells of a choice through changed. Too soon, no row takes a
// click.
func (st *picking) pane(c *ui.Context, float, soon bool, changed func()) (done bool) {
	k, o, mouse := Tokens(c), &st.o, FormOf(c) == FormDesktop
	pane := ui.Column(c.Key(pickKey{st.trigger, "pane"})).MinHeight(0).Shrink(1).Gap(NoteActionGap)
	if float {
		pane.Gap(pickGap)
	}
	lifted := dialogLift{}
	if f := *frameOf(c); f != nil && !float {
		lifted = f.lift
		pane.PassThrough() // to the buttons at the field's sides
	}
	pane.Margin(-lifted.up, 0, 0, 0).Children(func() {
		hint := o.Search
		if hint == "" {
			hint = i18n.T("搜索")
		}
		field := SearchBox(c.Key("search"), &st.query, hint).AlignSelf(ui.Stretch).Shrink(0).Background(k.FloatSunk).NoShadow().
			Margin(0, lifted.right, 0, lifted.left)
		// Elsewhere it would bring the keyboard over the rows. One that is up
		// already would go on typing into the field the list is over.
		if mouse || float && c.FocusTakesText() {
			field.AutoFocus()
		}
		if !mouse {
			noEditMenuOver(c, field, st.query)
		}
		shown := o.match(st.query)
		places := o.places(shown)
		if !slices.Equal(places, st.rows) {
			if st.rows != nil {
				st.since = c.Now()
			}
			st.rows = places
		}
		moved := c.Now().Sub(st.since) < pickTap
		goTo := func(i int) {
			if st.sel = i; i >= 0 {
				st.at = places[i]
			}
		}
		if st.sel >= 0 {
			st.sel = slices.Index(places, st.at)
		}
		if field.Changed() {
			goTo(-1)
			if strings.TrimSpace(st.query) != "" {
				st.list.ScrollTo(0, ui.Start)
				// A finger may mean but to be rid of the keyboard with its Enter.
				if mouse && len(shown) > 0 {
					goTo(0)
				}
			}
		}
		choose := func(i int) {
			done = o.choose(o.Items[shown[i]].value(), changed)
			if st.sel >= 0 {
				goTo(i) // the keys go on from there
			}
			c.Invalidate()
		}
		move := func(by int) {
			if len(shown) == 0 {
				return
			}
			goTo(max(0, min(st.sel+by, len(shown)-1)))
			st.list.ScrollIntoView(st.sel)
			c.Announce(o.Items[shown[st.sel]].says(o)) // the focus stays in the field
			c.Invalidate()
		}
		if pane.Shortcut(0, ui.KeyDown) {
			move(1)
		}
		if pane.Shortcut(0, ui.KeyUp) {
			move(-1)
		}
		// The rows take the focus from the field for the keyboard to go.
		box := ui.Column(c.Key("box")).MinHeight(0).Shrink(1)
		if !mouse {
			box.Focusable().TabStop(false).FocusRing(false)
		}
		enter := field.Submitted() || !mouse && box.Focused() && box.Shortcut(0, ui.KeyEnter)
		switch {
		case !enter || c.ShortcutRepeated():
		case st.sel < 0:
			if !mouse {
				box.Focus()
			}
		default:
			choose(st.sel)
			if !done {
				c.Announce(o.Items[shown[st.sel]].says(o))
			}
		}

		// As high as all of them need, or there is room for just now, whatever is
		// searched for: the field stays where it is under the finger, and so does
		// the sheet.
		if float {
			box.MaxHeight(pickHeight)
		}
		all := strings.TrimSpace(st.query) == ""
		if !all && st.tall > 0 {
			box.Height(st.tall)
		}
		box.Children(func() {
			if len(shown) == 0 {
				Text(c, TextBody, i18n.T("没有找到匹配的结果")).TextColor(k.Muted).TextAlign(ui.Center).Padding(24, 16).Role(ui.RoleStatus)
				return
			}
			role := ui.RoleRadioGroup
			if o.Values != nil {
				role = ui.RoleGroup
			}
			st.list.Key = func(i int) any { return places[i] }
			rows := func(ground ui.Color, item, radius float32) {
				list := ui.List(c.Key("rows"), &st.list, len(shown), func(i int) {
					row := st.row(c, &o.Items[shown[i]], i, float).PositionInSet(i+1, len(shown))
					if pressed := meant(row, moved); !early(row, soon) && pressed {
						choose(i)
					}
				})
				list.MinHeight(0).Shrink(1).FillWidth().Role(role).Label(o.Title)
				if lifted.up > 0 { // it has little more than a row
					item = 0
				}
				if at := menuMore(list, ground, item, 0, radius); all {
					st.tall = box.LayoutBounds().H + at.MaxY
				}
			}
			if float {
				rows(k.Float, Sizes(c).MenuItem, 0)
				return
			}
			Sunk(c).MinHeight(0).Shrink(1).Clip().Children(func() { rows(k.FloatSunk, pickRow, SunkRadius-k.OutlineWidth) })
		})
	})
	return done
}

// meant reports a click of row that was meant for it. MyGo has a finger press
// what is under it only after a moment: that may be another row than it came
// down on where the rows moved just now. A press from before stays with its row.
func meant(row ui.Element, moved bool) bool {
	type press struct{ held, astray bool }
	p := ui.Local(row, "press", func() press { return press{} })
	was := *p
	if p.held = row.Pressed(); p.held && !was.held {
		p.astray = moved
	}
	if !was.held {
		was.astray = moved
	}
	return row.Clicked() && !was.astray
}

// match are the items whose names or regions hold every word of query, in
// their order.
func (o *PickOptions) match(query string) []int {
	finds := Finds(query)
	shown := make([]int, 0, len(o.Items))
	for i := range o.Items {
		if finds(o.Items[i].Label + "\n" + o.Items[i].Code) {
			shown = append(shown, i)
		}
	}
	return shown
}

// Finds is how a list to choose from is searched: it reports whether name holds
// every word of query.
func Finds(query string) func(name string) bool {
	words := strings.Fields(strings.ToLower(query))
	return func(name string) bool {
		if len(words) == 0 {
			return true
		}
		name = strings.ToLower(name)
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) })
	}
}

// choose chooses v, or of several takes it back, and reports whether that is
// all there is to choose.
func (o *PickOptions) choose(v string, changed func()) (done bool) {
	if o.Values == nil {
		if o.Value != nil && *o.Value != v {
			*o.Value = v
			changed()
		}
		return true
	}
	all := slices.Clone(*o.Values)
	if at := slices.Index(all, v); at >= 0 {
		all = slices.Delete(all, at, at+1)
	} else {
		all = append(all, v)
	}
	*o.Values = all
	changed()
	return false
}

// says is what a screen reader hears of it as the keys come to it.
func (it *PickItem) says(o *PickOptions) string {
	said := it.Label
	if it.Note != "" {
		said += ", " + it.Note
	}
	if o.has(it.value()) {
		said += ", " + i18n.T("已选中")
	}
	return said
}

// row is the choice it, at i of those that show.
func (st *picking) row(c *ui.Context, it *PickItem, i int, float bool) ui.Element {
	k, s, o := Tokens(c), Sizes(c), &st.o
	on, sel := o.has(it.value()), i == st.sel
	role := ui.RoleRadio
	if o.Values != nil {
		role = ui.RoleCheckBox
	}
	// The focus stays in the field: ↑↓ go on, and what an input method composes
	// there does not become the query as other rows take the place of this one.
	row := ui.ButtonBase(c.Key("row")).Row().FillWidth().Gap(10).AlignItems(ui.Center).Justify(ui.Start).
		Label(it.Label).Description(it.Note).Role(role).Checked(on).Cursor(ui.CursorPointer).KeepFocus().TabStop(false).TextColor(k.Text)
	radius := s.MenuRadius - pickPad
	if float {
		row.MinHeight(s.MenuItem).Padding(2, 10).Radius(radius)
	} else {
		row.MinHeight(pickRow).Padding(8, 16)
		radius = 0
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if sel {
			p.Fill(r, k.FloatSelected, radius)
		}
		if row.Valid() && (row.Hovered() || row.Pressed()) {
			p.Fill(r, k.Hover, radius)
		}
	})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !float && i > 0 {
			p.Fill(ui.Rect{X: r.X + 16, Y: r.Y, W: r.W - 16, H: 1}, k.SunkHair, 0)
		}
		if sel && k.OutlineWidth > 0 {
			p.Stroke(r, k.Outline, radius, k.OutlineWidth)
		}
	})
	return row.Children(func() {
		if it.Code != "" && !Flag(c, it.Code, tileSize) {
			ground := k.FloatTrack
			if !float {
				ground = k.SunkTrack
			}
			tile(c, ground, k.Nav).AccessHidden(true).Children(func() { Text(c, TextCode, it.Code).SingleLine() })
		}
		// What tells one from the next may be anywhere in it: it wraps.
		Text(c, TextBody, it.Label).Padding(2, 0).Grow(1).Shrink(1).Basis(0).MinWidth(0)
		if it.Note != "" {
			ink := ToneOf(c, it.Tone).Text
			if sel { // too faint on it
				ink = k.Text
			}
			Num(c, TextCaption, it.Note).TextColor(ink).SingleLine().Shrink(0)
		}
		tick := ui.Row(c).Size(s.IconInline, s.IconInline).Shrink(0).AccessHidden(true)
		if on {
			tick.TextColor(k.AccentText).Children(func() { drawIcon(c, "check", s.IconInline) })
		}
	})
}
