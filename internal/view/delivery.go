package view

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/platform/notify"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// Where the service's notices are told (specs/notifications §1): in the window
// while that is in front, by the system otherwise, and never by both. The
// process that has the service decides, as it is there without a window: the
// service process, or the only one (docs/service-split.md S2).

// sysNote is a notification of the system.
type sysNote struct {
	// Key is what it is to the system: another one with it takes its place,
	// and withdrawing it takes it away, those of an earlier run too. It is the
	// Key of its notice, which says where a click leads (ClickedNotification).
	// "" for one that nothing replaces.
	Key         string
	Title, Body string
	Silent      bool
	// Click runs as it is clicked while this process lives, for one without a
	// Key.
	Click func()
}

const (
	// focusLag is for how long the window may take to say that it came to the
	// front or left it: what is told meanwhile goes by what it says then.
	focusLag = 300 * time.Millisecond
	// windowComes is how long a window on its way may take to show, before
	// what it was to tell goes to the system.
	windowComes = 10 * time.Second
	// showWait bounds giving one to the system, which may not answer.
	showWait = 10 * time.Second
)

// delivery shows the notices as notifications of the system while the window
// is not in front, and takes away those that hold no longer. Every method is
// safe from any goroutine and returns at once: the system is asked on another
// one, one thing after the other, so that a withdrawal comes after what it
// withdraws.
type delivery struct {
	// allowed is whether the system lets Lanflow notify. Showing one without
	// that would have the system ask the user.
	allowed func() app.PermissionState
	// wants is whether the user wants those of the category told by the system
	// (常规 › 系统通知).
	wants func(app.NoticeCategory) bool
	// pending are the keys of what waits for the user in 消息, nil for none to
	// follow (messagesChanged).
	pending func() []string
	// told is called as the system shows an agent's request, and untold for one
	// that nobody shows: the window is not in front, and the system does not
	// take it or the user does not want it to. That opens the window
	// (specs/notifications §8), and never asks for the permission.
	told, untold func(ask string)

	// Replaced in tests.
	now   func() time.Time
	after func(time.Duration, func())
	work  func(func()) // runs the queue

	mu     sync.Mutex
	show   func(sysNote) error // nil until the app runs (start)
	remove func(key string)
	window bool // one is attached (windowAttached)
	front  bool
	coming time.Time // until when a window is expected, zero for none
	// held are the notices the system is not told of yet, or not at all: the
	// window has them, or is to have them.
	held  []heldNotice
	shown map[string]shownNotice // by key, those of this run
	gone  map[string]bool        // keys taken away, and not shown since
	waits []string               // what pending said last
	jobs  []func()
	busy  bool // somebody runs them
}

type heldNotice struct {
	app.Notice
	at     time.Time
	window bool // the window was in front
}

type shownNotice struct {
	app.Notice
	at time.Time
}

func newDelivery(allowed func() app.PermissionState) *delivery {
	return &delivery{allowed: allowed, wants: func(app.NoticeCategory) bool { return true }, told: func(string) {}, untold: func(string) {}, now: time.Now, after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) },
		work: func(fn func()) { go fn() }, shown: map[string]shownNotice{}, gone: map[string]bool{}}
}

// notifySwitches are delivery.wants as the settings of api have it.
func notifySwitches(api app.API) func(app.NoticeCategory) bool {
	return func(c app.NoticeCategory) bool { return app.NotifyOn(api.Settings(), c) }
}

// pendingKeys are the keys of what waits for the user in 消息 of api.
func pendingKeys(api app.API) func() []string {
	return func() (keys []string) {
		for _, m := range api.Messages().Pending {
			keys = append(keys, m.Key)
		}
		return keys
	}
}

// start has the notices shown by show and taken away by remove, those from
// before too. Without it nothing is: there is no app the system knows. Where
// the window is, or that one comes, is told before: what waited goes at once.
func (d *delivery) start(show func(sysNote) error, remove func(key string)) {
	d.with(func() {
		if d.show == nil {
			d.show, d.remove = show, remove
			if d.pending != nil {
				d.waits = d.pending()
			}
		}
	})
}

