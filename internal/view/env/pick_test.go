package env_test

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// pickTest is a window with a row that opens a list to choose from, on a page
// or in a dialog.
type pickTest struct {
	*ui.Tester
	items   []env.PickItem
	inside  bool // it is in a dialog
	multi   bool
	kept    pickKept
	open    bool // the dialog
	gone    bool // the row
	once    bool // the row goes with the first choice
	rowed   bool // it is a RowChoice
	keeps   bool // pressed, the row leaves the focus where it is, as RowChoice does
	value   string
	values  []string
	field   string // for pickReset
	fields  []string
	changes int
	rows    int // before the row in the dialog
	url     string
	unsaved bool
}

// pickKept is where the page has what Value and Values point to.
type pickKept int

const (
	pickOwn    pickKept = iota // in its own state
	pickCopied                 // in a copy, made in every build
	pickReset                  // in a field that every build sets to what its model says
)

const pickTitle = "选择节点"

func pickNodes(n int) []env.PickItem {
	items := make([]env.PickItem, n)
	for i := range items {
		cc, name := "JP", "东京"
		if i%2 == 1 {
			cc, name = "HK", "香港"
		}
		items[i] = env.PickItem{Label: fmt.Sprintf("%s %03d", name, i+1), Code: cc, Note: fmt.Sprintf("%d ms", 40+i), Tone: "green"}
	}
	return items
}

func newPickTest(form env.Form, n int, o ui.TesterOptions, set ...func(p *pickTest)) *pickTest {
	p := &pickTest{items: pickNodes(n), open: true, value: "东京 003"}
	for _, f := range set {
		f(p)
	}
	w, h := windowOf(form)
	view := envtest.Themed(form, func(c *ui.Context) {
		p.field, p.fields = p.value, slices.Clone(p.values)
		if !p.inside {
			ui.Column(c).Fill().Padding(100+40*float32(p.rows), 20).Gap(12).AlignItems(ui.Start).Children(func() { p.row(c) })
			return
		}
		ui.Box(c).Fill()
		if !p.open {
			return
		}
		env.Dialog(c, &p.open, env.DialogOptions{Title: "编辑链路", Unsaved: p.unsaved, OK: &env.Btn{Label: "保存"}}, func() {
			env.Input(c, &p.url, "").Label("名称")
			for i := range p.rows {
				env.Text(c, env.TextBody, fmt.Sprintf("第 %d 行", i+1))
			}
			p.row(c)
		}, nil)
	})
	ready := false
	p.Tester = ui.NewTesterWith(func(c *ui.Context) {
		if ready {
			view(c)
		}
	}, w, h, o)
	p.SetScale(envtest.SketchScale)
	ready = true
	p.settle()
	return p
}

func (p *pickTest) fullImage() *image.RGBA {
	p.SetScale(1)
	defer p.SetScale(envtest.SketchScale)
	return p.Image()
}

func (p *pickTest) row(c *ui.Context) {
	if p.gone {
		return
	}
	value, values := p.value, p.values
	o := env.PickOptions{Title: pickTitle, Items: p.items, Value: &p.value}
	many := &p.values
	switch p.kept {
	case pickCopied:
		o.Value, many = &value, &values
	case pickReset:
		o.Value, many = &p.field, &p.fields
	}
	if p.multi {
		o.Value, o.Values = nil, many
	}
	if p.rowed {
		env.RowGroup(c.Key("exit"), func() {
			if env.RowChoice(c, env.RowChoiceOptions{Label: "落地", Value: p.value, Pick: &o}).Changed() {
				p.changes++
				p.value = *o.Value
			}
		})
		return
	}
	b := env.Button(c.Key("exit"), env.Btn{Kind: env.Secondary, OnCard: true, Chevron: true, Label: "节点：" + p.value})
	if p.keeps {
		b.KeepFocus()
	}
	if env.Pick(c, b, o).Changed() {
		p.changes++
		p.gone = p.once
		if p.multi {
			p.values = *many
		} else {
			p.value = *o.Value
		}
	}
	env.Button(c.Key("next"), env.Btn{Kind: env.Secondary, OnCard: true, Label: "下一个"})
}

func (p *pickTest) settle() {
	p.Frame()
	for range 12 {
		p.Advance(50 * time.Millisecond)
	}
	p.Frame()
}

func (p *pickTest) trigger(t *testing.T) ui.AccessInfo {
	t.Helper()
	a, ok := p.AccessByRole(ui.RolePopUpButton, "节点：")
	for _, b := range p.AccessAll() {
		if b.Role == ui.RolePopUpButton {
			a, ok = b, true
		}
	}
	if !ok {
		t.Fatalf("no row: %q", p.Texts())
	}
	return a
}

func (p *pickTest) press(t *testing.T) {
	t.Helper()
	b := p.trigger(t).Bounds
	p.ClickAt(b.X+b.W/2, b.Y+b.H/2)
}

// show opens the list and waits until it is in place.
func (p *pickTest) show(t *testing.T) {
	t.Helper()
	p.press(t)
	p.settle()
	if !p.shows() {
		t.Fatalf("the list does not open: %q", p.Texts())
	}
}

func (p *pickTest) shows() bool {
	_, ok := p.AccessByRole(ui.RoleTextField, "搜索")
	return ok
}

// found are the names of the rows that are built.
func (p *pickTest) found() (names []string) {
	for _, a := range p.AccessAll() {
		if a.Role == ui.RoleRadio || a.Role == ui.RoleCheckBox {
			names = append(names, a.Name)
		}
	}
	return names
}

func (p *pickTest) item(t *testing.T, name string) ui.AccessInfo {
	t.Helper()
	for _, a := range p.AccessAll() {
		if a.Name == name && (a.Role == ui.RoleRadio || a.Role == ui.RoleCheckBox) {
			return a
		}
	}
	t.Fatalf("no %q among %q", name, p.found())
	return ui.AccessInfo{}
}

func (p *pickTest) choose(t *testing.T, name string) {
	t.Helper()
	b := p.item(t, name).Bounds
	p.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	p.settle()
}

func (p *pickTest) search(t *testing.T, text string) {
	t.Helper()
	b, ok := p.AccessByRole(ui.RoleTextField, "搜索")
	if !ok {
		t.Fatal("no search field")
	}
	p.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	p.Type(text)
	p.settle()
}

// where are the places a list opens from.
var pickPlaces = []struct {
	name   string
	form   env.Form
	inside bool
}{
	{"desktop page", env.FormDesktop, false},
	{"desktop dialog", env.FormDesktop, true},
	{"tablet page", env.FormTablet, false},
	{"tablet dialog", env.FormTablet, true},
	{"phone page", env.FormPhone, false},
	{"phone dialog", env.FormPhone, true},
}

