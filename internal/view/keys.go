package view

import (
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"

	"github.com/egoist/mygo"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
	"lanflow/internal/view/hotkey"
)

// keys are the global shortcuts a host registered with the system
// (Settings.GlobalShortcut for the system proxy, Settings.Shortcuts for
// the other actions). A refused combination keeps the previous keys and is
// reported; the settings page asks before it saves (hotkey.Register).
type keys struct {
	h       host
	mu      sync.Mutex
	bound   map[string]string // action → accelerator registered with the system, or queued
	syncing bool

	// A Wayland desktop is sent all the shortcuts at once, and answers about
	// each. One registered while it asks the user is not in the question, yet
	// is reported without keys as the question closes. So it is asked about
	// one new shortcut at a time, and the others queue until it has answered.
	waiting map[string]string // confirmed ones registered, not answered yet: action → accelerator
	asked   shortcut          // the new one it asks about, registered until it answers; zero for none
	queue   []shortcut        // to register next: confirmed ones first
	held    map[string]string // confirmed ones reported without keys since it asks

	// before has, of a new shortcut that the user recorded, what the settings had
	// for the action and the ones recorded since that may be about to be saved:
	// until it is saved itself or answered, settings that say one of them do not
	// take it away again (follow).
	before map[string][]string

	// cleared has what the settings had for an action whose shortcut the user
	// cleared: until that is saved, it does not wait for the desktop (wanted).
	cleared map[string]string
}

// shortcut is the accelerator of an action.
type shortcut struct {
	action, acc string
	isNew       bool // the desktop will ask about it (unconfirmed)
}

func (s shortcut) is(action, acc string) bool { return s.action == action && s.acc == acc }

func newKeys(h host) *keys {
	k := &keys{h: h, bound: map[string]string{}, waiting: map[string]string{}, held: map[string]string{}, before: map[string][]string{}, cleared: map[string]string{}}
	if perm.Wayland() {
		perm.SetShortcutRetry(k.rebind, k.asking, k.unasked)
	}
	return k
}

// globalShortcuts registers the shortcuts: mygo's, but for tests.
type globalShortcuts interface {
	RegisterWith(acc string, o mygo.GlobalShortcutOptions, fn func()) error
	Unregister(acc string)
	IsRegistered(acc string) bool
}

var shortcutSystem globalShortcuts = mygo.GlobalShortcut

// onMain runs fn on the main thread (a variable for tests, which have no app).
var onMain = mygo.RunOnMain

// unconfirmed reports whether binding acc to action would have a Wayland
// desktop ask, which only a click of the user's may do.
func (k *keys) unconfirmed(action, acc string) bool {
	return perm.Wayland() && k.h.hostAPI().UIState().ShortcutsConfirmed[action] != acc
}

// follow binds the keys the settings have for action, as nobody clicked for
// it: of one the desktop has not confirmed only the keys of before go.
func (k *keys) follow(action, acc string) error {
	bound := k.get(action)
	if perm.Wayland() {
		if k.unsaved(action, acc) {
			return nil
		}
		switch {
		case acc == "" && bound == "":
			if perm.ShortcutForgotten(action) { // it was refused, and is gone
				k.h.hostAPI().RecheckPermissions()
			}
			return nil
		case acc == "":
		case acc == bound:
			return nil
		case k.unconfirmed(action, acc) && bound == "":
			return nil // waiting; a refusal of it stays said
		case k.unconfirmed(action, acc):
			return k.set(action, "")
		}
	}
	if acc == bound && (acc == "" || !k.h.live() || shortcutSystem.IsRegistered(acc)) {
		return nil
	}
	return k.set(action, acc)
}

// unsaved reports whether acc, what the settings have for action, is of before
// the user recorded the shortcut bound now.
func (k *keys) unsaved(action, acc string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if acc != k.bound[action] && slices.Contains(k.before[action], acc) {
		return true
	}
	delete(k.before, action)
	return false
}

// wanted is the shortcut that set has for action, or none when the user has
// cleared it and that is yet to be saved.
func (k *keys) wanted(set model.Settings, action string) string {
	acc := set.ShortcutOf(action)
	k.mu.Lock()
	defer k.mu.Unlock()
	if c, ok := k.cleared[action]; ok {
		if c == acc {
			return ""
		}
		delete(k.cleared, action)
	}
	return acc
}

