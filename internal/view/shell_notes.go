package view

import (
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// The window's notifications (specs/notifications §3): what there is to show,
// for how long, and which of it shows. shell_toast.go draws it. They are not
// MyGo's toasts, whose oldest goes as a fourth comes, with the deletion it
// could take back, and whose time runs on while the window is not in front.
//
// Up to three show, one in each of three places: a card, a pill, and the
// deletions that can be taken back. A card or a pill that shows under
// another one waits, without its time running, until that is gone.

// maxCards bounds the cards that wait: more are in 消息.
const maxCards = 8

// shownNote is a notification that shows or waits.
type shownNote struct {
	env.Note
	id     uint64      // its element's key: a note of the same Key that takes its place keeps it
	face   int         // counts the changes of its level, whose content fades in
	notice *app.Notice // what it tells, for its withdrawal; nil for one of the window's own
	count  int
	undos  []env.Note // the deletions of a Deleted, oldest first

	seen  bool          // it was on the screen
	under bool          // it was there before the dialog that shows, and waits for its end
	spent time.Duration // of its time
	tell  bool          // to be read out as it shows
	buzz  bool          // to be felt as it shows
	fresh bool          // not laid out yet as it is

	off           ui.Point       // how far a finger has dragged it
	way           ui.Orientation // it goes since, 0 for none yet
	gone          bool           // dragged away
	cut, cutTitle bool           // one of its texts, or its title, did not fit
	tight         tightFor       // the card was too high for its explanation to keep its lines
	split         tightFor       // the title had no room beside the button
	deaf          time.Time      // until when its buttons do nothing
	stays         bool           // it goes only with what it tells, or by the user
	over          bool           // what goes on is over
	until         time.Time      // when it goes, over, unless what came of it takes its place
}

// tightFor is a window for which something of a card did not fit.
type tightFor struct{ wide, high, scale float32 }

func tightOf(c *ui.Context) tightFor {
	w, h := c.Size()
	return tightFor{w, h, env.TextScale(c)}
}

// notes are the window's notifications. UI thread, but for away.
type notes struct {
	last  uint64
	cards []*shownNote // oldest first
	pills []*shownNote // those that go on, oldest first, and one Done
	undo  *shownNote

	at    time.Time    // of the last build
	timed []*shownNote // whose time ran since then
	away  awayTime

	place app.NoticePlace // the page shown (saidOn)
	below bool            // a tablet's dialog shows (under)

	keys noteKeys
	top  *shownNote // the card that showed in the last build
	fit  noteFit
}

// noteFit is what the notifications leave out to fit in the window, for as long
// as they are the same.
type noteFit struct {
	win   tightFor
	list  []*shownNote
	level int // 1: explanations; 2: the pill, too; 3: a title's second line
	wait  int // for so many builds the heights are still of what was before
}

// fits returns list without what does not fit in the window (squeeze).
func (q *notes) fits(c *ui.Context, list []*shownNote) []*shownNote {
	f := &q.fit
	f.wait = max(0, f.wait-1)
	if at := tightOf(c); f.win != at || !slices.Equal(f.list, list) {
		*f = noteFit{win: at, list: slices.Clone(list), wait: 1}
	}
	if f.wait > 0 {
		c.Invalidate()
	}
	if f.level < 2 || len(list) < 3 {
		return list
	}
	return []*shownNote{list[0], list[2]}
}

// squeeze has the notifications, too high for the window, take less room.
func (q *notes) squeeze(c *ui.Context) {
	if f := &q.fit; f.wait == 0 && f.level < 3 {
		f.level++
		f.wait = 2
		c.Invalidate()
	}
}

// uncoverDeaf is for how long a card does not answer to a click once it came
// from under another one: it is where that was, and nobody has read it.
const uncoverDeaf = 500 * time.Millisecond

// uncover notes that list's card came from under the one that went.
func (q *notes) uncover(c *ui.Context, list []*shownNote) {
	var card *shownNote
	if len(list) > 0 && !list[0].pill() {
		card = list[0]
	}
	if was := q.top; card != nil && was != nil && card.id != was.id && !slices.Contains(q.cards, was) {
		card.deaf = c.Now().Add(uncoverDeaf)
	}
	q.top = card
}

// putBack has those that list does not show be in their place as they show
// again: one that another covers as a finger drags it is not told of its end.
func (q *notes) putBack(list []*shownNote) {
	for _, m := range slices.Concat(q.cards, q.pills) {
		if !slices.Contains(list, m) {
			m.off, m.way = ui.Point{}, 0
		}
	}
}

// covered reports whether m was under another card just now.
func (m *shownNote) covered(c *ui.Context) bool { return c.Now().Before(m.deaf) }

// awayTime is how long the window was out of sight, or behind another one,
// where no build says so.
type awayTime struct {
	sync.Mutex
	since time.Time // zero while the window is in front
	total time.Duration
}

func (a *awayTime) set(away bool) {
	a.Lock()
	defer a.Unlock()
	switch {
	case away && a.since.IsZero():
		a.since = time.Now()
	case !away && !a.since.IsZero():
		a.total += time.Since(a.since)
		a.since = time.Time{}
	}
}

// take returns how long it was away since the last take.
func (a *awayTime) take() time.Duration {
	a.Lock()
	defer a.Unlock()
	d := a.total
	a.total = 0
	if !a.since.IsZero() {
		now := time.Now()
		d += now.Sub(a.since)
		a.since = now
	}
	return d
}

// isPill reports whether n shows in one line: that something is done or goes
// on needs no more.
func isPill(n env.Note) bool {
	return n.Level == env.Doing || n.Level == env.Done && n.Detail == "" && n.Raw == ""
}

// rank orders the cards: what the user has to know, or to answer, before news.
func rank(l env.Level) int {
	switch l {
	case env.Ask:
		return 2
	case env.Attention, env.Todo:
		return 1
	}
	return 0
}

// add shows n, which tells notice unless that is nil. One of the same Key takes
// the place of the one that shows, where that is.
func (q *notes) add(n env.Note, notice *app.Notice) {
	if n.Level == env.Deleted {
		q.addUndo(n)
		return
	}
	n.Key = n.MergeKey()
	next := &shownNote{Note: n, notice: notice, count: max(1, n.Count), tell: true, buzz: true, fresh: true}
	// What needs the user and is kept nowhere stays until it is seen to.
	next.stays = notice != nil && notice.Record == app.RecordNone && next.alert()
	list, other := &q.cards, &q.pills
	if isPill(n) {
		list, other = &q.pills, &q.cards
	}
	same := func(m *shownNote) bool { return m.Key == n.Key }
	*other = slices.DeleteFunc(*other, same)
	if i := slices.IndexFunc(*list, same); i >= 0 {
		old := (*list)[i]
		next.id, next.face, next.seen, next.under = old.id, old.face, old.seen, old.under && n.Unasked
		if old.Level != n.Level {
			next.face++
		} else {
			next.tell, next.buzz = old.tell || n.Level != env.Doing, old.buzz
			if n.Count == 0 && old.Title == n.Title {
				next.count = old.count + 1
			}
		}
		*list = slices.Delete(*list, i, i+1)
	} else {
		q.last++
		next.id = q.last
	}
	var over []*shownNote
	if n.Level == env.Done && isPill(n) { // takes the place of the Done before
		for _, m := range q.pills {
			if m.Level == env.Done {
				over = append(over, m)
			}
		}
	}
	*list = append(*list, next)
	if len(q.cards) > maxCards {
		i := 0
		for j, m := range q.cards[:len(q.cards)-1] {
			if rank(m.Level) < rank(q.cards[i].Level) {
				i = j
			}
		}
		over = append(over, q.cards[i])
	}
	for _, m := range over {
		q.close(m)
	}
}

// addUndo adds a deletion to those that can be taken back, all of which have
// their whole time again.
func (q *notes) addUndo(n env.Note) {
	if q.undo == nil {
		q.last++
		q.undo = &shownNote{id: q.last}
	}
	u := q.undo
	u.undos = append(u.undos, n)
	u.spent, u.count, u.tell, u.fresh = 0, 1, true, true
	q.timed = slices.DeleteFunc(q.timed, func(m *shownNote) bool { return m == u }) // what went by before is not of it
	q.nameUndo()
}

// nameUndo has the note of the deletions say what they are.
func (q *notes) nameUndo() {
	u := q.undo
	u.Note = env.Note{Level: env.Deleted, Title: u.undos[len(u.undos)-1].Title, Action: u.undos[0].Action}
	if n := len(u.undos); n > 1 {
		u.Title = i18n.Tn(n, "已删除 %d 项", n)
	}
	all := slices.Clone(u.undos)
	u.OnAction = func() {
		for _, d := range slices.Backward(all) {
			d.OnAction()
		}
		env.Haptic(env.HapticLight)
	}
	u.OnClose = func() {
		for _, d := range all {
			if d.OnClose != nil {
				d.OnClose()
			}
		}
	}
}

// close takes m away and tells its owner.
func (q *notes) close(m *shownNote) {
	gone := func(x *shownNote) bool { return x == m }
	if q.undo == m {
		q.undo = nil
	} else if n := len(q.cards) + len(q.pills); n > 0 {
		q.cards, q.pills = slices.DeleteFunc(q.cards, gone), slices.DeleteFunc(q.pills, gone)
		if len(q.cards)+len(q.pills) == n {
			return // gone already
		}
	} else {
		return
	}
	if m.OnClose != nil {
		m.OnClose()
	}
}

// overWait is how long what goes on, over, waits for what came of it, which the
// service tells next, to take its place.
const overWait = 300 * time.Millisecond

// withdraw takes away what shows of n, which holds no longer.
func (q *notes) withdraw(n app.Notice) {
	for _, m := range slices.Concat(q.cards, q.pills) {
		switch {
		case m.notice == nil || !m.notice.Same(n):
		case m.Level == env.Doing:
			m.over = true
		default:
			q.close(m)
		}
	}
}

// listed takes away the cards that say what m has as well, as that shows. It is
// not the user who closes them.
func (q *notes) listed(m app.Messages) {
	q.cards = slices.DeleteFunc(q.cards, func(x *shownNote) bool {
		same := func(y app.Message) bool { return y.Same(*x.notice) }
		return x.notice != nil && cardListed(*x.notice) && (slices.ContainsFunc(m.Pending, same) || slices.ContainsFunc(m.Recent, same))
	})
}

// saidOn takes away the cards that say what the page at p, which the window
// shows now, says as well (said). What goes on is only left out there
// (showing).
func (q *notes) saidOn(p app.NoticePlace, said func(app.Notice) bool) {
	if q.place == p {
		return
	}
	q.place = p
	q.cards = slices.DeleteFunc(q.cards, func(m *shownNote) bool { return m.notice != nil && said(*m.notice) })
}

// cardListed reports whether 消息, open, has n instead of a card.
func cardListed(n app.Notice) bool {
	return n.Record != app.RecordNone && (n.Form == app.FormCard || n.Form == app.FormNone)
}

// serviceBack takes away what went on in the service process that is no more,
// as nobody will say that it is over, and what told that it was away.
func (q *notes) serviceBack() {
	for _, m := range slices.Concat(q.cards, q.pills) {
		if m.notice != nil && (m.Level == env.Doing || m.notice.Event == app.EvServiceSilent) {
			q.close(m)
		}
	}
}

// versionsMatch takes away what told that the service and the window are of
// different versions.
func (q *notes) versionsMatch() {
	q.withdraw(app.NewNotice(app.EvServiceOld, "", ""))
	q.withdraw(app.NewNotice(app.EvWindowOld, "", ""))
}

// count has the time run on for what showed since the last build, and takes
// away what is over.
func (q *notes) count(c *ui.Context) {
	now := c.Now()
	d, away := now.Sub(q.at), q.away.take()
	for _, m := range q.timed {
		if m.Level == env.Deleted {
			m.spent += d // it is deleted when it says, wherever the user is
		} else {
			m.spent += max(0, d-away)
		}
	}
	q.at, q.timed = now, q.timed[:0]
	for _, m := range slices.Concat(q.cards, q.pills) {
		if m.over && m.until.IsZero() {
			m.until = now.Add(overWait)
		}
		if m.over {
			if left := m.until.Sub(now); left > 0 {
				c.After(left)
			} else {
				q.close(m)
			}
			continue
		}
		if m.Over != nil && m.Over() || m.timed() && m.spent >= m.Timeout() {
			q.close(m)
		}
	}
	if u := q.undo; u != nil {
		if n := len(u.undos); n > 0 {
			u.undos = slices.DeleteFunc(u.undos, func(d env.Note) bool { return d.Over != nil && d.Over() })
			switch {
			case len(u.undos) == 0:
				q.undo = nil
			case len(u.undos) != n:
				q.nameUndo()
			}
		}
		if u.spent >= u.Timeout() {
			q.close(u)
		}
	}
}

// under has the cards that are there as a tablet's dialog opens wait until it is
// closed. With the keyboard up there is no room for one beside the dialog, or
// above it.
func (q *notes) under(dialog bool) {
	if q.below != dialog {
		q.below = dialog
		for _, m := range q.cards {
			m.under = dialog
		}
	}
}

// showing returns the notes that show, from top to bottom, and how many cards
// are under the one that does. wait holds back the cards that came by
// themselves and did not show yet, and those a dialog came over (under).
func (q *notes) showing(wait bool) (list []*shownNote, more int) {
	var card *shownNote
	for _, m := range q.cards {
		if wait && (m.under || m.Unasked && !m.seen) {
			continue
		}
		if more++; card == nil || rank(m.Level) >= rank(card.Level) {
			card = m
		}
	}
	if card != nil {
		list = append(list, card)
	}
	var pill *shownNote
	for _, m := range q.pills {
		if (m.notice == nil || !m.notice.SaidOn(q.place)) && (pill == nil || pill.Level != env.Done) {
			pill = m
		}
	}
	if pill != nil {
		list = append(list, pill)
	}
	if q.undo != nil {
		list = append(list, q.undo)
	}
	return list, max(0, more-1)
}

// run has the time of list run until the next build, which it asks for as one
// of them is over, or as a second of it is, where that is said in numbers
// (env.LevelBadge). hold stops it, and so does a window that is not in front,
// but for the deletions': their time runs then in any case.
func (q *notes) run(c *ui.Context, list []*shownNote, hold, front bool) {
	next := time.Duration(0)
	by := func(d time.Duration) {
		if next == 0 || d < next {
			next = max(d, time.Millisecond)
		}
	}
	second := func(left time.Duration) {
		if left > 0 && c.Preferences().ReduceMotion {
			by((left-1)%time.Second + 1)
		}
	}
	for _, m := range list {
		if m.Left != nil && (m.Runs == nil || m.Runs()) {
			left, _ := m.Left()
			second(left)
		}
		stop := hold || !front
		if m.Level == env.Deleted {
			stop = hold && front
		}
		if stop || !m.timed() {
			continue
		}
		q.timed = append(q.timed, m)
		left := m.Timeout() - m.spent
		by(left)
		if m.Level == env.Deleted {
			second(left)
		}
	}
	if next > 0 {
		c.After(next)
	}
}

// timed reports whether m goes by itself after a time.
func (m *shownNote) timed() bool { return !m.stays && m.Timeout() > 0 }

// runs reports whether m's time runs since this build.
func (q *notes) runs(m *shownNote) bool { return slices.Contains(q.timed, m) }

// noteKeys is where the keyboard's focus is among the notifications, and how
// it goes back.
type noteKeys struct {
	mark uint64 // the key of the element that remembers where the focus was
	on   bool   // F6 brought the focus here
	in   uint64 // the note that had it in the last build, 0 for none
	held bool   // and one who uses the keyboard gave it to that
}