func TestPick(t *testing.T) {
	for _, at := range pickPlaces {
		for _, kept := range []pickKept{pickOwn, pickCopied, pickReset} {
			t.Run(fmt.Sprintf("%s/kept %d", at.name, kept), func(t *testing.T) {
				place := func(p *pickTest) { p.inside, p.kept = at.inside, kept }
				layer := at.inside && at.form == env.FormPhone
				t.Run("one", func(t *testing.T) {
					p := newPickTest(at.form, 60, ui.TesterOptions{}, place)
					if a := p.trigger(t); a.HasPopup != ui.PopupListBox || a.Expanded {
						t.Errorf("the row opens %v, open %v", a.HasPopup, a.Expanded)
					}
					p.show(t)
					if at.form != env.FormPhone && !p.trigger(t).Expanded {
						t.Error("the row does not say that its list is open")
					}
					if !p.item(t, "东京 003").Checked || p.item(t, "香港 004").Checked {
						t.Error("the choice is not ticked, or another is")
					}
					if a := p.item(t, "香港 004"); a.Role != ui.RoleRadio || a.Description != "43 ms" {
						t.Errorf("香港 004 is read as %v, %q", a.Role, a.Description)
					}
					p.search(t, "hk 04")
					want := []string{"香港 040", "香港 042", "香港 044", "香港 046", "香港 048"}
					if got := p.found(); !slices.Equal(got, append([]string{"香港 004"}, want...)) {
						t.Errorf("“hk 04” finds %q", got)
					}
					p.choose(t, "香港 042")
					if p.shows() || p.value != "香港 042" || p.changes != 1 || !p.HasText("节点：香港 042") {
						t.Errorf("chose %q, %d changes, still open %v: %q", p.value, p.changes, p.shows(), p.Texts())
					}
					if at.inside && !p.HasText("编辑链路") {
						t.Error("the dialog is gone")
					}
					if !p.trigger(t).Focused {
						t.Error("the focus is not back on the row")
					}
					p.show(t)
					if len(p.found()) < 10-3 || !p.item(t, "香港 042").Checked {
						t.Errorf("open again it shows %q, not all around the choice", p.found())
					}
					p.choose(t, "香港 042") // the same again
					if p.shows() || p.changes != 1 {
						t.Errorf("the same again: %d changes, open %v", p.changes, p.shows())
					}
				})
				t.Run("several", func(t *testing.T) {
					p := newPickTest(at.form, 60, ui.TesterOptions{}, place, func(p *pickTest) { p.multi, p.values = true, []string{"东京 003"} })
					before := p.values
					p.show(t)
					if a := p.item(t, "东京 003"); a.Role != ui.RoleCheckBox || !a.Checked {
						t.Errorf("东京 003 is %v, ticked %v", a.Role, a.Checked)
					}
					p.choose(t, "东京 003")
					p.choose(t, "东京 005")
					p.choose(t, "香港 004")
					if !p.shows() || !p.item(t, "香港 004").Checked || p.item(t, "东京 003").Checked {
						t.Fatalf("open %v, the ticks are wrong", p.shows())
					}
					if layer {
						b := p.at(t, "返回")
						p.ClickAt(b.X+b.W/2, b.Y+b.H/2)
					} else {
						p.Key(0, ui.KeyEscape)
					}
					p.settle()
					if want := []string{"东京 005", "香港 004"}; p.shows() || !slices.Equal(p.values, want) || p.changes == 0 {
						t.Errorf("chose %q, want %q; %d changes, open %v", p.values, want, p.changes, p.shows())
					}
					if before[0] != "东京 003" {
						t.Errorf("the slice of the page was written to: %q", before)
					}
				})
			})
		}
	}
}

func (p *pickTest) at(t *testing.T, name string) ui.Rect {
	t.Helper()
	a, ok := p.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no %q: %q", name, p.Texts())
	}
	return a.Bounds
}

// highlighted is the row the keys are on: the last that was told of.
func (p *pickTest) told() string {
	if said := p.Announcements(); len(said) > 0 {
		return said[len(said)-1]
	}
	return ""
}

// TestPickKeys: ↓ opens it on a computer, on the choice; ↑↓ move, which a
// screen reader hears, Enter chooses, and Esc closes the list alone and gives
// the focus back. Tab goes on past it.
func TestPickKeys(t *testing.T) {
	for _, inside := range []bool{false, true} {
		p := newPickTest(env.FormDesktop, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = inside })
		for range 6 {
			if !p.trigger(t).Focused {
				p.Key(0, ui.KeyTab)
				p.Frame()
			}
		}
		if !p.trigger(t).Focused {
			t.Fatal("Tab does not come to the row")
		}
		for _, key := range []ui.Key{ui.KeyDown, ui.KeyEnter, ui.KeySpace} {
			p.Key(0, key)
			p.settle()
			if !p.shows() {
				t.Fatalf("%v does not open it", key)
			}
			if a, _ := p.AccessByRole(ui.RoleTextField, "搜索"); !a.Focused {
				t.Errorf("%v: the field does not have the focus", key)
			}
			p.Key(0, ui.KeyEscape)
			p.settle()
			if p.shows() || !p.open || !p.trigger(t).Focused || p.changes != 0 {
				t.Fatalf("%v, Esc: open %v, the dialog %v, the row has the focus %v", key, p.shows(), p.open, p.trigger(t).Focused)
			}
		}
		p.Key(0, ui.KeyEnter)
		p.settle()
		p.Key(0, ui.KeyDown)
		p.Key(0, ui.KeyDown)
		if p.told() != "东京 005, 44 ms" {
			t.Errorf("↓↓ from the choice tells of %q", p.told())
		}
		p.Key(0, ui.KeyUp)
		p.Key(0, ui.KeyUp)
		if p.told() != "东京 003, 42 ms, 已选中" {
			t.Errorf("↑↑ back tells of %q", p.told())
		}
		for range 5 {
			p.Key(0, ui.KeyUp)
		}
		if p.told() != "东京 001, 40 ms" {
			t.Errorf("↑ at the first row tells of %q", p.told())
		}
		for range 40 {
			p.Key(0, ui.KeyDown)
		}
		p.settle()
		row := p.item(t, "东京 041").Bounds
		if list := p.list(t); row.Y < list.Y-0.5 || row.Y+row.H > list.Y+list.H+0.5 {
			t.Errorf("the row the keys are on is at %+v, out of the list's %+v", row, list)
		}
		p.Key(0, ui.KeyEnter)
		p.settle()
		if p.value != "东京 041" || p.shows() || !p.trigger(t).Focused {
			t.Errorf("Enter chose %q, open %v", p.value, p.shows())
		}
		// What is typed puts them on the first that is found.
		p.Key(0, ui.KeyEnter)
		p.settle()
		p.Type("香港 05")
		p.settle()
		p.Key(0, ui.KeyEnter)
		p.settle()
		if p.value != "香港 050" || p.shows() {
			t.Errorf("Enter after typing chose %q", p.value)
		}
		// Esc empties the field first, as every search field here does.
		p.Key(0, ui.KeyEnter)
		p.settle()
		p.Type("没有这个")
		p.settle()
		if !p.HasText("没有找到匹配的结果") {
			t.Errorf("nothing found: %q", p.Texts())
		}
		p.Key(0, ui.KeyEnter)
		p.Key(0, ui.KeyDown)
		p.settle()
		if !p.shows() || p.value != "香港 050" {
			t.Errorf("Enter with nothing found: %q, open %v", p.value, p.shows())
		}
		p.Key(0, ui.KeyEscape)
		p.settle()
		if !p.shows() || len(p.found()) == 0 {
			t.Error("the first Esc does not bring all rows back")
		}
		p.Key(0, ui.KeyEscape)
		p.settle()
		if p.shows() || !p.open {
			t.Errorf("the second Esc: open %v, the dialog %v", p.shows(), p.open)
		}
		p.Key(0, ui.KeyEnter)
		p.settle()
		p.Key(0, ui.KeyTab)
		p.settle()
		if a, _ := p.AccessByRole(ui.RoleButton, "下一个"); p.shows() || !a.Focused {
			t.Errorf("Tab: open %v, the next button has the focus %v", p.shows(), a.Focused)
		}
	}
}