// with runs fn under the lock, decides anew what is told, and has the queue
// run.
func (d *delivery) with(fn func()) {
	d.mu.Lock()
	fn()
	d.decide()
	run := len(d.jobs) > 0 && !d.busy
	d.busy = d.busy || run
	d.mu.Unlock()
	if run {
		d.work(d.runJobs)
	}
}

func (d *delivery) runJobs() {
	for {
		d.mu.Lock()
		if len(d.jobs) == 0 {
			d.jobs, d.busy = nil, false
			d.mu.Unlock()
			return
		}
		job := d.jobs[0]
		d.jobs = d.jobs[1:]
		d.mu.Unlock()
		job()
	}
}

// tell takes a notice of the service, also one that says that another is over.
func (d *delivery) tell(n app.Notice) {
	d.with(func() {
		tells := n.System && !n.Resolved
		d.held = slices.DeleteFunc(d.held, func(h heldNotice) bool { return n.Same(h.Notice) || tells && n.Key == h.Key })
		if n.Resolved {
			d.withdraw(n)
		} else if tells {
			d.held = append(d.held, heldNotice{Notice: n, at: d.now()})
		}
	})
}

// withdraw takes away the system's notification of n. One of a notice that is
// not known is from an earlier run. Under the lock.
func (d *delivery) withdraw(n app.Notice) {
	if m, ok := d.shown[n.Key]; ok && !m.Same(n) || !ok && d.gone[n.Key] && n.System {
		return // another one of its key, or gone already
	}
	if !n.System { // never shown, or the system shows another in its place
		delete(d.shown, n.Key)
		delete(d.gone, n.Key)
		return
	}
	d.take(n.Key)
}

func (d *delivery) take(key string) {
	delete(d.shown, key)
	if remove := d.remove; remove != nil {
		d.gone[key] = true
		d.jobs = append(d.jobs, func() { remove(key) })
	}
}

// messagesChanged takes away what tells of something that waits in 消息 no
// longer: the user ignored it there, or it is over.
func (d *delivery) messagesChanged() {
	d.with(func() {
		if d.pending == nil || d.show == nil {
			return
		}
		was := d.waits
		d.waits = d.pending() // under the lock: what is told from now on is in it
		for _, key := range was {
			if slices.Contains(d.waits, key) {
				continue
			}
			d.held = slices.DeleteFunc(d.held, func(h heldNotice) bool { return h.Key == key && h.Record == app.RecordPending })
			if m, ok := d.shown[key]; !d.gone[key] && (!ok || m.Record == app.RecordPending) {
				d.take(key)
			}
		}
	})
}

// setFront is told whether the window is in front; one that is gone is not.
func (d *delivery) setFront(front bool) {
	d.with(func() {
		d.coming = time.Time{}
		if front && !d.front {
			for key, m := range d.shown { // the window had it already, or has it now
				if d.now().Sub(m.at) <= focusLag {
					d.take(key)
				}
			}
		}
		d.front = front
	})
}

// expectWindow has what comes wait for a window that is being opened, until
// that says where it is (setFront): in front it shows it itself, behind others
// the system does. One that is there already is not to say so again.
func (d *delivery) expectWindow() {
	d.with(func() {
		if !d.window && !d.front {
			d.await()
		}
	})
}

// windowAttached is told of a new window, or of one that is back: what is known
// of the place of the one before, which may have gone without a word, is void.
func (d *delivery) windowAttached() {
	d.with(func() {
		d.window, d.front = true, false
		d.await()
	})
}

// windowGone is told that the window attached is gone.
func (d *delivery) windowGone() {
	d.with(func() { d.window, d.front, d.coming = false, false, time.Time{} })
}

func (d *delivery) await() {
	d.coming = d.now().Add(windowComes)
	d.after(windowComes, func() { d.with(func() {}) })
}

// noWindow is told that the window expected does not come.
func (d *delivery) noWindow() {
	d.with(func() {
		if !d.window {
			d.coming = time.Time{}
		}
	})
}

