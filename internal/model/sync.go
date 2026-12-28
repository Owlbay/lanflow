package model

import "time"

// Configuration sync (docs/config-sync.md): the user's configuration as
// one declarative file, lanflow.yaml, in a folder another program syncs
// (iCloud Drive, OneDrive…). Secrets stay in the system keychain; the
// file names them as keychain:<id>.

// Sync modes (ConfigSyncSettings.Mode).
const (
	SyncOff    = ""       // no sync
	SyncICloud = "icloud" // iCloud Drive/Lanflow (macOS, Windows, iOS)
	SyncFolder = "folder" // ConfigSyncSettings.Dir
)

// Manual sync directions (API.SyncConfigNow).
const (
	SyncDirBoth = ""     // pull if remote changed, push if local changed, prompt if both
	SyncDirPush = "push" // write this device's configuration to the sync file
	SyncDirPull = "pull" // load the sync file onto this device
)

// ConfigSyncSettings is where this machine syncs its configuration
// (Settings.Sync). It is machine-local and never written to the file.
type ConfigSyncSettings struct {
	Mode   string `json:"mode,omitempty"`   // SyncOff, SyncICloud or SyncFolder
	Dir    string `json:"dir,omitempty"`    // the folder for SyncFolder (or iOS bookmarked iCloud folder)
	Manual bool   `json:"manual,omitempty"` // true = manual sync only (no background auto push/pull)
}

// ConfigSyncResult is the outcome of a manual sync operation (API.SyncConfigNow).
type ConfigSyncResult struct {
	Action  string // "pushed", "pulled", "unchanged"
	Summary string // human-readable summary
}

// Sync states (ConfigSyncStatus.State).
const (
	SyncStateOff     = "off"     // sync is off
	SyncStateOK      = "ok"      // the file and this machine agree
	SyncStateWaiting = "waiting" // iCloud is still downloading the file
	SyncStateError   = "error"   // the last external change was refused, or the file cannot be written
	SyncStatePending = "pending" // an external change could not be verified and waits for the user (ConfigSyncStatus.Pending)
)

// Why a change found in the sync folder is not verified
// (SyncPending.Reason; the data bundle's manifest uses the same codes).
// An unverified change is never loaded or applied automatically.
const (
	SyncUnverifiedUnsigned = "unsigned" // no sync passphrase: the file has no encryption block
	SyncUnverifiedLocked   = "locked"   // sealed, but this machine has no key that opens it
	SyncUnverifiedNoMAC    = "nomac"    // sealed and this machine has the key, but there is no MAC (an older version wrote it, or it was removed)
	SyncUnverifiedBadMAC   = "badmac"   // the MAC does not match: the content was changed
	SyncUnverifiedRollback = "rollback" // the MAC matches, but the write sequence number is older than one this machine accepted
	// SyncPendingBoth: nothing is wrong with the file, but this machine
	// changed too (or it is not known), so the user says which side wins.
	SyncPendingBoth = "both"
)

// SyncPending is an external change of the sync file that waits for the
// user's confirmation (API.ConfirmSyncFile). Nothing in it reveals a link.
type SyncPending struct {
	Hash    string   // the file content's hash, to pass to API.ConfirmSyncFile
	Reason  string   // SyncUnverified*
	Detail  string   // why it is not verified, one sentence for people
	Summary string   // what loading it would do (as ConfigApplyResult.Summary)
	Changed []string // the parts it would change (as ConfigApplyResult.Changed)
}

// ConfigSyncStatus is the cheap read of the sync state (API.ConfigSyncStatus).
type ConfigSyncStatus struct {
	Mode  string // SyncOff, SyncICloud or SyncFolder
	Dir   string // the folder in use, "" when off
	Path  string // Dir/lanflow.yaml, "" when off
	State string // SyncState*

	// ICloudAvailable: iCloud Drive is available directly on this device
	// (macOS, Windows with iCloud Drive, or iOS with iCloud container);
	// ICloudDir is the folder the iCloud mode uses; ICloudHasFile is true
	// when lanflow.yaml (or its iCloud placeholder) already exists there.
	ICloudAvailable bool
	// ICloudUnknown: nothing has looked for it, so ICloudAvailable says
	// nothing yet (API.LookForICloud).
	ICloudUnknown bool
	// Denied: the system does not let the folder be read, so sync stopped;
	// Error says so.
	Denied bool
	// Paused: something the file carries cannot be read on this machine
	// (API.Unreadable), so sync waits; Error says so.
	Paused bool
	// NewKeyBackups: Paused is for the user's yes to a new local key
	// (API.NewLocalKey), as so many old backups open only with the lost one.
	NewKeyBackups int
	ICloudDir     string
	ICloudHasFile bool

	// AutoSync is true when background automatic push/pull is enabled
	// (!Settings.Sync.Manual). PendingLocal is true when local changes
	// have not yet been written to the sync file (relevant in manual mode).
	AutoSync     bool
	PendingLocal bool

	LastAppliedAt time.Time // the last external change loaded
	LastWrittenAt time.Time // the last time this machine wrote the file
	Summary       string    // what the last external change did, "" when none

	// Error is why the last external change was refused (or the file
	// could not be written); ErrorLine is the line it points at, 0 when
	// unknown. The running configuration was left as it was.
	Error     string
	ErrorLine int
	// WriteFailed: Error is that this machine's configuration could not be
	// written, not that a change of the file was refused.
	WriteFailed bool

	// Pending is the external change waiting for the user's confirmation
	// (State == SyncStatePending), nil when none. Until it is confirmed,
	// or the file is overwritten with this machine's configuration
	// (SyncConfigNow push), this machine neither loads nor writes the file.
	Pending *SyncPending

	// Conflicts are copies the sync service left beside the file
	// ("lanflow 2.yaml"); the user picks which one to keep
	// (API.ResolveConfigConflict). Nothing is deleted automatically.
	Conflicts []string

	// MissingSecrets names the subscriptions whose link is a keychain
	// reference this machine's keychain does not have: they wait for the
	// user to enter the link again (Subscription.NeedsURL).
	MissingSecrets []string
	// MissingNodeSecrets names the manual nodes whose credentials are
	// keychain references this machine's keychain does not have: they wait
	// for the user to enter their credentials again (or unlock sync).
	MissingNodeSecrets []string
	// WebDAVPasswordMissing: the file says a WebDAV password is set, and
	// this machine's keychain has none.
	WebDAVPasswordMissing bool

	// Encrypted: the file seals its secrets with the sync passphrase
	// (API.SetSyncPassphrase). Locked: this machine has no key that opens
	// them; LockedSecrets of them wait for API.UnlockSync.
	// PassphraseChanged: this machine had a key, and the file was sealed
	// again with another passphrase (changed on another device).
	Encrypted         bool
	Locked            bool
	PassphraseChanged bool
	LockedSecrets     int

	// Data is the state of the data bundle (data/ beside lanflow.yaml).
	Data DataSyncStatus
}

// Answers to the choice when sync is turned on beside an existing file
// (API.SetConfigSync).
const (
	SyncUseFile  = "file"  // load the file, replacing this machine's configuration
	SyncUseLocal = "local" // write this machine's configuration over the file
)

// ConfigApplyResult is what API.ApplyConfigFile did or, for a dry run,
// would do.
type ConfigApplyResult struct {
	Applied bool       // false for a dry run or when nothing changed
	Changed []string   // the parts that change: "settings", "overrides", "customRules", "manualNodes", "proxyChains", "subscriptions"
	Diff    []DiffLine // this machine's configuration → the file, as lanflow.yaml text
	Summary string     // one sentence for people
}