func (p *pickTest) list(t *testing.T) ui.Rect {
	t.Helper()
	for _, a := range p.AccessAll() {
		if a.Name == pickTitle && (a.Role == ui.RoleRadioGroup || a.Role == ui.RoleGroup) {
			return a.Bounds
		}
	}
	t.Fatalf("no list: %+v", p.AccessAll())
	return ui.Rect{}
}

// TestPickSeveralKeys: Enter ticks the row the keys are on and takes it back,
// and the list stays.
func TestPickSeveralKeys(t *testing.T) {
	p := newPickTest(env.FormDesktop, 60, ui.TesterOptions{}, func(p *pickTest) { p.multi = true })
	p.show(t)
	p.Key(0, ui.KeyEnter) // on no row yet
	p.Key(0, ui.KeyDown)
	p.Key(0, ui.KeyEnter)
	if p.told() != "东京 001, 40 ms, 已选中" {
		t.Errorf("Enter tells of %q", p.told())
	}
	p.Key(0, ui.KeyDown)
	p.Key(0, ui.KeyEnter)
	p.Key(0, ui.KeyEnter)
	p.settle()
	if !p.shows() || !slices.Equal(p.values, []string{"东京 001"}) || p.changes != 3 {
		t.Errorf("chose %q, %d changes, open %v", p.values, p.changes, p.shows())
	}
}

// TestPickPhoneLayer: in a phone's dialog the list is its next layer, with an
// arrow and no second sheet; the arrow and Esc go back to the form, whose
// texts are as they were, without a choice. A press outside closes it all, and
// asks where something would be lost.
func TestPickPhoneLayer(t *testing.T) {
	p := newPickTest(env.FormPhone, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.url, p.rows = true, "我的链路", 40 })
	p.unsaved = true
	b := p.trigger(t).Bounds
	p.Scroll(200, 600, 0, 3000)
	p.settle()
	at := p.trigger(t).Bounds
	if at.Y >= b.Y {
		t.Fatal("the form does not scroll")
	}
	dialogs := func() (n int) {
		for _, a := range p.AccessAll() {
			if a.Role == ui.RoleDialog {
				n++
			}
		}
		return n
	}
	for _, how := range []string{"返回", "esc"} {
		p.show(t)
		if _, ok := p.AccessByRole(ui.RoleButton, "关闭"); ok || dialogs() != 1 || p.HasText("编辑链路") {
			t.Fatalf("%d dialogs, a × %v: %q", dialogs(), ok, p.Texts())
		}
		if active, _ := p.TextInputActive(); active {
			t.Error("the keyboard comes over the list")
		}
		if how == "esc" {
			p.Key(0, ui.KeyEscape)
		} else {
			r := p.at(t, "返回")
			p.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		}
		p.settle()
		if p.shows() || !p.open || !p.HasText("编辑链路") || p.value != "东京 003" || p.changes != 0 || p.url != "我的链路" {
			t.Fatalf("%s: the list %v, the dialog %v, chose %q", how, p.shows(), p.open, p.value)
		}
		if a := p.trigger(t); !a.Focused || a.Bounds.Y+a.Bounds.H > sheetH-60 {
			t.Errorf("%s: the row is at %+v, has the focus %v", how, a.Bounds, a.Focused)
		}
	}
	p.show(t)
	p.ClickAt(200, 5)
	p.settle()
	if !p.open || !p.HasText("放弃修改？") {
		t.Errorf("a press outside does not ask: %q", p.Texts())
	}
	// Closed with its list open, the dialog opens on the form.
	p.open = false
	p.settle()
	p.open = true
	p.settle()
	if p.shows() || !p.HasText("编辑链路") {
		t.Errorf("opened again it shows %q", p.Texts())
	}
}

// doubleTap taps twice on the row, and fails where the second tap chooses
// something of the list that came with the first.
func doubleTap(t *testing.T, form env.Form, inside bool) {
	t.Helper()
	for _, ms := range []int{60, 120, 200} {
		for _, multi := range []bool{false, true} {
			// The row is where the list comes, whatever that is.
			for _, rows := range []int{0, 4, 12} {
				p := newPickTest(form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.multi, p.rows = inside, multi, rows })
				b := p.trigger(t).Bounds
				x, y := b.X+b.W/2, b.Y+b.H/2
				p.ClickAt(x, y)
				p.Advance(time.Duration(ms) * time.Millisecond)
				p.ClickAt(x, y)
				p.settle()
				if p.value != "东京 003" || len(p.values) != 0 || p.changes != 0 {
					t.Errorf("form %v, in a dialog %v, %d ms, several %v, %d rows: chose %q, %q", form, inside, ms, multi, rows, p.value, p.values)
				}
			}
		}
	}
}

func TestPickDoubleTap(t *testing.T) {
	doubleTap(t, env.FormDesktop, true)
	doubleTap(t, env.FormTablet, true)
	doubleTap(t, env.FormPhone, false)
}

// TestPickDoubleTapLayer: Dialog takes no click so soon after another layer
// came in.
func TestPickDoubleTapLayer(t *testing.T) { doubleTap(t, env.FormPhone, true) }

