// Package perm is the system's permissions: whether one is given, asking the
// system for it, and its page in the system settings
// (specs/permission-on-use/spec.md §5.1).
//
// Only the coordinator of the service calls Request (internal/app/perms.go):
// it knows whether the user has just clicked for it. Everything else asks the
// coordinator.
package perm

import (
	"context"
	"slices"

	"lanflow/internal/i18n"
)

// ID names a permission.
type ID string

const (
	Keychain      ID = "keychain"      // the key of the stored links and passwords (macOS keychain, Linux keyring)
	Helper        ID = "helper"        // the privileged helper for TUN: installing it, and the core it runs
	Certificate   ID = "certificate"   // trust in the root certificate of HTTPS decryption
	VPN           ID = "vpn"           // iOS, Android
	Notifications ID = "notifications" // system notifications
	Location      ID = "location"      // what the name of the Wi-Fi network counts as
	SyncFolder    ID = "sync-folder"   // reading the folder of configuration sync (macOS)
	ICloud        ID = "icloud"        // iCloud Drive
	LocalNetwork  ID = "local-network" // macOS, iOS: the system says nothing of it
	InstallApps   ID = "install-apps"  // Android: installing an update of Lanflow
	Shortcuts     ID = "shortcuts"     // global shortcuts under Wayland
	LoginItem     ID = "login-item"    // opening at login, which the system settings can turn off
)

// All lists the permissions, in the order they are shown.
var All = []ID{Keychain, Helper, Certificate, VPN, Notifications, Location, SyncFolder, ICloud, LocalNetwork, InstallApps, Shortcuts, LoginItem}

// Known reports whether id is one of All.
func Known(id ID) bool { return slices.Contains(All, id) }

// Op names something the system prompts for each time, even though the
// permission it belongs to is given: removing what was installed, say.
type Op string

const (
	RemoveHelper      Op = "remove-helper"      // uninstalling the privileged helper
	RegisterCore      Op = "register-core"      // having the installed helper accept another core
	RemoveCertificate Op = "remove-certificate" // taking the trust in the root certificate back
	MergeKeychain     Op = "merge-keychain"     // reading the old entries of the keychain to put them into one
)

// These are clicked for on the page of their feature alone. When something in
// the background or an agent wants one nothing is left out that the user
// would have to make up for, so they are not in Ops.
const (
	RegenerateCertificate Op = "regenerate-certificate" // trusting a new root certificate in place of the one there is
	CleanCertificates     Op = "clean-certificates"     // removing root certificates of before
)

// Ops lists the operations that may be left for the user to do.
var Ops = []Op{RemoveHelper, RegisterCore, RemoveCertificate, MergeKeychain}

// Permission is the permission o belongs to, "" when o is not one.
func (o Op) Permission() ID {
	switch o {
	case RemoveHelper, RegisterCore:
		return Helper
	case RemoveCertificate, RegenerateCertificate, CleanCertificates:
		return Certificate
	case MergeKeychain:
		return Keychain
	}
	return ""
}

// State is how a permission stands, or what came of asking for it.
type State string

const (
	NotAsked    State = "not-asked"   // the system has not asked the user yet
	Allowed     State = "allowed"     // also: installed, trusted
	Denied      State = "denied"      // refused; the system asks again when told to
	Blocked     State = "blocked"     // refused for good: only the system settings change it
	Dismissed   State = "dismissed"   // of Request alone: the prompt was closed without an answer
	Restricted  State = "restricted"  // the administrator of the device does not allow it
	NotNeeded   State = "not-needed"  // this system lets everybody do it without a permission
	Unsupported State = "unsupported" // this system does not have the feature at all
	Unknown     State = "unknown"     // the system does not tell
)

// CanAsk reports whether asking the system can show its prompt.
func (s State) CanAsk() bool {
	switch s {
	case NotAsked, Denied, Dismissed, Unknown:
		return true
	}
	return false
}

// Given reports whether what needs the permission can go ahead.
func (s State) Given() bool { return s == Allowed || s == NotNeeded }

// UserCanGive reports whether it is missing and the user can give it, in a
// prompt or in the system settings.
func (s State) UserCanGive() bool { return s.CanAsk() || s == Blocked }

// ErrCanceled is the error of what the user called off in a prompt of the
// system: nothing was changed, and nothing went wrong.
var ErrCanceled = i18n.Error("已取消授权")

// Item is one permission on this system.
type Item interface {
	// Query says how it stands now. It never makes the system prompt, and
	// returns soon.
	Query(ctx context.Context) State
	// Request makes the system prompt and returns the answer, however long
	// the user takes. A prompt that the user closed is Dismissed (or
	// ErrCanceled). When ctx ends it takes the prompt back and returns the
	// error of ctx, never Dismissed: the user has not said anything. Where
	// the system cannot take it back, it goes on waiting for the answer, and
	// what the user has agreed to is waited for everywhere (OnAgreed).
	// Another error is one of the system or of an installation, not a refusal.
	Request(ctx context.Context) (State, error)
	// OpenSettings opens its page in the system settings.
	OpenSettings(ctx context.Context) error
}

type agreedKey struct{}

// OnAgreed has fn called when the user is seen to have agreed in the prompt of
// an Item.Request, or an operation, that is given ctx, while what they agreed
// to is being done: it cannot be called off any more. Not every system tells.
func OnAgreed(ctx context.Context, fn func()) context.Context {
	return context.WithValue(ctx, agreedKey{}, fn)
}

// Agreed calls the function of OnAgreed, if there is one.
func Agreed(ctx context.Context) {
	if fn, ok := ctx.Value(agreedKey{}).(func()); ok {
		fn()
	}
}

// Items are the permissions this system asks for. One that is missing is
// NotNeeded; a system that lacks the feature itself has an Item that says
// Unsupported.
type Items map[ID]Item

// System are the permissions of the system Lanflow runs on. Those that take
// more than the system to give (the helper needs a core, the certificate its
// key) are added by the service.
func System() Items {
	m := Items{}
	addLocation(m)      // location_*.go
	addNotifications(m) // notifications_*.go
	addLocalNetwork(m)  // localnetwork_*.go
	addICloud(m)        // icloud_*.go
	addInstallApps(m)   // installapps_*.go
	addVPN(m)           // vpn.go
	addLoginItem(m)     // loginitem_*.go
	addShortcuts(m)     // shortcuts.go
	return m
}

// Query is Item.Query of id.
func (m Items) Query(ctx context.Context, id ID) State {
	if it := m[id]; it != nil {
		return it.Query(ctx)
	}
	return NotNeeded
}

// Request is Item.Request of id.
func (m Items) Request(ctx context.Context, id ID) (State, error) {
	if it := m[id]; it != nil {
		return it.Request(ctx)
	}
	return NotNeeded, nil
}

// OpenSettings is Item.OpenSettings of id.
func (m Items) OpenSettings(ctx context.Context, id ID) error {
	if it := m[id]; it != nil {
		return it.OpenSettings(ctx)
	}
	return i18n.Error("系统设置里没有这一项")
}
