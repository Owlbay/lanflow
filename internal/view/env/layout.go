package env

import "github.com/egoist/mygo/ui"

// TwoColumnWidth is the window width from which pages lay their groups
// out in two columns (docs/design.md §4 布局原则).
const TwoColumnWidth = 1100

// TwoColumns reports whether the window is wide enough for two-column
// groups. Pages whose primary content is a pair of panels (网络, 概览)
// stay two-column at every size; this is for the secondary groups of
// 设置 and the like, which stack in one column below TwoColumnWidth.
func TwoColumns(c *ui.Context) bool {
	w, _ := c.Size()
	return w >= TwoColumnWidth
}

// Columns lays groups out in two equal columns when TwoColumns is true,
// in one column (left's groups, then right's) otherwise. gap separates
// the columns and the groups.
func Columns(c *ui.Context, gap float32, left, right func()) {
	if !TwoColumns(c) {
		ui.Column(c).Gap(gap).Children(func() {
			left()
			right()
		})
		return
	}
	ui.Row(c).Gap(gap).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Gap(gap).Children(left)
		ui.Column(c).Grow(1).Basis(0).Gap(gap).Children(right)
	})
}

// A mobile window at least this large is laid out as a tablet, a smaller
// one as a phone; from NavSidebarWidth its navigation is the sidebar, below
// it a rail (specs/ui-redesign/spec.md §2). An iPad mini held upright is
// 744 wide; a phone on its side is wide enough but not high enough.
const (
	TabletMinWidth  = 744
	TabletMinHeight = 600
	NavSidebarWidth = 1000
)

// Nav is where the shell puts its navigation.
type Nav uint8

const (
	NavSidebar Nav = iota // desktop, a tablet on its side
	NavRail               // a tablet held upright
	NavTabs               // a phone: the bar along the bottom
)

// FormFor returns the form and the navigation of a window w × h DIPs
// large. Pass the whole window (Context.Size): less the on-screen
// keyboard, a tablet would turn into a phone while the user types.
func FormFor(mobile bool, w, h float32) (Form, Nav) {
	switch {
	case !PhoneUI || !mobile:
		return FormDesktop, NavSidebar
	case w < TabletMinWidth || h < TabletMinHeight:
		return FormPhone, NavTabs
	case w < NavSidebarWidth:
		return FormTablet, NavRail
	}
	return FormTablet, NavSidebar
}

// SetForm sets Phone, Mobile and Touch for f. Once the app runs only Phone
// ever changes; the other two are then not written again, so that a job off
// the UI thread may read them.
func (e *Env) SetForm(f Form) {
	e.Phone = f == FormPhone
	if mobile := f != FormDesktop; e.Mobile != mobile {
		e.Mobile, e.Touch = mobile, mobile
	}
}

// TouchSize is the least height (and width) of what a finger taps on a
// phone, in points: Apple's 44 pt (docs/phone-ui.md).
const TouchSize = 44