// TestPickOutside: a press beside the list closes it and nothing else, and one
// on its row too.
func TestPickOutside(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		p := newPickTest(form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = true })
		p.show(t)
		p.ClickAt(3, 3)
		p.settle()
		if p.shows() || !p.open || !p.trigger(t).Focused {
			t.Errorf("form %v: the list %v, the dialog %v, the row has the focus %v", form, p.shows(), p.open, p.trigger(t).Focused)
		}
		p.show(t)
		p.press(t)
		p.settle()
		if p.shows() {
			t.Errorf("form %v: a press on the row leaves the list", form)
		}
		p.show(t)
		p.gone = true
		p.settle()
		p.gone = false
		p.settle()
		if p.shows() {
			t.Errorf("form %v: the list comes back with its row", form)
		}
	}
}

// TestPickFocus: however the list closes, the focus goes to its row, also to
// one that did not have it.
func TestPickFocus(t *testing.T) {
	for _, at := range pickPlaces {
		for _, how := range []string{"choose", "esc"} {
			p := newPickTest(at.form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.keeps = at.inside, true })
			p.show(t)
			if how == "esc" {
				p.Key(0, ui.KeyEscape)
				p.settle()
			} else {
				p.search(t, "香港")
				p.choose(t, "香港 002")
			}
			if a := p.trigger(t); p.shows() || !a.Focused {
				t.Errorf("%s, %s: the list is open %v, the row has the focus %v", at.name, how, p.shows(), a.Focused)
			}
		}
	}
}

// TestPickTyping: opened while text is being typed, the list has what is typed
// next in its search, not in the field it is over. On a tablet it does not bring
// the keyboard of its own.
func TestPickTyping(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		p := newPickTest(form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.keeps = true, true })
		name := func() ui.AccessInfo {
			a, ok := p.AccessByRole(ui.RoleTextField, "名称")
			if !ok {
				t.Fatalf("no field: %q", p.Texts())
			}
			return a
		}
		b := name().Bounds
		p.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		p.Type("a")
		p.show(t)
		p.Type("香港")
		p.settle()
		if got := p.found(); p.url != "a" || len(got) == 0 || slices.ContainsFunc(got, func(s string) bool { return !strings.HasPrefix(s, "香港") }) {
			t.Errorf("form %v: the field under the list holds %q, the list shows %q", form, p.url, got)
		}
	}
	p := newPickTest(env.FormTablet, 60, ui.TesterOptions{})
	p.show(t)
	if a, _ := p.AccessByRole(ui.RoleTextField, "搜索"); a.Focused {
		t.Error("the list brings the keyboard up")
	}
}

// TestPickPlace: the list lies in the window beside its row, above it where
// there is more room, and keeps its height and its field's place whatever is
// searched for.
func TestPickPlace(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormTablet} {
		for _, foot := range []float32{0, 400} {
			for _, y := range []float32{20, 250, 560, 740} {
				for _, wide := range []bool{false, true} {
					value := "东京 003"
					var panel ui.Rect
					tt := ui.NewTesterWith(envtest.Themed(form, func(c *ui.Context) {
						row := ui.Column(c).Fill().Padding(y, 20, 0, 20).AlignItems(ui.Start)
						if wide { // the list lines up with the end of the row
							row.AlignItems(ui.Stretch)
						}
						row.Children(func() {
							env.Pick(c, env.Button(c, env.Btn{Kind: env.Secondary, Label: "节点"}), env.PickOptions{Title: pickTitle, Items: pickNodes(60), Value: &value})
						})
					}), 1000, 800, ui.TesterOptions{})
					p := &pickTest{Tester: tt}
					tt.SetInsets(0, 0, foot, 0)
					p.settle()
					p.show(t)
					find := func() (panel, field ui.Rect) {
						for _, a := range tt.AccessAll() {
							if a.Role == ui.RolePopup {
								panel = a.Bounds
							}
						}
						a, _ := tt.AccessByRole(ui.RoleTextField, "搜索")
						return panel, a.Bounds
					}
					panel, field := find()
					b := p.trigger(t).Bounds
					name := fmt.Sprintf("form %v, keyboard %v, row at %v, wide %v", form, foot, y, wide)
					if panel.X < 8 || panel.X+panel.W > 992 || panel.Y < 0 || panel.Y+panel.H > 800-foot && y < 400 {
						t.Errorf("%s: it is at %+v", name, panel)
					}
					under, over := about(panel.Y, b.Y+b.H+6), about(panel.Y+panel.H+6, b.Y)
					if !under && !over {
						t.Errorf("%s: it is at %+v, not beside its row at %+v", name, panel, b)
					}
					if left, right := about(panel.X, b.X), about(panel.X+panel.W, b.X+b.W); left == wide || right != wide {
						t.Errorf("%s: it is at %+v, its row at %+v", name, panel, b)
					}
					p.search(t, "JP 00")
					if now, f := find(); !about(now.Y, panel.Y) || !about(now.H, panel.H) || !about(f.Y, field.Y) {
						t.Errorf("%s: searched, it goes from %+v to %+v", name, panel, now)
					}
				}
			}
		}
	}
}

// TestPickPhoneKeyboard: the list ends above a phone's keyboard, and the field
// stays where it is as rows go.
func TestPickPhoneKeyboard(t *testing.T) {
	for _, inside := range []bool{false, true} {
		p := newPickTest(env.FormPhone, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = inside })
		p.SetInsets(47, 0, 34, 0)
		p.show(t)
		if l := p.list(t); l.Y+l.H > sheetH-34 {
			t.Errorf("the list ends at %v", l.Y+l.H)
		}
		if b := p.item(t, "东京 003").Bounds; b.H < 52 {
			t.Errorf("a row is %v high", b.H)
		}
		p.SetInsets(47, 0, 336, 0)
		p.search(t, "香港")
		field, _ := p.AccessByRole(ui.RoleTextField, "搜索")
		if l := p.list(t); l.Y+l.H > sheetH-336 || l.H < 100 {
			t.Errorf("the list is at %+v, over the keyboard at %v", l, sheetH-336)
		}
		p.Type(" 004")
		p.settle()
		now, _ := p.AccessByRole(ui.RoleTextField, "搜索")
		if len(p.found()) != 1 || !about(now.Bounds.Y, field.Bounds.Y) {
			t.Errorf("the field goes from %v to %v; %q", field.Bounds.Y, now.Bounds.Y, p.found())
		}
	}
}

