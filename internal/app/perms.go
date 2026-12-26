package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// The system's permissions (specs/permission-on-use/spec.md §1.2, §1.4).
//
// A prompt of the system comes only from what the user clicked just now. So
// whatever needs a permission goes through Authorize and says who wants it
// (Source): the user gets the prompt, and what was clicked is done once it is
// answered; anything in the background is turned away, and leaves only that
// the permission is missing (待授权: the notice auth.needed).
//
// API methods do not know who calls them, a page or an agent. They never
// prompt: they return an AuthError (needPermission), upon which a page asks
// with RequestPermissions and calls again. For an agent the local interface
// turns it into 待授权 (SkippedForAgent).

// Permission names a permission of the system (perm.All).
type Permission = perm.ID

// PermissionState is how one stands.
type PermissionState = perm.State

// Source is who wants a permission. The zero value may not prompt either.
type Source struct {
	kind  sourceKind
	click *click // of the user
}

type sourceKind string

const (
	fromWindow sourceKind = "window"
	fromTray   sourceKind = "tray"
)

// What is not the user, and never gets a prompt.
var (
	AtStart    = Source{kind: "start"}
	OnSchedule = Source{kind: "schedule"}
	OnSync     = Source{kind: "sync"}
	ByAgent    = Source{kind: "agent"}
)

// ByUser is a click of this moment in a window. One value stands for one
// click: once the user has turned a prompt down, the others that the same
// click leads to do not come.
func ByUser() Source { return byWindow(context.Background()) }

// byWindow is ByUser in the window that is there until window ends.
func byWindow(window context.Context) Source { return Source{fromWindow, &click{window: window}} }

// FromTray is ByUser for the tray: its panel, its menu, a global shortcut.
func FromTray() Source { return Source{fromTray, &click{window: context.Background()}} }

// gone reports whether the window of the click is.
func (src Source) gone() bool { return src.click != nil && src.click.window.Err() != nil }

// again is a new click in the same place: src has ended, and the user came
// back from the system settings for what it was about.
func (src Source) again() Source {
	if src.click != nil {
		src.click = &click{window: src.click.window}
	}
	return src
}

// click is one click of the user.
type click struct {
	over   atomic.Bool     // a prompt was turned down, or called off
	window context.Context // over when its window is gone
}

func (c *click) end() { c.over.Store(true) }

// ended reports whether nothing prompts for c any more.
func (c *click) ended() bool { return c.over.Load() || c.window.Err() != nil }

// PermissionStatus is how a permission in use stands.
type PermissionStatus struct {
	ID    Permission
	State perm.State // as last looked at (RecheckPermissions)
	// Waiting: the system's prompt for it, or for an operation of it, is on
	// the screen, or is next.
	Waiting bool
	// Agreed: the user has agreed to that, and it is being done; it cannot be
	// called off any more (CancelPermission). Not every system tells.
	Agreed bool
	// Pending (待授权): something in the background was left out for lack of
	// it, and is until it is given (RequestPermissions).
	Pending bool
	// Needed: it is missing for something the user has set up, which does
	// nothing without it, be it Pending or not (the Wi-Fi rules).
	Needed bool
	// Ops (待授权) are the operations of it that something in the background
	// was to do, and the user has to (RunPermissionOp).
	Ops []PermissionOp
	// Problem is why what the service does once it is given, or an operation
	// of it is done, failed the last time; "" when it did not. Who waited for
	// it (RequestPermissions, RunPermissionOp) got the same as an error.
	Problem string
}

// permState has its own locks; none is held while the system, a listener or
// a Work is called.
type permState struct {
	mu     sync.Mutex
	states map[Permission]permSeen
	began  uint64                 // looks at a permission, and answers about one
	looks  map[*permLook]struct{} // clicks not in asks yet, or done there
	// telling are the subjects whose notice skipped is raising.
	telling map[string]bool

	// The prompts: one on the screen, the others behind it (permask.go).
	open  *permAsk
	queue []*permAsk
	asks  map[askKey]*permAsk // those someone waits for
	// answers counts the prompts that ended with the user's answer; answered
	// has the last one of each.
	answers  uint64
	answered map[askKey]permAnswer

	// asked are the permissions ever asked for, kept on disk: of some the
	// system does not tell (perm.Unknown), so only this says they are in use.
	asked map[Permission]bool

	// follows are the permAfters that are not over, the latest of each key;
	// problems the errors of the last ones (permafter.go).
	follows  map[askKey]*permFollow
	problems map[askKey]error

	unfinished Unfinished
	rechecks   atomic.Int64 // looks at all of them asked for
}

