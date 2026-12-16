package model

// The data bundle (specs/data-bundle-sync): what lanflow.yaml does not
// carry — local file subscriptions, aggregate subscriptions, aggregate
// templates and, optionally, link subscriptions' downloaded content —
// moved to the sync folder's data/ directory or packed into a .lanflow
// file. Every change is planned first (API.DataBundlePlan,
// API.ImportLanflowPackPlan), shown, and applied only as confirmed.

// Plan targets (DataPlan.Target).
const (
	DataTargetICloud = "icloud" // the iCloud sync folder's data/
	DataTargetFolder = "folder" // a custom sync folder's data/
	DataTargetPack   = "pack"   // a .lanflow file being imported
)

// DataPlan is the plan of a data bundle sync or a .lanflow import:
// nothing has been written yet. ID names it for the apply (valid for 10
// minutes, and only while neither side changes).
type DataPlan struct {
	ID       string
	Items    []DataPlanItem
	Warnings []string
	Target   string // DataTarget*
}

// DataPlanItem is the plan of one item. Key ("<kind>/<id>") is the key of
// the choices map given to the apply. Kind is "local", "aggregate",
// "template" or "content"; RemoteKind is the other side's kind for a
// "kindMismatch", "" otherwise. State, Default and Allowed use the values
// of syncfile.DataState and syncfile.DataChoice ("keepLocal",
// "useRemote", "keepBoth", "skip").
type DataPlanItem struct {
	Key        string
	Kind       string
	ID         string
	Name       string
	RemoteKind string
	State      string
	Default    string
	Allowed    []string
	Problems   []string
}

// DataApplyResult is what applying a plan did. BackupDir holds the copies
// of what was replaced ("" when nothing was); Errors are the items that
// could not be applied, the rest having been applied.
type DataApplyResult struct {
	Applied   int
	Skipped   int
	BackupDir string
	Errors    []string
}

// DataSyncStatus is the data bundle's part of ConfigSyncStatus.
type DataSyncStatus struct {
	Enabled    bool   // the sync folder has a data bundle this machine can open
	Generation int    // the manifest's generation last seen
	Pending    int    // items waiting to be synced
	Conflicts  int    // items changed on both sides, waiting for the user
	Error      string // why the data bundle cannot be synced now, "" when it can

	// Unverified says, for people, why the folder's manifest is not
	// verified (no MAC, a MAC that does not match, or an older generation
	// than this machine synced): the bundle is then not applied
	// automatically, only from a plan the user confirmed. "" when verified.
	Unverified string
}