// TestPickLong: of 500 only the rows in sight are built.
func TestPickLong(t *testing.T) {
	for _, at := range pickPlaces {
		p := newPickTest(at.form, 500, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.value = at.inside, "香港 300" })
		p.show(t)
		if got := p.found(); len(got) > 40 || !slices.Contains(got, "香港 300") {
			t.Errorf("%s: %d rows are built, the choice among them %v", at.name, len(got), slices.Contains(got, "香港 300"))
		}
	}
}

// TestSelectMany: a Select of more than eight is searched, and one of eight a
// menu.
func TestSelectMany(t *testing.T) {
	for _, form := range dialogForms {
		for _, n := range []int{8, 9} {
			var options []string
			for i := range n {
				options = append(options, fmt.Sprintf("协议 %d", i+1))
			}
			value, changes, off := "协议 2", 0, true
			p := &pickTest{Tester: frame(form, false, ui.Preferences{}, func(c *ui.Context) {
				v := value
				if env.Select(c, "协议", &v, options).Disabled(off).Changed() {
					value = v
					changes++
				}
			})}
			if err := p.Click("协议 2"); err == nil {
				p.settle()
			}
			if p.shows() || p.Menu() != nil {
				t.Errorf("form %v, %d: turned off it opens", form, n)
			}
			off = false
			p.settle()
			if n == 8 {
				if err := p.Click("协议 2"); err != nil {
					t.Fatal(err)
				}
				if p.settle(); p.shows() || len(p.Menu()) != 8 {
					t.Errorf("form %v: of 8 it shows %q", form, p.Menu())
				}
				continue
			}
			p.show(t)
			p.search(t, "9")
			p.choose(t, "协议 9")
			if value != "协议 9" || changes != 1 || !p.HasText("协议 9") {
				t.Errorf("form %v: %q, %d changes", form, value, changes)
			}
		}
	}
}

// TestPickLarge: enlarged names wrap and stay in their rows.
func TestPickLarge(t *testing.T) {
	const long = "香港 IEPL 专线 高级 05 倍率 1.5"
	for _, at := range pickPlaces {
		p := newPickTest(at.form, 60, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.6}}, func(p *pickTest) {
			p.inside = at.inside
			p.items[3].Label = strings.Repeat(long, 2)
		})
		p.show(t)
		row, text := p.item(t, p.items[3].Label).Bounds, ui.Rect{}
		text, ok := p.Find(p.items[3].Label)
		if !ok || text.Y < row.Y || text.Y+text.H > row.Y+row.H || row.H <= p.item(t, "东京 003").Bounds.H {
			t.Errorf("%s: the text %+v, the row %+v", at.name, text, row)
		}
	}
}

// TestPickUnsaved: what is ticked in a form's list is lost with the form, which
// asks first.
func TestPickUnsaved(t *testing.T) {
	p := newPickTest(env.FormPhone, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.multi, p.kept = true, true, pickReset })
	p.show(t)
	p.ClickAt(200, 5)
	p.settle()
	if p.open {
		t.Error("nothing was ticked, and the form stays")
	}
	p.open = true
	p.settle()
	p.show(t)
	p.choose(t, "东京 001")
	p.ClickAt(200, 5)
	p.settle()
	if !p.open || !p.HasText("放弃修改？") {
		t.Errorf("open %v, it does not ask: %q", p.open, p.Texts())
	}
}

// TestPickNames: names that differ in their middle alone are told apart, spaces
// in them or not, and what is beside them stays in the middle of the row.
func TestPickNames(t *testing.T) {
	for _, at := range pickPlaces {
		for _, name := range []string{"香港 IEPL 专线 高级 %02d 倍率 1.5 流媒体解锁 原生住宅", "HongKong_IEPL_Dedicated_Premium_%02d_Streaming_Unlocked_x1.5"} {
			p := newPickTest(at.form, 60, ui.TesterOptions{}, func(p *pickTest) {
				p.inside = at.inside
				for i := range p.items[:6] {
					p.items[i].Label = fmt.Sprintf(name, i+1)
				}
			})
			p.show(t)
			seen := map[string]bool{}
			for i := range 3 {
				it := p.items[i]
				row := p.item(t, it.Label).Bounds
				note, _ := p.Find(it.Note)
				var wide float32
				frame(at.form, false, ui.Preferences{}, func(c *ui.Context) {
					size, _ := env.TextStyle(c, env.TextBody)
					wide, _ = c.MeasureText(0, ui.Span{Text: it.Label, Size: size})
				})
				if wide <= note.X-row.X {
					t.Fatalf("%s: %q, %v wide, has room on one line of %+v", at.name, it.Label, wide, row)
				}
				if d := note.Y + note.H/2 - row.Y - row.H/2; d < -1 || d > 1 {
					t.Errorf("%s: the delay is at %+v in %+v", at.name, note, row)
				}
				img, ink := p.fullImage(), ""
				for y := int(row.Y) + 2; y < int(row.Y+row.H)-2; y++ {
					for x := int(row.X) + 50; x < int(note.X)-1; x++ {
						px := img.RGBAAt(x, y)
						ink += string(rune('0' + (int(px.R)+int(px.G)+int(px.B))/64))
					}
				}
				seen[ink] = true
			}
			if len(seen) != 3 {
				t.Errorf("%s: %d of 3 names %q look different", at.name, len(seen), name)
			}
		}
	}
}

// TestPickFar: with rows of different heights the choice is in sight as the
// list opens, wherever it is among hundreds, and so is the row the keys are on.
func TestPickFar(t *testing.T) {
	for _, at := range pickPlaces {
		for _, n := range []int{120, 333, 499} {
			p := newPickTest(at.form, 500, ui.TesterOptions{}, func(p *pickTest) {
				p.inside = at.inside
				for i := range p.items {
					if i%3 != 0 {
						p.items[i].Label = fmt.Sprintf("香港 IEPL 专线 高级 %03d 倍率 1.5 流媒体解锁 原生住宅", i)
					}
				}
				p.value = p.items[n].Label
			})
			p.show(t)
			in := func(what string, i int) {
				t.Helper()
				row, list := p.item(t, p.items[i].Label).Bounds, p.list(t)
				if row.Y < list.Y-0.5 || row.Y+row.H > list.Y+list.H+0.5 {
					t.Errorf("%s, %d, %s: row %d is at %+v, out of %+v", at.name, n, what, i, row, list)
				}
			}
			in("opened", n)
			if at.form != env.FormDesktop {
				continue
			}
			i := n
			for range 40 {
				p.Key(0, ui.KeyUp)
				i--
				p.Frame()
			}
			in("↑", i)
			for range 70 {
				p.Key(0, ui.KeyDown)
				i = min(i+1, 499)
				p.Frame()
			}
			in("↓", i)
			p.Key(0, ui.KeyEnter)
			p.settle()
			if p.value != p.items[i].Label {
				t.Errorf("%s: Enter chose %q, want %q", at.name, p.value, p.items[i].Label)
			}
		}
	}
}

