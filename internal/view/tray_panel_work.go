package view

import (
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"lanflow/internal/view/env"
)

// trayWork is what the tray's panel has under way. The tray keeps it, not the
// panel: the system's prompt for a password takes the focus, which closes the
// panel, and one opened meanwhile shows how the work stands.
type trayWork struct {
	h host
	e *env.Env // for what env does in a window: TUN's helper, the permissions

	mu    sync.Mutex
	queue []func()   // for the UI thread, before the next build
	panel *trayPanel // the one that shows; nil for none

	// UI thread only.
	portFor  string // the port conflict another port was looked for
	port     int    // that port; 0 for none
	portBusy bool
}

// trayAsk is what the panel says before the helper of TUN is installed.
type trayAsk struct {
	reinstall bool
	ok        string // the button's label
	onOK      func()
	built     int // how many times it was built
}

func newTrayWork(h host) *trayWork {
	w := &trayWork{h: h}
	w.e = &env.Env{
		RunThen: w.runThen,
		Go:      func(fn func()) { go fn() },
		Redraw:  w.redraw,
		// The only question asked here is TUN's, of its helper (env.SetTUN):
		// the panel puts it in its card, in words of its own.
		Confirm: func(_, _, ok string, _ bool, onOK func()) { w.ask(ok, onOK) },
		// The keychain is not for that card.
		AskKeychain: func(on bool) {
			if h.startWindow(tunArg(on)) != nil {
				h.failed(env.Failure(tunFailed(on), keychainMissing()))
			}
		},
	}
	if h != nil {
		w.e.API = h.hostAPI()
		w.e.Toast = func(msg string, isErr bool) {
			if isErr {
				h.failed(env.Note{Level: env.Attention, Title: msg})
			}
		}
		// The host has no button for it, and does not tell when it closes.
		w.e.Notify = func(n env.Note) {
			if n.Level == env.Attention {
				h.failed(n)
			}
			if n.OnClose != nil {
				n.OnClose()
			}
		}
	}
	return w
}

// trayOS is the system whose panel h shows: runtime.GOOS, but for a test that
// looks at the Mac's elsewhere.
func trayOS(h host) string {
	if h != nil && h.mac() {
		return "darwin"
	}
	return runtime.GOOS
}

// trayWayland reports whether GTK shows the app's windows on Wayland, as getenv
// tells: it is what GTK tries first. There the compositor places the panel, and
// is taken to leave its top where it is as its height changes.
func trayWayland(getenv func(string) string) bool {
	switch first, _, _ := strings.Cut(getenv("GDK_BACKEND"), ","); first {
	case "", "*":
		return getenv("WAYLAND_DISPLAY") != ""
	default:
		return first == "wayland"
	}
}

// setOS has the panel be goos's: its shortcuts, whether it has TUN, its shape.
func (p *trayPanel) setOS(goos string) {
	p.os, p.centered = goos, goos == "linux"
	e := p.work.e
	e.Mac, e.Windows, e.Linux = goos == "darwin", goos == "windows", goos == "linux"
}

// runThen is Env.RunThen. The host runs job and hears of no error: done does.
func (w *trayWork) runThen(job func() error, done func(err error)) {
	ended := func(err error) {
		w.post(func() {
			if done != nil {
				done(err)
			}
		})
	}
	if job == nil {
		ended(nil)
		return
	}
	w.h.runJob("", func() error { ended(job()); return nil }, "")
}

// post has fn run on the UI thread: before the panel is next built, or without
// one as soon as the app comes to it.
func (w *trayWork) post(fn func()) {
	w.mu.Lock()
	w.queue = append(w.queue, fn)
	w.mu.Unlock()
	if w.h.live() {
		go mygo.RunOnMain(w.drain)
	}
	w.redraw()
}

// drain runs what was posted. UI thread only.
func (w *trayWork) drain() {
	w.mu.Lock()
	queue := w.queue
	w.queue = nil
	w.mu.Unlock()
	for _, fn := range queue {
		fn()
	}
	if len(queue) > 0 && w.h.live() {
		w.redraw() // View may have been built before
	}
}

func (w *trayWork) shows(p *trayPanel) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.panel = p
}

// gone is told that p closed.
func (w *trayWork) gone(p *trayPanel) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.panel == p {
		w.panel = nil
	}
}

func (w *trayWork) shown() *trayPanel {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.panel
}

func (w *trayWork) redraw() {
	if p := w.shown(); p != nil && p.redraw != nil {
		p.redraw()
	}
}

// ask puts the question about TUN's helper, which is to turn it on, into the
// panel that shows. Where that has closed meanwhile the window asks.
func (w *trayWork) ask(ok string, onOK func()) {
	p := w.shown()
	if p == nil {
		w.h.showWindow(OpenTUN)
		return
	}
	p.tunAsk = &trayAsk{reinstall: w.e.API.Status().HelperReinstall, ok: ok, onOK: onOK}
	w.redraw()
}

// turnTUN switches TUN, asking about its helper first when that is missing or
// has to be installed anew.
func (w *trayWork) turnTUN(on bool) { env.SetTUN(w.e, on, w.tunDone(on)) }

// tunDone tells how it went; that the user closed the system's prompt is nothing
// to tell.
func (w *trayWork) tunDone(on bool) func(err error) { return tunWent(w.h, on, w.h.failed) }
