package fake

import (
	"slices"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// unreadable is what SetUnreadable left out.
type unreadable struct {
	model.Unreadable
	backups int               // only the lost key opens them
	links   map[string]string // the links as they were
}

// SetUnreadable has u unreadable, with old backups that only the lost key
// opens, until the keychain is given (perm.Keychain has to stand first, with
// UnreadableWaiting), or it is entered again.
func (f *Fake) SetUnreadable(u model.Unreadable, backups int) {
	u = cloneUnreadable(u)
	f.mu.Lock()
	f.locked = unreadable{Unreadable: u, backups: backups, links: map[string]string{}}
	for _, it := range u.Links {
		if s := f.sub(it.ID); s != nil {
			f.locked.links[it.ID] = s.URL
			s.URL, s.NeedsURL, s.LinkLocked = "", true, true
		}
	}
	f.st.AuthLocked = u.Auth
	f.mu.Unlock()
	f.emit(app.TopicSubs, app.TopicProxies, app.TopicSettings, app.TopicStatus)
}

// Unreadable implements app.API.
func (f *Fake) Unreadable() model.Unreadable {
	f.mu.Lock()
	defer f.mu.Unlock()
	return cloneUnreadable(f.locked.Unreadable)
}

func cloneUnreadable(u model.Unreadable) model.Unreadable {
	u.Links, u.Nodes, u.Aggregates = slices.Clone(u.Links), slices.Clone(u.Nodes), slices.Clone(u.Aggregates)
	u.Passwords = slices.Clone(u.Passwords)
	return u
}

// storePassword is do with set for the password name of model.Unreadable.
func (f *Fake) storePassword(name, value string, set func()) error {
	if value != "" {
		if err := f.needKey(name); err != nil {
			return err
		}
	}
	return f.do(func() error { set(); f.enteredLocked(name); return nil }, app.TopicSettings)
}

// NewLocalKey implements app.API.
func (f *Fake) NewLocalKey() error {
	f.wait()
	f.mu.Lock()
	f.locked.backups, f.locked.Backups = 0, 0
	f.mu.Unlock()
	f.emit(app.TopicSubs, app.TopicProxies, app.TopicSettings)
	return nil
}

// unlockLocked is what follows the keychain being given.
func (f *Fake) unlockLocked() {
	if f.locked.Reason != model.UnreadableWaiting {
		return
	}
	for id, url := range f.locked.links {
		if s := f.sub(id); s != nil && s.LinkLocked {
			s.URL, s.NeedsURL, s.LinkLocked = url, false, false
		}
	}
	f.locked, f.st.AuthLocked = unreadable{}, false
}

// needKey is what stops storing the link or the credentials of id, or the
// password of that name, "" for something new.
func (f *Fake) needKey(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u := f.locked; u.Backups > 0 {
		return &app.NewKeyError{Backups: u.Backups}
	} else if u.backups > 0 && u.Reason != model.UnreadableWaiting && (u.Count() == 0 || u.Count() == 1 && (slices.ContainsFunc(slices.Concat(u.Links, u.Nodes), is(id)) || slices.Contains(u.Passwords, id))) {
		return &app.NewKeyError{Backups: u.backups}
	}
	return nil
}

// newKeyFor is how many old backups a new key waits for the user's yes for, with
// nothing left to be entered again; else 0.
func (u unreadable) newKeyFor() int {
	if u.Count() > 0 || u.Reason == model.UnreadableWaiting {
		return 0
	}
	return u.backups
}

func is(id string) func(model.UnreadableItem) bool {
	return func(it model.UnreadableItem) bool { return it.ID == id }
}

// enteredLocked notes that id has been entered again, or is gone.
func (f *Fake) enteredLocked(id string) {
	u := &f.locked
	u.Links, u.Nodes, u.Aggregates = slices.DeleteFunc(u.Links, is(id)), slices.DeleteFunc(u.Nodes, is(id)), slices.DeleteFunc(u.Aggregates, is(id))
	u.Passwords = slices.DeleteFunc(u.Passwords, func(name string) bool { return name == id })
	if s := f.sub(id); s != nil {
		s.NeedsURL, s.LinkLocked = false, false
	}
	if u.Count() == 0 {
		if u.ToEnter() {
			u.Backups = u.backups // what was entered is in the clear
		}
		u.Reason = ""
	}
}

// subWaits is the AuthError of updating id, "" for all, that waits for the
// keychain.
func (f *Fake) subWaits(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.locked
	if u.Reason == model.UnreadableWaiting && slices.ContainsFunc(slices.Concat(u.Links, u.Aggregates), func(it model.UnreadableItem) bool {
		return id == "" || it.ID == id
	}) {
		return &app.AuthError{Permission: perm.Keychain, State: f.perms[perm.Keychain].State}
	}
	return nil
}

func (f *Fake) linkOf(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.sub(id); s != nil {
		return s.URL
	}
	return ""
}