// register binds acc to action with the system; on Wayland it queues while
// the desktop is asking.
func (k *keys) register(action, acc string) error {
	s := shortcut{action: action, acc: acc, isNew: k.unconfirmed(action, acc)}
	k.mu.Lock()
	k.bound[action] = acc
	switch {
	case !perm.Wayland():
	case k.asked.is(action, acc): // replaced or cleared, and back before the answer
		k.mu.Unlock()
		return nil
	case !k.free(s):
		if s.isNew {
			k.queue = append(k.queue, s)
		} else {
			k.queue = slices.Insert(k.queue, 0, s)
		}
		k.mu.Unlock()
		return nil
	default:
		k.take(s)
	}
	k.mu.Unlock()
	return k.bind(s)
}

// free reports whether the desktop can be sent s now. The caller holds k.mu,
// here and in take.
func (k *keys) free(s shortcut) bool {
	return k.asked == shortcut{} && (!s.isNew || len(k.waiting) == 0)
}

func (k *keys) take(s shortcut) {
	if s.isNew {
		k.asked = s
	} else {
		k.waiting[s.action] = s.acc
	}
}

// next registers the queued shortcuts whose turn has come.
func (k *keys) next() {
	for {
		k.mu.Lock()
		if len(k.queue) == 0 || !k.free(k.queue[0]) {
			k.mu.Unlock()
			return
		}
		s := k.queue[0]
		k.queue = k.queue[1:]
		k.take(s)
		k.mu.Unlock()
		if err := k.bind(s); err != nil {
			log.Printf("lanflow: shortcut %s %q: %v", s.action, s.acc, err)
		}
	}
}

// bind registers s. A Wayland desktop answers later what it bound, "" for
// nothing; a refusal at once is an answer too.
func (k *keys) bind(s shortcut) error {
	opts := mygo.GlobalShortcutOptions{Description: hotkey.ActionName(s.action)}
	if perm.Wayland() {
		opts.OnKeys = func(keys string) { k.answer(s.action, s.acc, keys != "") }
	}
	err := shortcutSystem.RegisterWith(s.acc, opts, func() { k.run(s.action) })
	if err == nil {
		return nil
	}
	k.mu.Lock()
	current := k.bound[s.action] == s.acc
	if current {
		delete(k.bound, s.action)
		delete(k.before, s.action)
	}
	if k.asked == s {
		k.asked = shortcut{}
	}
	if k.waiting[s.action] == s.acc {
		delete(k.waiting, s.action)
	}
	k.mu.Unlock()
	if current && perm.Wayland() {
		perm.ShortcutAnswered(s.action, false)
		go k.h.hostAPI().RecheckPermissions()
	}
	return err
}

// drop unregisters the shortcut of action, or takes it out of the queue. The
// one the desktop asks about stays registered until the answer, which is how
// the question is known to be over (answer). saved is what the settings still
// have for an action that the user cleared, "" for any other: whoever looks
// finds it asked about or cleared, never waiting for the desktop.
func (k *keys) drop(action, saved string) {
	k.mu.Lock()
	acc := k.bound[action]
	registered := acc != "" && !k.asked.is(action, acc) && !k.queued(action)
	delete(k.bound, action)
	delete(k.waiting, action)
	delete(k.held, action)
	delete(k.before, action)
	if saved != "" {
		k.cleared[action] = saved
	} else {
		delete(k.cleared, action)
	}
	k.queue = slices.DeleteFunc(k.queue, func(s shortcut) bool { return s.action == action })
	k.mu.Unlock()
	if registered {
		shortcutSystem.Unregister(acc)
	}
}

// queued reports whether the shortcut of action is in the queue; the caller
// holds k.mu.
func (k *keys) queued(action string) bool {
	return slices.ContainsFunc(k.queue, func(s shortcut) bool { return s.action == action })
}

// pending reports whether the shortcut of action is asked about or queued.
func (k *keys) pending(action string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.queued(action) || k.asked.action == action && k.bound[action] == k.asked.acc
}

// asking reports whether the answer about any shortcut is still to come.
func (k *keys) asking() bool {
	return slices.ContainsFunc(model.ShortcutActions, k.pending)
}

