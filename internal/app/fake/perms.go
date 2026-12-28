package fake

import (
	"slices"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// SetPermission makes id stand at st, with it and ops 待授权 or not, as if the
// system or something in the background had done it (tests and design views).
func (f *Fake) SetPermission(id app.Permission, st perm.State, pending bool, ops ...app.PermissionOp) {
	f.mu.Lock()
	f.setPermLocked(app.PermissionStatus{ID: id, State: st, Pending: pending, Ops: ops})
	f.mu.Unlock()
	f.emit(app.TopicPerms)
}

// SetPermissionWaiting has the system's prompt for id on the screen, or not.
func (f *Fake) SetPermissionWaiting(id app.Permission, on bool) {
	f.mu.Lock()
	p, ok := f.perms[id]
	if !ok {
		p = app.PermissionStatus{ID: id, State: perm.NotAsked}
	}
	p.Waiting = on
	f.setPermLocked(p)
	f.mu.Unlock()
	f.emit(app.TopicPerms)
}

// SetPermissionProblem has what follows id being given fail with problem.
func (f *Fake) SetPermissionProblem(id app.Permission, problem string) {
	f.mu.Lock()
	p, ok := f.perms[id]
	if !ok {
		p = app.PermissionStatus{ID: id, State: perm.Allowed}
	}
	p.Problem = problem
	f.setPermLocked(p)
	f.mu.Unlock()
	f.emit(app.TopicPerms)
}

func (f *Fake) setPermLocked(p app.PermissionStatus) {
	if f.perms == nil {
		f.perms = map[app.Permission]app.PermissionStatus{}
	}
	f.perms[p.ID] = p
}

// Permissions implements app.API: those SetPermission or a request touched.
func (f *Fake) Permissions() []app.PermissionStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []app.PermissionStatus
	for _, id := range perm.All {
		if p, ok := f.perms[id]; ok {
			p.Needed = id == perm.Location && !p.State.Given() && (len(f.set.SSIDRules) > 0 || f.set.SSIDDefaultSub != "") ||
				id == perm.Keychain && p.State == perm.NotAsked
			out = append(out, p)
		}
	}
	return out
}

// NotificationPermission implements app.API: not needed until SetPermission
// or a request.
func (f *Fake) NotificationPermission() app.PermissionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.perms[perm.Notifications]; ok {
		return p.State
	}
	return perm.NotNeeded
}

// SetAndroidChannels has the user turn kinds of notifications off in Android's
// settings (tests and design views).
func (f *Fake) SetAndroidChannels(off model.AndroidChannels) {
	f.mu.Lock()
	f.channels = off
	f.mu.Unlock()
	f.emit(app.TopicPerms)
}

// AndroidChannelsOff implements app.API.
func (f *Fake) AndroidChannelsOff() model.AndroidChannels {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channels
}

// RecheckPermissions implements app.API: nothing changes behind the fake.
func (f *Fake) RecheckPermissions() {}

// RequestPermissions implements app.API: the user allows all the system still
// asks about.
func (f *Fake) RequestPermissions(ids []app.Permission) error {
	f.wait()
	root := false
	defer func() { // it emits, for which mu has to be free
		if root {
			f.rootAsked("")
		}
	}()
	f.mu.Lock()
	defer f.emit(app.TopicPerms, app.TopicStatus, app.TopicSettings, app.TopicSubs, app.TopicProxies)
	defer f.mu.Unlock()
	for _, id := range ids {
		if p, ok := f.perms[id]; ok && !p.State.Given() && !p.State.CanAsk() {
			return &app.AuthError{Permission: id, State: p.State}
		}
		f.setPermLocked(app.PermissionStatus{ID: id, State: perm.Allowed, Ops: f.perms[id].Ops})
		switch id {
		case perm.Certificate:
			root = true
		case perm.Keychain:
			f.unlockLocked()
		case perm.Helper:
			f.installLocked()
			if f.set.TUN && f.st.Core == model.CoreRunning { // it comes back (Service.helperGiven)
				f.st.TUN = true
			}
		}
	}
	return nil
}

// needVPN is what a start on a phone lacks: the VPN, where SetPermission says
// that it has yet to be allowed.
func (f *Fake) needVPN() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.perms[perm.VPN]; ok && !p.State.Given() {
		return &app.AuthError{Permission: perm.VPN, State: p.State}
	}
	return nil
}

// NeedKeychain stops the core until the keychain is allowed, which stands at
// state.
func (f *Fake) NeedKeychain(state app.PermissionStatus) {
	f.mu.Lock()
	state.ID = perm.Keychain
	f.setPermLocked(state)
	f.st.Core, f.st.CoreError, f.st.CoreErrorKind = model.CoreStopped, "", ""
	f.st.SystemProxy, f.st.TUN, f.st.NeedsKeychain = false, false, true
	f.mu.Unlock()
	f.emit(app.TopicPerms, app.TopicStatus)
}

// needKeychain is what a start lacks after NeedKeychain.
func (f *Fake) needKeychain() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st := f.perms[perm.Keychain].State; f.st.NeedsKeychain && !st.Given() {
		return &app.AuthError{Permission: perm.Keychain, State: st}
	}
	f.st.NeedsKeychain = false
	return nil
}

// RunPermissionOp implements app.API: the user agrees.
func (f *Fake) RunPermissionOp(op app.PermissionOp) error {
	f.wait()
	id := op.Permission()
	if id == perm.Certificate {
		f.rootAsked(op)
	}
	f.mu.Lock()
	defer f.emit(app.TopicPerms, app.TopicStatus, app.TopicSettings)
	defer f.mu.Unlock()
	if op == perm.RemoveHelper {
		f.uninstallLocked()
	}
	p, ok := f.perms[id]
	switch {
	case id == "":
		return &app.AuthError{State: perm.Unsupported, Op: op}
	case !ok:
	case op == perm.RemoveHelper, op == perm.RemoveCertificate:
		delete(f.perms, id)
	default:
		p.Ops = slices.DeleteFunc(slices.Clone(p.Ops), func(o app.PermissionOp) bool { return o == op })
		if op == perm.CleanCertificates {
			p.Problem = "" // of a removal that left the certificate
		}
		f.perms[id] = p
	}
	return nil
}

// CancelPermission implements app.API: the fake never waits.
func (f *Fake) CancelPermission(app.Permission) error { return nil }

// OpenPermissionSettings implements app.API: nothing opens.
func (f *Fake) OpenPermissionSettings(app.Permission) error { return nil }