// permSeen is a state and the look that saw it, by permState.began. One that
// began earlier knows less, whenever it returns.
type permSeen struct {
	state perm.State
	look  uint64
	// missing is that it was not given when the system last told: Unknown in
	// between is no change (permissionStands).
	missing bool
}

// permLook is a click that wants id, from before the first look at it, so
// that CancelPermission finds it.
type permLook struct {
	id       Permission
	click    *click
	canceled bool
}

func (a *permState) look(id Permission, c *click) *permLook {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := &permLook{id: id, click: c}
	if a.looks == nil {
		a.looks = map[*permLook]struct{}{}
	}
	a.looks[l] = struct{}{}
	return l
}

// lookEnds reports whether the user called l off meanwhile.
func (a *permState) lookEnds(l *permLook) (canceled bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.looks, l)
	return l.canceled
}

const (
	permQueryTimeout = 5 * time.Second
	permsAskedFile   = "permissions-asked.json"
)

// Authorize does w when id is given, which src wants it to be. When it is
// not, the user is asked, and w follows the answer; Authorize returns after
// that. To anything but the user it returns an AuthError at once. When the
// permission has just come, what the service does upon it (deps.permGiven)
// comes before w.
//
// The error is that of w.Do; an AuthError when the permission was refused, in
// which case w is done after all if the user gives it in the system settings
// and comes back; ErrAuthCanceled when the user closed the prompt, called it
// off (CancelPermission) or left in the meantime: nothing was done, and there
// is nothing to say. Another error is one of asking.
//
// It takes as long as the user does: not with a lock of the service held, nor
// after having changed anything for w.
//
// What the system prompts for although the permission is given goes through
// Prompt (permops.go) instead.
func (s *Service) Authorize(src Source, id Permission, w Work) error {
	w = w.from(src, s.d.now())
	st, err := s.authorize(src, id, w)
	switch {
	case err != nil:
		return err
	case st.Given():
		return w.do()
	case src.click != nil && st.UserCanGive():
		s.perms.unfinished.keep(id, w)
	}
	return &AuthError{Permission: id, State: st}
}

// authorize is how id stands for w, once the user was asked if need be. An
// error is one of asking, ErrAuthCanceled when nothing is to come of w.
func (s *Service) authorize(src Source, id Permission, w Work) (perm.State, error) {
	a := &s.perms
	if src.click == nil {
		st, f := s.look(id)
		if st.UserCanGive() {
			s.skipped(string(id))
		}
		return st, s.waitFollow(nil, f)
	}
	a.unfinished.Drop(id, w.Name) // this click takes its place
	l := a.look(id, src.click)
	st, f := s.look(id)
	asked := !st.Given()
	var err error
	if asked && src.click.ended() {
		err = ErrAuthCanceled
	} else if op, off := s.calledOff(id); st.CanAsk() || off && op != "" {
		// Such an operation may still take id away, so what look says does not
		// count: this one has its turn after it, and is told how id stands then.
		asked = true
		o := s.askUser(src.click, askKey{id: id}, w.Name)
		st, err = o.state, o.err
	} else {
		err = s.waitFollow(src.click, f)
	}
	if canceled := a.lookEnds(l); err != nil {
		return st, err
	} else if canceled {
		return st, ErrAuthCanceled
	}
	if !st.Given() {
		if id == perm.Location || id == perm.InstallApps {
			s.noteWanted(id, st)
		}
		src.click.end()
	} else if asked && !w.wanted(s.d.now()) {
		return st, ErrAuthCanceled
	}
	return st, nil
}

// calledOff reports whether the prompt for id, or for op of it, was called off
// and is not over: it is on its way out, or the user had agreed.
func (s *Service) calledOff(id Permission) (op PermissionOp, ok bool) {
	a := &s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	if q := a.open; q != nil && q.key.id == id && a.asks[q.key] != q {
		return q.key.op, true
	}
	return "", false
}