// TestPickEnterTouch: under a finger, Enter after typing is but rid of the
// keyboard. Of a keyboard with ↑↓ it chooses what they are on, before it and
// after.
func TestPickEnterTouch(t *testing.T) {
	for _, at := range pickPlaces {
		if at.form == env.FormDesktop {
			continue
		}
		p := newPickTest(at.form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = at.inside })
		p.show(t)
		p.search(t, "香港 00")
		if up, _ := p.TextInputActive(); !up {
			t.Fatalf("%s: no keyboard", at.name)
		}
		p.Key(0, ui.KeyEnter)
		p.settle()
		if up, _ := p.TextInputActive(); !p.shows() || p.value != "东京 003" || up || p.told() != "" {
			t.Fatalf("%s: Enter chose %q, the list is open %v, the keyboard %v, told of %q", at.name, p.value, p.shows(), up, p.told())
		}
		p.Key(0, ui.KeyDown)
		p.Key(0, ui.KeyDown)
		p.Key(0, ui.KeyEnter)
		p.settle()
		if p.shows() || p.value != "香港 004" {
			t.Errorf("%s: ↓↓ Enter chose %q, the list is open %v", at.name, p.value, p.shows())
		}
		p.show(t)
		p.search(t, "香港 00")
		p.Key(0, ui.KeyDown)
		p.Key(0, ui.KeyEnter)
		p.settle()
		if p.shows() || p.value != "香港 002" {
			t.Errorf("%s: ↓ Enter in the field chose %q, the list is open %v", at.name, p.value, p.shows())
		}
	}
}

// TestPickOnSide: over the keyboard of a phone on its side the field takes the
// title's place, for a row at least to show, with nothing faded; it keeps the
// focus as it moves. Without the keyboard all is as before.
func TestPickOnSide(t *testing.T) {
	for _, inside := range []bool{false, true} {
		for _, foot := range []float32{200, 220} {
			name := fmt.Sprintf("in a dialog %v, keyboard %v", inside, foot)
			p := newPickTest(env.FormPhone, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = inside })
			p.show(t)
			p.SetSize(sheetH, sheetW)
			p.SetInsets(0, 59, 21, 59)
			p.settle()
			before := p.list(t)
			p.search(t, "香")
			row := p.item(t, "香港 002").Bounds
			plain := darkestIn(p.Tester, row)
			p.SetInsets(0, 59, foot, 59)
			p.settle()
			if up, _ := p.TextInputActive(); !up {
				t.Fatalf("%s: the keyboard goes as the field moves", name)
			}
			p.Type("港")
			p.settle()
			if !p.HasText("香港") {
				t.Fatalf("%s: typing goes elsewhere: %q", name, p.Texts())
			}
			back := "返回"
			if !inside {
				back = "关闭"
			}
			field, _ := p.AccessByRole(ui.RoleTextField, "搜索")
			f, b, l := field.Bounds, p.at(t, back), p.list(t)
			if p.HasText(pickTitle) && !pickTitleHidden(p) {
				t.Errorf("%s: the title shows", name)
			}
			if mid := f.Y + f.H/2 - b.Y - b.H/2; mid < -1 || mid > 1 || f.X < b.X+b.W && b.X < f.X+f.W {
				t.Errorf("%s: the field is at %+v, %s at %+v", name, f, back, b)
			}
			// The button that empties it is at its end.
			end := p.at(t, "Clear")
			if end = (ui.Rect{X: end.X + end.W, W: 14}); end.X+end.W > l.X+l.W+0.5 || !inside && end.X+end.W > b.X {
				t.Errorf("%s: the field ends at %v, over %s at %+v or the edge %v", name, end.X+end.W, back, b, l.X+l.W)
			}
			if f.X < 59 || f.X+f.W > sheetH-59 || f.W < 200 {
				t.Errorf("%s: the field is at %+v", name, f)
			}
			if l.H < 52 || l.Y < f.Y+f.H || l.Y+l.H > sheetW-foot {
				t.Errorf("%s: the list is at %+v under %+v", name, l, f)
			}
			if foot == 200 { // most of the second row shows
				row = p.item(t, "香港 004").Bounds
				if row.H = l.Y + l.H - row.Y; darkestIn(p.Tester, row) > plain+8 {
					t.Errorf("%s: the last row is faded: %d, %d before", name, darkestIn(p.Tester, row), plain)
				}
			}
			r := p.at(t, back)
			p.SetInsets(0, 59, 21, 59)
			p.settle()
			if now := p.list(t); !about(now.H, before.H) || !p.HasText(pickTitle) {
				t.Errorf("%s: the list was %v high, and is %v", name, before.H, now.H)
			}
			p.SetInsets(0, 59, foot, 59)
			p.settle()
			p.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			p.settle()
			if p.shows() {
				t.Errorf("%s: %s does nothing", name, back)
			}
		}
	}
}

// pickTitleHidden reports whether the title is but the name of what shows.
func pickTitleHidden(p *pickTest) bool {
	for _, a := range p.AccessAll() {
		if a.Role == ui.RoleHeading && a.Name == pickTitle {
			return false
		}
	}
	return true
}

// darkestIn is how dark the darkest point of r is, from 0.
func darkestIn(tt *ui.Tester, r ui.Rect) int { return darkest(&dialogTest{Tester: tt}, r) }

// TestPickKeyboardGoes: what was typed over the keyboard keeps the list no
// longer as low as that had it, nor does the phone on its side.
func TestPickKeyboardGoes(t *testing.T) {
	for _, inside := range []bool{false, true} {
		for _, n := range []int{10, 60} {
			name := fmt.Sprintf("in a dialog %v, %d rows", inside, n)
			p := newPickTest(env.FormPhone, n, ui.TesterOptions{}, func(p *pickTest) { p.inside = inside })
			p.SetInsets(47, 0, 34, 0)
			p.show(t)
			b, _ := p.AccessByRole(ui.RoleTextField, "搜索")
			before := b.Bounds
			panel := func() (r ui.Rect) {
				for _, a := range p.AccessAll() {
					if a.Role == ui.RoleDialog {
						r = a.Bounds
					}
				}
				return r
			}
			whole := panel()
			p.ClickAt(before.X+before.W/2, before.Y+before.H/2)
			p.SetInsets(47, 0, 336, 0)
			p.settle()
			p.Type("香港")
			p.settle()
			if panel().H >= whole.H && n == 60 {
				t.Fatalf("%s: the keyboard takes nothing", name)
			}
			p.SetInsets(47, 0, 34, 0)
			p.settle()
			if now := panel(); !about(now.H, whole.H) || !about(now.Y, whole.Y) {
				t.Errorf("%s: without the keyboard the sheet is at %+v, before at %+v", name, now, whole)
			}
			p.SetSize(sheetH, sheetW)
			p.SetInsets(0, 59, 200, 59)
			p.settle()
			p.SetSize(sheetW, sheetH)
			p.SetInsets(47, 0, 34, 0)
			p.settle()
			if now := panel(); !about(now.H, whole.H) || !about(now.Y, whole.Y) {
				t.Errorf("%s: turned and back the sheet is at %+v, before at %+v", name, now, whole)
			}
		}
	}
}