// answer is what the desktop says it bound for acc of action; on the main
// thread.
func (k *keys) answer(action, acc string, bound bool) {
	k.mu.Lock()
	asked, current := k.asked.is(action, acc), k.bound[action] == acc
	switch {
	case !asked && !current: // replaced meanwhile
		k.mu.Unlock()
		return
	case !asked && !bound && k.asked != shortcut{}:
		// GNOME says so of every shortcut when the user calls the question
		// off: known once the new one has its answer.
		k.held[action] = acc
		k.mu.Unlock()
		return
	}
	delete(k.held, action)
	delete(k.waiting, action)
	if current {
		delete(k.before, action)
	}
	var revoked map[string]string
	if asked {
		if bound {
			revoked = k.held // the question was answered: taken back after all
		}
		k.asked, k.held = shortcut{}, map[string]string{}
		if current && !bound {
			delete(k.bound, action) // waits for 重试
		}
	}
	k.mu.Unlock()
	if current {
		perm.ShortcutAnswered(action, bound)
	}
	for a := range revoked {
		perm.ShortcutAnswered(a, false)
	}
	if asked && !(current && bound) {
		// Without it the desktop binds what it had confirmed, not asking.
		shortcutSystem.Unregister(acc)
	}
	// Before the main thread goes on: the desktop is then sent this change
	// and the one above together.
	k.next()
	go func() { // not on the main thread
		if current {
			k.confirm(action, acc, bound)
		}
		for a, v := range revoked {
			k.confirm(a, v, false)
		}
	}()
}

// confirm remembers what the desktop answered about acc for action.
func (k *keys) confirm(action, acc string, bound bool) {
	api := k.h.hostAPI()
	err := api.UpdateUIState(func(u *model.UIState) {
		m := maps.Clone(u.ShortcutsConfirmed)
		if m == nil {
			m = map[string]string{}
		}
		if bound {
			m[action] = acc
		} else {
			delete(m, action)
		}
		u.ShortcutsConfirmed = m
	})
	if err != nil {
		log.Printf("lanflow: shortcut %s: %v", action, err)
	}
	api.RecheckPermissions()
}

// rebind registers anew the shortcuts that wait for the desktop: those it
// did not confirm and those the system refused. It reports whether any is
// asked about.
func (k *keys) rebind() (asked bool) {
	if !k.h.live() {
		return false
	}
	set := k.h.hostAPI().Settings()
	for _, action := range model.ShortcutActions {
		acc, bound := set.ShortcutOf(action), k.get(action)
		if acc == "" || acc == bound && !k.unconfirmed(action, acc) {
			continue
		}
		asked = true
		onMain(func() {
			k.drop(action, "")
			if err := k.register(action, acc); err != nil {
				log.Printf("lanflow: shortcut %s %q: %v", action, acc, err)
			}
		})
	}
	return asked
}

// unasked returns the actions whose shortcut the desktop has not confirmed, as
// far as it is remembered (confirm).
func (k *keys) unasked() (actions []string) {
	set := k.h.hostAPI().Settings()
	for _, action := range model.ShortcutActions {
		if acc := k.wanted(set, action); acc != "" && k.unconfirmed(action, acc) {
			actions = append(actions, action)
		}
	}
	return actions
}

// get returns the accelerator bound to action, or queued for it ("" = none).
func (k *keys) get(action string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.bound[action]
}

func (k *keys) remember(action, acc string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if acc == "" {
		delete(k.bound, action)
	} else {
		k.bound[action] = acc
	}
}