// needPermission is an AuthError while id is missing. It neither prompts nor
// leaves 待授权: for the API methods, which do not know who calls. Nor does it
// wait for what the service does upon a permission that has just come.
func (s *Service) needPermission(id Permission) error {
	if st := s.lookAtPermission(id); !st.Given() {
		title, _ := s.permissionText(id)
		return &AuthError{Permission: id, State: st, title: title}
	}
	return nil
}

// SkippedForAgent notes that a call of an agent stopped with e: the user is
// not asked, but finds it with the other permissions to give.
func (s *Service) SkippedForAgent(e *AuthError) {
	switch {
	case e.Op != "":
		if s.opNeeded(e.Op) {
			s.skipped(string(e.Op))
		}
	case s.lookAtPermission(e.Permission).UserCanGive():
		s.skipped(string(e.Permission))
	}
}

// ---- how they stand ----

// lookAtPermission asks the system how id stands.
func (s *Service) lookAtPermission(id Permission) perm.State {
	st, _ := s.look(id)
	return st
}

// look is lookAtPermission, with what the service still does upon id being
// given. While a prompt about id is on the screen the system may not answer:
// it stands as before then.
func (s *Service) look(id Permission) (perm.State, *permFollow) {
	a := &s.perms
	a.mu.Lock()
	if a.open != nil && a.open.key.id == id {
		defer a.mu.Unlock()
		seen, ok := a.states[id]
		if !ok {
			return perm.NotAsked, nil
		}
		return seen.state, a.follows[askKey{id: id}]
	}
	a.mu.Unlock()
	return s.queryPermission(id)
}

// queryPermission asks the system. It returns what the latest look saw, which
// may be another one than its own.
func (s *Service) queryPermission(id Permission) (perm.State, *permFollow) {
	a := &s.perms
	a.mu.Lock()
	a.began++
	look := a.began
	a.mu.Unlock()
	ctx, cancel := s.svcCtx(permQueryTimeout)
	defer cancel()
	return s.permissionStands(id, permSeen{state: s.d.perms.Query(ctx, id), look: look})
}

// permissionStands notes what a look at id saw, unless a later one has been
// here, and returns how id stands. When the user has nothing to give any more
// the notice is over; when it was missing and is given, the service does what
// it has to upon that (deps.permGiven). So it does once the keychain gave the
// local key (keyCame), whatever else it refuses. Anything in the background may
// be looking, so what the user clicked for is not done here (resumeUnfinished).
func (s *Service) permissionStands(id Permission, seen permSeen) (perm.State, *permFollow) {
	a := &s.perms
	key := askKey{id: id}
	a.mu.Lock()
	old, known := a.states[id]
	if old.look > seen.look {
		defer a.mu.Unlock()
		return old.state, a.follows[key]
	}
	if a.states == nil {
		a.states = map[Permission]permSeen{}
	}
	seen.missing = !seen.state.Given()
	if known && seen.state == perm.Unknown {
		seen.missing = old.missing
	}
	if seen.missing && !old.missing {
		// The problems were of when it was given. Only now: what follows its
		// removal (perm.RemoveHelper) has yet to begin.
		maps.DeleteFunc(a.problems, func(k askKey, _ error) bool { return k.id == id })
	}
	a.states[id] = seen
	after := s.d.permGiven[id]
	came := after != nil && (seen.state.Given() && old.missing || id == perm.Keychain && a.follows[key] == nil && s.keyCame())
	if came {
		a.followLocked(key)
	}
	f := a.follows[key]
	a.mu.Unlock()
	if came {
		s.follow(f, after)
	}
	if !seen.state.UserCanGive() {
		s.settleSkipped(string(id))
	}
	if old.state != seen.state {
		s.em.emit(TopicPerms)
		if id == perm.Location {
			s.locationStands()
		}
	}
	return seen.state, f
}

// permissionSeen reports whether the system was asked yet how id stands.
func (s *Service) permissionSeen(id Permission) bool {
	a := &s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.states[id]
	return ok
}