// inFront reports whether the window is in front, as far as is known.
func (d *delivery) inFront() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.front
}

// permissionChanged decides anew what waited for the permission to be known.
func (d *delivery) permissionChanged() { d.with(func() {}) }

// decide tells the system of what is its to tell. Under the lock.
func (d *delivery) decide() {
	now := d.now()
	had := func(h heldNotice) bool { return h.window && now.Sub(h.at) > focusLag }
	// An agent's request is told again as the window leaves the front: it waits
	// for a minute only.
	late := func(h heldNotice) bool { return had(h) && h.Event != app.EvAgentAsks }
	if d.front {
		for i := range d.held {
			d.held[i].window = true
		}
		d.held = slices.DeleteFunc(d.held, late)
		return
	}
	if len(d.held) == 0 || d.show == nil || now.Before(d.coming) {
		return
	}
	d.held = slices.DeleteFunc(d.held, late) // the window had it
	st := d.allowed()
	d.held = slices.DeleteFunc(d.held, func(h heldNotice) bool {
		unwanted := !d.wants(h.Category)
		if m, ok := d.shown[h.Key]; unwanted && ok && !m.Same(h.Notice) {
			d.take(h.Key) // h came in its place
		}
		if h.Event != app.EvAgentAsks {
			return unwanted
		}
		if st.Given() && !unwanted {
			return false
		}
		if !had(h) {
			d.jobs = append(d.jobs, func() { d.untold(h.Subject) })
		}
		return true
	})
	if st == perm.Unknown {
		return // not found out yet (permissionChanged)
	}
	held := d.held
	d.held = nil
	if !st.Given() {
		return // it is in 消息, and the window opens with it (missedNotice)
	}
	for _, h := range held {
		d.send(h.Notice)
	}
}

// send gives n to the system. The same one again is not told twice while it
// stands; when it says something else, that takes its place without a sound. But
// what the user just did and failed is told each time. Under the lock.
func (d *delivery) send(n app.Notice) {
	note := noticeSysNote(n)
	if m, ok := d.shown[n.Key]; ok && m.Same(n) && n.Event != app.EvTrayFailed {
		was := noticeSysNote(m.Notice)
		if was.Title == note.Title && was.Body == note.Body {
			return
		}
		note.Silent = true
	}
	mine := shownNotice{n, d.now()}
	d.shown[n.Key] = mine
	delete(d.gone, n.Key)
	show := d.show
	d.jobs = append(d.jobs, func() {
		err := show(note)
		if err == nil {
			if n.Event == app.EvAgentAsks {
				d.told(n.Subject)
			}
			return
		}
		log.Printf("lanflow: notification %q: %v", note.Title, err)
		d.mu.Lock()
		if m, ok := d.shown[n.Key]; ok && m.at.Equal(mine.at) && m.Same(n) {
			delete(d.shown, n.Key)
		}
		d.mu.Unlock()
		if n.Event == app.EvAgentAsks {
			d.untold(n.Subject)
		}
	})
}

// direct shows a notification that is no notice's, wherever the window is, in the
// place of a notice's with its key, if any: of what the user just did, which goes
// by the switch 连接中断.
func (d *delivery) direct(note sysNote) {
	d.with(func() {
		if d.show == nil || !d.allowed().Given() || !d.wants(app.CategoryConn) {
			return
		}
		if note.Key != "" { // withdrawing the notice must not take this one
			delete(d.shown, note.Key)
			d.gone[note.Key] = true
		}
		show := d.show
		d.jobs = append(d.jobs, func() {
			if err := show(note); err != nil {
				log.Printf("lanflow: notification %q: %v", note.Title, err)
			}
		})
	})
}

// noticeSysNote is n as a notification of the system. Only what failed, needs
// the user or is an agent's question makes a sound (specs/notifications §7).
func noticeSysNote(n app.Notice) sysNote {
	note := sysNote{Key: n.Key, Title: firstNonEmpty(n.Title, n.Detail), Body: n.Detail,
		Silent: n.Level != app.NoticeFailed && n.Level != app.NoticeAttention && n.Category != app.CategoryAsks}
	if note.Title == note.Body {
		note.Body = ""
	}
	return note
}

