package model

// Unreadable is what is stored on this machine and cannot be decrypted now
// (API.Unreadable). In the records themselves such a value is just empty.
type Unreadable struct {
	Reason string // Unreadable*, "" when everything can be read
	Auth   bool   // Settings.Advanced.Authentication
	Links  []UnreadableItem
	Nodes  []UnreadableItem // manual nodes that lack a credential for it
	// Aggregates are aggregate subscriptions; their sources cannot be entered
	// in their place.
	Aggregates []UnreadableItem
	Passwords  []string // UnreadableWebDAV and so on
	// Backups is set when there is nothing left to enter again, but what was
	// entered is stored in the clear until the user agrees to a new key
	// (API.NewLocalKey): how many old backups stay closed then.
	Backups int
}

// UnreadableItem is a subscription or a manual node.
type UnreadableItem struct{ ID, Name string }

// The passwords.
const (
	UnreadableWebDAV    = "webdav"
	UnreadableTailscale = "tailscale"
	UnreadableFeedback  = "feedback"
)

// The reasons. All but the first leave the user to enter the values again.
const (
	UnreadableWaiting = "waiting"  // the key is there: perm.Keychain has to be given
	UnreadableMissing = "missing"  // the keychain has no key any more
	UnreadableDamaged = "damaged"  // what it has is no key
	UnreadableChanged = "changed"  // it has another key than the one they were sealed with
	UnreadableNoStore = "no-store" // the system has no keychain, or it fails
)

// Count is how many values there are.
func (u Unreadable) Count() int {
	n := len(u.Links) + len(u.Nodes) + len(u.Aggregates) + len(u.Passwords)
	if u.Auth {
		n++
	}
	return n
}

// HoldsUpdates reports whether a subscription cannot be updated for it.
func (u Unreadable) HoldsUpdates() bool { return len(u.Links)+len(u.Aggregates) > 0 }

// ToEnter reports whether the user has to enter the values again.
func (u Unreadable) ToEnter() bool { return u.Reason != "" && u.Reason != UnreadableWaiting }

// NodeLocked reports whether the manual node id is one of u.Nodes.
func (u Unreadable) NodeLocked(id string) bool {
	for _, n := range u.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}