// resumeUnfinished does what the user clicked for and id, which is given, was
// missing for: they are back from the system settings, or have just answered
// the prompt. It comes after f, what the service does upon id, and not at all
// when that failed. They are taken only then: meanwhile the page may close, or
// another click take the place of one.
func (s *Service) resumeUnfinished(id Permission, f *permFollow) {
	a := &s.perms
	s.goBackground(func() {
		key := askKey{id: id}
		for f != nil {
			_ = s.waitFollow(nil, f) // how it ended is in problems
			if s.rootCtx.Err() != nil {
				return
			}
			a.mu.Lock()
			f = a.follows[key] // another when it was taken away and given again
			a.mu.Unlock()
		}
		a.mu.Lock()
		given, failed := a.states[id].state.Given(), a.problems[key] // maybe from before the user was back
		a.mu.Unlock()
		if !given {
			return // taken away: they wait on
		}
		for _, w := range a.unfinished.Take(id, s.d.now()) {
			s.goBackground(func() {
				err := failed
				if err == nil {
					err = w.Resume()
				} else if w.Done != nil {
					w.Done(err)
				}
				if err != nil {
					s.alog.Warnf("%s, resumed with the permission %s: %v", w.Name, id, err)
				}
			})
		}
	})
}

// skipped tells the user, once until it is given or done, that something in
// the background was left out for lack of a permission, or for a prompt: about
// is the Permission or the PermissionOp. It is not a system notification.
func (s *Service) skipped(about string) {
	a := &s.perms
	if op := PermissionOp(about); op.Permission() != "" && !slices.Contains(perm.Ops, op) {
		return
	}
	a.mu.Lock()
	if a.telling[about] || !a.missingLocked(about) || slices.Contains(s.skippedSubjects(), about) {
		a.mu.Unlock()
		return
	}
	if a.telling == nil {
		a.telling = map[string]bool{}
	}
	a.telling[about] = true
	a.mu.Unlock()
	title, detail := s.permissionText(Permission(about))
	if op := PermissionOp(about); op.Permission() != "" {
		title, detail = PermissionOpText(op)
	}
	s.Raise(NewNotice(EvAuthNeeded, title, detail).About(about))
	a.mu.Lock()
	delete(a.telling, about)
	missing := a.missingLocked(about) // still
	a.mu.Unlock()
	if op := PermissionOp(about); op.Permission() != "" {
		s.opNeeded(op) // or done by the user meanwhile, and settled
	} else if !missing {
		s.settleSkipped(about)
	}
	s.em.emit(TopicPerms)
}

// missingLocked reports whether the user can give about, as last seen. Of an
// operation only opNeeded knows.
func (a *permState) missingLocked(about string) bool {
	if PermissionOp(about).Permission() != "" {
		return true
	}
	return a.states[Permission(about)].state.UserCanGive()
}

// settleSkipped withdraws the notice of skipped.
func (s *Service) settleSkipped(about string) {
	if !slices.Contains(s.skippedSubjects(), about) {
		return
	}
	s.SettleAbout(UntilAuthorized, about)
	s.SettleAbout(UntilTrustRemoved, about)
	s.em.emit(TopicPerms)
}

// skippedSubjects are what the notices of skipped that stand are about, which
// is all that is kept of 待授权: they outlive the run like the other notices.
// That the trust in the root certificate was left is told with its own words.
func (s *Service) skippedSubjects() []string {
	st := &s.notes
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for _, n := range st.live {
		if n.Event == EvAuthNeeded || n.Event == EvCertExpired && n.Subject != "" {
			out = append(out, n.Subject)
		}
	}
	return out
}

// recheckSkipped looks again at what is left as 待授权, by a previous run too.
func (s *Service) recheckSkipped() {
	for _, about := range s.skippedSubjects() {
		if op := PermissionOp(about); op.Permission() != "" {
			s.opNeeded(op)
		} else {
			s.lookAtPermission(Permission(about))
		}
	}
}

// ---- API ----