// openNotice begins what a window is asked to open for a click on a notice's
// notification; the notice's key follows (Shell.Open).
const openNotice = "notice:"

// openAsk begins what the window is asked to open for an agent's request that
// nothing else can tell the user of; its ID follows.
const openAsk = "ask:"

// ClickedNotification is what the window is to open (Shell.Open) for a click on
// the system's notification id, which may be one of an earlier run. ok is false
// for one that is no notice's.
func ClickedNotification(id string) (arg string, ok bool) {
	if app.PlaceOf(id) == app.NoPlace {
		return "", false
	}
	return openNotice + id, true
}

// OnNotificationClick has fn told what to open (Shell.Open) as the user clicks
// a notice's notification, one of an earlier run too, whose click may have
// started the app. Every process that may get the click calls it, as the system
// does not say which one will; before mygo.App.Run.
func OnNotificationClick(fn func(arg string)) {
	clicked := func(id string) {
		if arg, ok := ClickedNotification(id); ok {
			fn(arg)
		}
	}
	mygo.App.OnNotificationClick(clicked)
	nativeOnClick(clicked)
}

// openClicked opens what arg, made by ClickedNotification or with openAsk, is
// about; false for any other arg. It may come from a link or from the command line
// as well: an agent's request does not take an answer at once.
func (s *Shell) openClicked(arg string) bool {
	if id, ok := strings.CutPrefix(arg, openAsk); ok {
		s.bringAsk(id, true)
		return true
	}
	key, ok := strings.CutPrefix(arg, openNotice)
	if !ok {
		return false
	}
	s.post(s.closeMessages) // which would cover it
	if id, ok := app.AgentAskOf(key); ok {
		s.bringAsk(id, true)
	} else {
		s.post(func() { s.openPlace(app.PlaceOf(key)) })
	}
	return true
}

// linkPlaces are where a link may lead: they only show something in the window.
// An agent's question is answered there, not by the link.
var linkPlaces = []app.NoticePlace{app.PlaceOverview, app.PlaceProxies, app.PlaceSubs, app.PlaceCapture,
	app.PlaceSync, app.PlaceTUN, app.PlaceCores, app.PlaceAuth, app.PlaceRecovery, app.PlaceAgentAsks}

// OpenLink opens a lanflow:// or clash:// link: the import dialog, or on Windows
// what a notification is about, whose click comes as a link. A web page can
// make that one up. So all it does is show the window, at one of linkPlaces if
// it has the key of a notification.
func (s *Shell) OpenLink(link string) {
	if s.opts.Windows {
		if key, ok := notify.LinkKey(link); ok {
			if arg, ok := ClickedNotification(key); ok && slices.Contains(linkPlaces, app.PlaceOf(key)) {
				s.openClicked(arg)
			} else {
				log.Printf("lanflow: a link to no notification: %q", link)
			}
			s.ShowWindow()
			return
		}
	}
	s.OpenImportLink(link)
}

// systemShow gives n to the system, and waits until that has it. On macOS and
// iOS the first one asks for the permission when nobody has yet: only delivery
// calls it, once the permission is given.
func systemShow(n sysNote) error {
	n.Title, n.Body = env.Shown(n.Title), env.Shown(n.Body) // its font is the one text has here
	if done, err := nativeShow(n); done {
		return err
	}
	x := mygo.NewNotification(mygo.NotificationOptions{ID: n.Key, Title: n.Title, Body: n.Body, Silent: n.Silent})
	if n.Click != nil {
		x.OnClick(func() {
			n.Click()
			x.Close()
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), showWait)
	defer cancel()
	return x.ShowContext(ctx)
}

// systemRemove takes away the notification key, one of an earlier run too where
// the system can.
func systemRemove(key string) {
	if nativeRemove(key) {
		return
	}
	mygo.NewNotification(mygo.NotificationOptions{ID: key}).Close()
}