// set is the hotkey.Registrar: it binds acc ("" = none) to action,
// replacing the keys bound before. When the system refuses acc the
// previous keys are registered again and the error says so. Before the
// app runs (tests) it only remembers.
func (k *keys) set(action, acc string) error {
	prev := k.get(action)
	if !k.h.live() {
		k.remember(action, acc)
		return nil
	}
	// The lock only guards the maps: mygo's calls wait for the main
	// thread, which may itself be calling here.
	if acc == prev && acc != "" && shortcutSystem.IsRegistered(acc) {
		return nil
	}
	// Also with nothing bound: a refused registration is over once cleared.
	if acc == "" && prev == "" && !perm.Wayland() {
		return nil
	}
	var forgot bool
	var err error
	replace := func() {
		k.mu.Lock()
		before := k.before[action]
		k.mu.Unlock()
		var cleared string
		if acc == "" {
			cleared = k.h.hostAPI().Settings().ShortcutOf(action)
		}
		k.drop(action, cleared)
		forgot = perm.ShortcutForgotten(action)
		if acc != "" {
			if saved := k.h.hostAPI().Settings().ShortcutOf(action); saved != acc && k.unconfirmed(action, acc) {
				k.mu.Lock()
				before = append(before, saved)
				if prev != "" {
					before = append(before, prev)
				}
				k.before[action] = before
				k.mu.Unlock()
			}
			err = k.register(action, acc)
		}
		k.next() // the one gone may have been waited for
	}
	if perm.Wayland() {
		// In one go, or the desktop may be sent what is left without acc,
		// and then answer about acc too (see keys).
		onMain(replace)
	} else {
		replace()
	}
	if acc == "" {
		if perm.Wayland() && (forgot || prev != "") {
			k.h.hostAPI().RecheckPermissions() // what was said of it is over
		}
		return nil
	}
	if err != nil {
		log.Printf("lanflow: shortcut %s %q: %v", action, acc, err)
		kept := i18n.T("该动作的快捷键保持关闭。")
		if action == model.ShortcutSystemProxy {
			kept = i18n.T("全局快捷键保持关闭。")
		}
		if prev != "" && k.register(action, prev) == nil {
			kept = i18n.Tf("仍使用原来的快捷键 %s。", hotkey.Display(prev, k.h.mac()))
		}
		// Refused as it was recorded, with none before: nothing is saved,
		// so there is nothing to try again.
		if prev == "" && perm.Wayland() && k.h.hostAPI().Settings().ShortcutOf(action) == "" && perm.ShortcutForgotten(action) {
			k.h.hostAPI().RecheckPermissions()
		}
		return fmt.Errorf(i18n.T("无法注册快捷键 %s：可能已被其他应用占用。%s可以换一个组合键再试。"), hotkey.Display(acc, k.h.mac()), kept)
	}
	return nil
}

// sync makes the registered keys match set; the system-proxy action only
// with proxy (the shell follows it on its own).
func (k *keys) sync(set model.Settings, proxy bool) map[string]error {
	k.mu.Lock()
	if k.syncing {
		k.mu.Unlock()
		return nil
	}
	k.syncing = true
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		k.syncing = false
		k.mu.Unlock()
	}()
	var errs map[string]error
	for _, action := range model.ShortcutActions {
		if action == model.ShortcutSystemProxy && !proxy {
			continue
		}
		if err := k.follow(action, set.ShortcutOf(action)); err != nil {
			if errs == nil {
				errs = map[string]error{}
			}
			errs[action] = err
		}
	}
	return errs
}

// run performs action; it is called on the main thread by the key press,
// so the work goes off it (host.runJob) like the tray's commands.
func (k *keys) run(action string) {
	h := k.h
	api := h.hostAPI()
	st := api.Status()
	setMode := func(mode model.Mode) {
		h.runJob(modeFailed(), func() error { return api.SetMode(mode) }, i18n.Tf("已切换到%s模式", env.ModeName(mode)))
	}
	switch action {
	case model.ShortcutSystemProxy:
		toggleSystemProxy(h)
	case model.ShortcutTUN:
		h.setTUN(!st.TUN)
	case model.ShortcutCycleMode:
		next := map[model.Mode]model.Mode{model.ModeRule: model.ModeGlobal, model.ModeGlobal: model.ModeDirect, model.ModeDirect: model.ModeRule}[st.Mode]
		if next == "" {
			next = model.ModeRule
		}
		setMode(next)
	case model.ShortcutModeRule:
		setMode(model.ModeRule)
	case model.ShortcutModeGlobal:
		setMode(model.ModeGlobal)
	case model.ShortcutModeDirect:
		setMode(model.ModeDirect)
	case model.ShortcutWindow:
		h.toggleWindow()
	case model.ShortcutTestDelay:
		g, ok := mainGroup(api.Proxies(), st)
		if !ok {
			h.failed(env.Note{Level: env.Attention, Title: i18n.T("没有可测速的代理组")})
			return
		}
		name := g.Name
		h.runJob(testFailed(name), func() error { return api.TestGroupDelay(name) }, i18n.Tf("「%s」测速完成", name))
	}
}