// Permissions implements API.Permissions.
func (s *Service) Permissions() []PermissionStatus {
	pending := s.skippedSubjects()
	s.mu.RLock()
	rules := wifiRules(s.state.settings)
	s.mu.RUnlock()
	a := &s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []PermissionStatus
	for _, id := range perm.All {
		p := PermissionStatus{ID: id, State: a.states[id].state, Pending: slices.Contains(pending, string(id))}
		if s.d.perms[id] == nil {
			p.State = perm.NotNeeded
		} else if p.State == "" {
			p.State = perm.Unknown
		}
		if _, seen := a.states[id]; seen && id == perm.Location && rules {
			p.Needed = !p.State.Given()
		}
		if id == perm.Keychain && p.State == perm.NotAsked {
			p.Needed = true // it has refused something that is stored
		}
		problem := func(key askKey) {
			if err := a.problems[key]; err != nil && p.Problem == "" {
				p.Problem = err.Error()
			}
		}
		problem(askKey{id: id})
		for key, q := range a.asks {
			if key.id == id {
				p.Agreed = q.agreed && (p.Agreed || !p.Waiting) // of all there are
				p.Waiting = true
			}
		}
		for _, op := range perm.Ops {
			if op.Permission() != id {
				continue
			}
			if slices.Contains(pending, string(op)) {
				p.Ops = append(p.Ops, op)
			}
			problem(askKey{id, op})
		}
		used := p.Waiting || p.Pending || p.Needed || len(p.Ops) > 0 || p.Problem != ""
		switch p.State {
		case perm.Allowed, perm.Denied, perm.Blocked, perm.Restricted:
			// The location is missing with Location Services off, and installing
			// apps until the user allows it, whether or not Lanflow ever had a
			// use for them.
			used = used || id != perm.Location && id != perm.InstallApps || a.asked[id] ||
				p.State == perm.Allowed && (rules || id == perm.InstallApps)
		case perm.Unknown:
			used = used || a.asked[id]
		case perm.NotAsked:
			used = used || id == perm.VPN // the connection card says beforehand that it will be asked for
		}
		if used {
			out = append(out, p)
		}
	}
	return out
}

// NotificationPermission implements API.NotificationPermission.
func (s *Service) NotificationPermission() PermissionState {
	if s.d.perms[perm.Notifications] == nil {
		return perm.NotNeeded
	}
	a := &s.perms
	a.mu.Lock()
	defer a.mu.Unlock()
	if seen, ok := a.states[perm.Notifications]; ok {
		return seen.state
	}
	return perm.Unknown
}

// RecheckPermissions implements API.RecheckPermissions.
func (s *Service) RecheckPermissions() {
	if s.perms.rechecks.Add(1) > 1 {
		return // the one under way starts over
	}
	s.goBackground(func() {
		for {
			n := s.perms.rechecks.Load()
			s.recheckPermissions()
			if s.perms.rechecks.CompareAndSwap(n, 0) {
				return
			}
		}
	})
}

func (s *Service) recheckPermissions() {
	s.retrySyncDenied()
	for _, id := range perm.All {
		if st, f := s.look(id); st.Given() {
			s.resumeUnfinished(id, f) // also when it was seen before
		}
	}
	s.recheckSkipped()
	s.lookAtChannels()
	s.capRecheckTrust() // which the user may give and take in the system
	s.goBackground(func() {
		s.recheckRetired() // it may have to wait
		s.recheckLeftovers()
	})
}

// RequestPermissions implements API.RequestPermissions.
func (s *Service) RequestPermissions(ids []Permission) error {
	return s.RequestPermissionsFrom(context.Background(), ids)
}

// RequestPermissionsFrom is RequestPermissions for the window that is there
// until window ends. The keychain is as good as given when the user allowed the
// local key and refused another entry: what was clicked for mostly needs that
// alone, and else is refused as it is done again.
func (s *Service) RequestPermissionsFrom(window context.Context, ids []Permission) error {
	src := byWindow(window)
	for _, id := range ids {
		had := s.localVault() != nil
		if err := s.Authorize(src, id, Work{}); err != nil {
			if id != perm.Keychain || had || !heldBack(err) {
				return err
			}
			_, f := s.look(id)
			if ferr := s.waitFollow(nil, f); ferr != nil {
				return ferr
			}
			if s.localVault() == nil {
				return err
			}
		}
		if id == perm.Keychain {
			if err := s.sealAgain(); err != nil {
				return err
			}
		}
	}
	return nil
}