// TestPickMoves: as items come, go and move in an open list, the keys and a
// press stay with the one they are on, or are on none once it is gone.
func TestPickMoves(t *testing.T) {
	more := func(p *pickTest) {
		p.items = append([]env.PickItem{{Label: "新加坡 1"}, {Label: "新加坡 2"}, {Label: "香港 006", Value: "another"}}, p.items...)
	}
	swap := func(p *pickTest) { p.items[3], p.items[5] = p.items[5], p.items[3] }
	last := func(p *pickTest) { p.items = append(p.items, env.PickItem{Label: "新加坡 1"}) }
	drop := func(p *pickTest) { p.items = slices.Delete(p.items, 5, 6) }
	for _, inside := range []bool{false, true} {
		for i, change := range []func(p *pickTest){more, swap, drop} {
			p := newPickTest(env.FormDesktop, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = inside })
			p.show(t)
			for range 3 {
				p.Key(0, ui.KeyDown)
			}
			if p.told() != "香港 006, 45 ms" {
				t.Fatalf("the keys are on %q", p.told())
			}
			change(p)
			p.settle()
			p.Key(0, ui.KeyEnter)
			p.settle()
			want := "香港 006"
			if i == 2 {
				want = "东京 003"
			}
			if p.value != want || p.shows() != (i == 2) {
				t.Errorf("in a dialog %v, change %d: Enter chose %q, want %q; open %v", inside, i, p.value, want, p.shows())
			}
		}
	}
	hows := []string{"mouse", "tap", "slow", "finger"}
	for pi, at := range pickPlaces {
		for i, change := range []func(p *pickTest){more, swap, drop, last} {
			// Phone dialog tests all pointer modes; other places rotate modes so
			// every place × change and every mode is covered without 6×4×4=96 runs.
			placeHows := []string{hows[(pi+i)%len(hows)], hows[(pi+i+1)%len(hows)]}
			if at.inside && at.form == env.FormPhone {
				placeHows = hows
			}
			for _, how := range placeHows {
				p := newPickTest(at.form, 60, ui.TesterOptions{}, func(p *pickTest) { p.inside = at.inside })
				p.show(t)
				b := p.item(t, "香港 006").Bounds
				x, y := b.X+b.W/2, b.Y+b.H/2
				if how == "mouse" {
					p.Press(x, y)
				} else {
					p.FingerDown(x, y)
				}
				p.Frame()
				if how == "finger" { // MyGo takes it for a press
					p.Advance(200 * time.Millisecond)
				}
				change(p)
				p.Frame()
				if how != "tap" { // slow: it presses only now
					p.Advance(200 * time.Millisecond)
				}
				if how == "mouse" {
					p.Release(x, y)
				} else {
					p.FingerUp(x, y)
				}
				p.settle()
				// Where it still is under the pointer it is chosen, but by a finger
				// that MyGo did not have press yet.
				want := "东京 003"
				// The layer of a phone's dialog keeps the items it opened with, but
				// the page does not get one that is gone.
				layer := at.inside && at.form == env.FormPhone
				if layer && i != 2 || i == 3 && (how == "mouse" || how == "finger") {
					want = "香港 006"
				}
				if p.value != want && (p.value != "香港 006" || i == 3 || layer) {
					t.Errorf("%s, change %d, %s: a press on 香港 006 chose %q", at.name, i, how, p.value)
				}
			}
		}
	}
	// Two of the same value are two rows.
	p := newPickTest(env.FormDesktop, 9, ui.TesterOptions{}, func(p *pickTest) { p.items[4] = p.items[3] })
	p.show(t)
	if got := p.found(); len(got) < 5 || got[3] != got[4] {
		t.Errorf("it shows %q", got)
	}
}

// closeList closes a list of several with what its place has for that.
func (p *pickTest) closeList(t *testing.T) {
	t.Helper()
	if b, ok := p.AccessByRole(ui.RoleButton, "返回"); ok {
		p.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	} else {
		p.Key(0, ui.KeyEscape)
	}
	if p.settle(); p.shows() {
		t.Fatal("the list does not close")
	}
}

// TestPickGone: items may go while the list is open. In the layer of a phone's
// dialog they still show, and what is chosen of them does not get to the page.
func TestPickGone(t *testing.T) {
	kepts := []pickKept{pickOwn, pickCopied, pickReset}
	for pi, at := range pickPlaces {
		layer := at.inside && at.form == env.FormPhone
		// Cover every place, every kept mode, and every remaining count without
		// the full 6×3×3 Cartesian product (phone dialog runs all kept modes).
		placeKepts := []pickKept{kepts[pi%len(kepts)]}
		if layer {
			placeKepts = kepts
		}
		for _, kept := range placeKepts {
			for _, left := range []int{8, 1, 0} { // of 10; the last is chosen
				t.Run(fmt.Sprintf("%s/kept %d/%d left", at.name, kept, left), func(t *testing.T) {
					start := func(set func(p *pickTest)) *pickTest {
						p := newPickTest(at.form, 10, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.kept = at.inside, kept; set(p) })
						p.show(t)
						p.items = pickNodes(left)
						p.settle()
						p.settle() // a press just as the rows move does not count
						if slices.Contains(p.found(), "香港 010") != layer {
							t.Fatalf("it shows %q", p.found())
						}
						return p
					}

					p := start(func(p *pickTest) {})
					if layer {
						p.choose(t, "香港 010")
					} else {
						p.closeList(t)
					}
					if p.shows() || p.value != "东京 003" || p.changes != 0 || !p.HasText("节点：东京 003") {
						t.Errorf("one: %q, %d changes, open %v: %q", p.value, p.changes, p.shows(), p.Texts())
					}
					if !p.trigger(t).Focused {
						t.Error("one: the focus is not back on the row")
					}
					if p.items = pickNodes(10); p.value != "东京 003" || p.changes != 0 {
						t.Errorf("one: all are back, and it is %q", p.value)
					}

					// 东京 009 was ticked before: it stays, there or not.
					p = start(func(p *pickTest) { p.multi, p.values = true, []string{"东京 009", "东京 001"} })
					want := []string{"东京 009", "东京 001"}
					changes := 0
					if layer {
						p.choose(t, "香港 010")
					}
					if left == 8 {
						p.choose(t, "香港 002")
						want, changes = append(want, "香港 002"), 1
					}
					p.closeList(t)
					if !slices.Equal(p.values, want) || p.changes != changes {
						t.Errorf("several: %q, want %q; %d changes, want %d", p.values, want, p.changes, changes)
					}
				})
			}
		}
	}
}

