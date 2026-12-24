package env

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// Reveal brings a section or row of a page into view after a jump from
// the global search (⌘K): the search asks for it by its label with
// RequestReveal and navigates; the shared Section and Row of the kit
// call Reveal for every label they draw, and the one asked for scrolls
// to the middle of its page and is highlighted for a moment.
//
// There is one window per process, so the request is kept here rather
// than threaded through every page.

// revealHighlight is how long a revealed row stays highlighted.
const revealHighlight = 1800 * time.Millisecond

var reveal struct {
	mu      sync.Mutex
	pending string    // label to bring into view on its next draw
	asked   time.Time // when pending was asked; a request nobody drew expires
	shown   string    // label highlighted
	at      time.Time // when shown came into view
}

// RequestReveal asks the next Reveal of label (a label as drawn, that
// is translated) to bring its element into view.
func RequestReveal(label string) {
	reveal.mu.Lock()
	reveal.pending, reveal.asked = strings.TrimSpace(label), time.Now()
	reveal.mu.Unlock()
}

// Reveal scrolls el, drawn under label, into view when label was asked
// for, and reports whether el should be drawn highlighted.
func Reveal(el ui.Element, label string) bool {
	label = strings.TrimSpace(label)
	if label == "" {
		return false
	}
	reveal.mu.Lock()
	defer reveal.mu.Unlock()
	now := time.Now()
	if reveal.pending != "" && now.Sub(reveal.asked) > 5*time.Second {
		reveal.pending = "" // the page never drew it (a row hidden in this state)
	}
	if reveal.pending == label {
		reveal.pending = ""
		reveal.shown, reveal.at = label, now
		el.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter, Animation: &ui.Smooth})
		landing = jump{on: true}
	}
	return reveal.shown == label && now.Sub(reveal.at) < revealHighlight
}

// jump is a Reveal on its way in a phone's page.
type jump struct {
	on    bool
	seen  time.Time // when the page was first drawn after it
	y     float32   // where the page is, about
	since time.Time // since when it is there
	draws int       // and how often it was drawn there
}

// landing is the last jump; only the views touch it.
var landing jump

// landingTime is how long the page may still move after a jump by itself, as
// the keyboard of the search goes.
const landingTime = time.Second

// land keeps a jump on a phone from ending where the large title is half gone:
// once sc, the page's scroll container, rests there, it goes on to where the
// title is whole, or the small one shows. A finger on the page ends that.
func land(c *ui.Context, sc ui.Element, st *ui.ScrollState) {
	j := &landing
	if !j.on {
		return
	}
	if FormOf(c) != FormPhone {
		j.on = false
		return
	}
	now := c.Now()
	switch moved := st.Y - j.y; {
	case j.seen.IsZero():
		j.seen, j.y, j.since = now, st.Y, now
	case moved > 0.5 || moved < -0.5:
		j.y, j.since, j.draws = st.Y, now, 0
	default:
		j.draws++
	}
	if j.draws >= 2 && now.Sub(j.since) >= 100*time.Millisecond { // it rests
		switch {
		case st.Y > 0 && st.Y < LargeTitleHeight:
			to := float32(0)
			if st.Y >= LargeTitleHeight/2 && st.MaxY >= LargeTitleHeight {
				to = LargeTitleHeight
			}
			st.ScrollTo(0, to, ui.Smooth)
			j.since, j.draws = now, 0
		case now.Sub(j.seen) >= landingTime:
			j.on = false
			return
		}
	}
	sc.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown {
			j.on = false
		}
	})
	c.After(50 * time.Millisecond)
}

// RevealPending returns the label waiting to be revealed ("" = none),
// for tests.
func RevealPending() string {
	reveal.mu.Lock()
	defer reveal.mu.Unlock()
	return reveal.pending
}

// QueryArg is the page argument that opens a page filtered by query, as
// the global search's "在…中搜索" items do; the pages with a search field
// read it with TakeQuery.
func QueryArg(query string) string { return "q:" + query }

// TakeQuery returns the query of a QueryArg argument.
func TakeQuery(arg string) (string, bool) { return strings.CutPrefix(arg, "q:") }