// OpenPermissionSettings implements API.OpenPermissionSettings.
func (s *Service) OpenPermissionSettings(id Permission) error {
	ctx, cancel := s.svcCtx(10 * time.Second)
	defer cancel()
	return s.d.perms.OpenSettings(ctx, id)
}

// ---- which were asked for ----

// readAsked loads permState.asked, when the service is made.
func (s *Service) readAsked() {
	s.perms.asked = map[Permission]bool{}
	var ids []Permission
	data, err := os.ReadFile(filepath.Join(s.opt.DataDir, permsAskedFile))
	if err == nil {
		err = json.Unmarshal(data, &ids)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.alog.Warnf("which permissions were asked for: %v", err)
	}
	for _, id := range ids {
		s.perms.asked[id] = true
	}
}

// noteAsked remembers that the user was asked for id; not what the answer
// was, which only the system knows from then on.
func (s *Service) noteAsked(id Permission) {
	a := &s.perms
	a.mu.Lock()
	if a.asked[id] {
		a.mu.Unlock()
		return
	}
	a.asked[id] = true
	var ids []Permission
	for _, x := range perm.All {
		if a.asked[x] {
			ids = append(ids, x)
		}
	}
	a.mu.Unlock()
	data, err := json.Marshal(ids)
	if err == nil {
		err = writeFileAtomic(filepath.Join(s.opt.DataDir, permsAskedFile), data, 0o600)
	}
	if err != nil {
		s.alog.Warnf("which permissions were asked for: %v", err)
	}
}

// noteWanted remembers that the user wanted id where no prompt comes for it:
// they are told that it is missing, and find it in 设置 › 授权 from now on
// (Permissions).
func (s *Service) noteWanted(id Permission, st perm.State) {
	switch st {
	case perm.Blocked, perm.Denied, perm.Restricted:
		s.noteAsked(id)
		s.em.emit(TopicPerms)
	}
}

// ---- words ----

// permissionText is PermissionText, but that a helper may be there and not fit.
func (s *Service) permissionText(id Permission) (title, detail string) {
	title, detail = PermissionText(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == perm.Helper && s.state.helperStale {
		title = i18n.T("需要重新安装权限组件")
	}
	return title, detail
}

// PermissionText is what is wrong while id is missing, and what that means.
func PermissionText(id Permission) (title, detail string) {
	switch id {
	case perm.Keychain:
		return i18n.T("钥匙串没有授权"), i18n.T("订阅暂停更新。")
	case perm.Helper:
		return i18n.T("权限组件没有安装"), i18n.T("TUN 模式不可用。")
	case perm.Certificate:
		return i18n.T("系统尚未信任抓包根证书"), i18n.T("HTTPS 解密不可用。")
	case perm.VPN:
		return i18n.T("没有允许 VPN"), i18n.T("无法连接。")
	case perm.Notifications:
		return i18n.T("通知未允许"), i18n.T("断线和更新失败只在应用内显示。")
	case perm.Location:
		return i18n.T("读不到 Wi-Fi 名称"), i18n.T("按 Wi-Fi 切换订阅的规则不会生效。")
	case perm.SyncFolder:
		return i18n.T("没有权限读取同步文件夹"), i18n.T("同步已暂停。")
	case perm.ICloud:
		return i18n.T("读不到 iCloud 云盘"), i18n.T("请先在系统设置里登录 iCloud 并打开云盘。")
	case perm.LocalNetwork:
		return i18n.T("连不上局域网里的地址"), i18n.T("如果系统问过「本地网络」，请确认允许了 Lanflow。")
	case perm.InstallApps:
		return i18n.T("没有允许安装应用"), i18n.T("Lanflow 的更新装不上。")
	case perm.Shortcuts:
		return i18n.T("快捷键没有启用"), i18n.T("桌面会让你确认这个快捷键。")
	case perm.LoginItem:
		return i18n.T("开机启动已在系统设置里关闭"), i18n.T("登录后不会自动打开 Lanflow。")
	}
	return i18n.T("缺少系统授权"), ""
}