// TestPickUnclaimed: a row that is not there as the list closes, or not for
// long, gets nothing of it when it comes back. One that another block pushed
// down, with a key, does.
func TestPickUnclaimed(t *testing.T) {
	start := func(set func(p *pickTest)) *pickTest {
		p := newPickTest(env.FormPhone, 20, ui.TesterOptions{}, func(p *pickTest) { p.inside, p.kept = true, pickReset; set(p) })
		p.show(t)
		return p
	}
	p := start(func(p *pickTest) {})
	p.gone = true
	p.choose(t, "香港 004")
	if p.shows() {
		t.Fatal("the list stays")
	}
	p.gone = false
	p.settle()
	if p.value != "东京 003" || p.changes != 0 || p.trigger(t).Focused {
		t.Errorf("back again the row has %q, %d changes, focus %v", p.value, p.changes, p.trigger(t).Focused)
	}
	p = start(func(p *pickTest) { p.once = true })
	p.choose(t, "香港 004")
	p.gone = false
	if p.settle(); p.value != "香港 004" || p.trigger(t).Focused {
		t.Errorf("gone with the choice and back, the row has %q, focus %v", p.value, p.trigger(t).Focused)
	}
	for _, rowed := range []bool{false, true} {
		p = start(func(p *pickTest) { p.rowed = rowed })
		p.rows = 2
		p.choose(t, "香港 004")
		if p.value != "香港 004" || p.changes != 1 {
			t.Errorf("pushed down, a row %v: %q, %d changes", rowed, p.value, p.changes)
		}
	}
}

// TestSelectFewer: a Select whose options get few enough for a menu while its
// list is open keeps the list, and takes the choice at once, not when there are
// many again.
func TestSelectFewer(t *testing.T) {
	names := func(n int) (all []string) {
		for i := range n {
			all = append(all, fmt.Sprintf("分组 %d", i+1))
		}
		return all
	}
	for _, at := range pickPlaces {
		t.Run(at.name, func(t *testing.T) {
			options, value, changes, open := names(9), "分组 1", 0, true
			w, h := windowOf(at.form)
			p := &pickTest{Tester: ui.NewTesterWith(envtest.Themed(at.form, func(c *ui.Context) {
				row := func() {
					v := value
					if env.Select(c.Key("group"), "走向", &v, options).Changed() {
						value = v
						changes++
					}
				}
				if !at.inside {
					ui.Column(c).Fill().Padding(100, 20).AlignItems(ui.Start).Children(row)
					return
				}
				ui.Box(c).Fill()
				env.Dialog(c, &open, env.DialogOptions{Title: "编辑规则", OK: &env.Btn{Label: "保存"}}, row, nil)
			}), w, h, ui.TesterOptions{})}
			p.settle()
			is := func(when, want string, n int) {
				t.Helper()
				if value != want || changes != n || !p.HasText(want) {
					t.Errorf("%s: %q, want %q; %d changes, want %d: %q", when, value, want, changes, n, p.Texts())
				}
			}
			press := func() ui.AccessInfo {
				t.Helper()
				for _, a := range p.AccessAll() {
					if (a.Role == ui.RolePopUpButton || a.Role == ui.RoleMenuButton) && a.Name == "走向" {
						return a
					}
				}
				t.Fatalf("no button: %q", p.Texts())
				return ui.AccessInfo{}
			}
			p.show(t)
			options = names(5)
			p.settle()
			p.settle()
			if !p.shows() {
				t.Fatal("the list is gone")
			}
			p.choose(t, "分组 4")
			is("5 left", "分组 4", 1)
			if !press().Focused {
				t.Error("the focus is not back on the button")
			}
			b := press().Bounds
			p.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			if p.settle(); p.shows() || len(p.Menu()) != 5 {
				t.Fatalf("of 5 it opens %q", p.Menu())
			}
			if err := p.ChooseMenuItem("分组 2"); err != nil {
				t.Fatal(err)
			}
			p.settle()
			is("from the menu", "分组 2", 2)
			options = names(9)
			p.settle()
			is("9 again", "分组 2", 2)
			p.show(t)
			p.choose(t, "分组 3")
			is("from the list again", "分组 3", 3)
		})
	}
}

// BenchmarkPickTyping is a key typed in the search field of 500.
func BenchmarkPickTyping(b *testing.B) {
	p := newPickTest(env.FormDesktop, 500, ui.TesterOptions{})
	for _, a := range p.AccessAll() {
		if a.Role == ui.RolePopUpButton {
			p.ClickAt(a.Bounds.X+5, a.Bounds.Y+5)
		}
	}
	p.settle()
	if !p.shows() {
		b.Fatal("the list does not open")
	}
	for i := 0; b.Loop(); i++ {
		if i%2 == 0 {
			p.Type("j")
		} else {
			p.Key(0, ui.KeyBackspace)
		}
	}
}

// TestPickSnapshots writes the list to LANFLOW_SNAP_DIR.
func TestPickSnapshots(t *testing.T) {
	dir := os.Getenv("LANFLOW_SNAP_DIR")
	if dir == "" {
		t.Skip("set LANFLOW_SNAP_DIR to write snapshots")
	}
	for _, at := range pickPlaces {
		for _, dark := range []bool{false, true} {
			for _, typed := range []string{"", "香港", "无"} {
				for _, scale := range []float32{1, 1.6} {
					p := newPickTest(at.form, 60, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{TextScale: scale}}, func(p *pickTest) {
						p.inside, p.rowed = at.inside, at.inside
						for i := range 3 {
							p.items[2*i+1].Label = fmt.Sprintf("香港 IEPL 专线 高级 %02d 倍率 1.5 流媒体解锁", i+1)
						}
						p.items[4].Note, p.items[4].Tone = "超时", "red"
						p.items[5].Note, p.items[5].Tone = "312 ms", "orange"
					})
					p.show(t)
					if typed != "" {
						p.search(t, typed)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("pick-%s-dark%v-%s-%v.png", strings.ReplaceAll(at.name, " ", "-"), dark, typed, scale)))
					if err != nil {
						t.Fatal(err)
					}
					if err := png.Encode(f, p.fullImage()); err != nil {
						t.Fatal(err)
					}
					f.Close()
				}
			}
		}
	}
}
