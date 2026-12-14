package syncfile

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// The three-way comparison of the data bundle (specs/data-bundle-sync):
// for every item it compares this device's copy, the sync folder's copy
// and the base — the MAC each item had when this device last synced
// (data-sync-state.json) — and decides the item's state, the choice made
// when the user changes nothing, and the choices the user may make.
// Nothing is written: the plan is shown, and only what the user confirms
// is applied. Without a base (an import, or an item never synced here)
// it is a two-way comparison, and an item present on both sides with
// different contents is a conflict.

// DataSide is one side of an item: this device's or the sync folder's.
type DataSide struct {
	MAC        string // DataItemMAC of the plaintext; empty when not present
	Deleted    bool   // a tombstone: deleted on this side
	Present    bool   // the item exists on this side
	Size       int64  // plaintext bytes
	Incomplete bool   // the sync folder's file is not (fully) downloaded or fails its fileSha256
}

// present reports whether the side holds the item (a tombstone does not).
func (s DataSide) present() bool { return s.Present && !s.Deleted }

// DataState is what the comparison found for an item.
type DataState string

// The item states.
const (
	DataSame          DataState = "same"          // the same on both sides, or gone from both
	DataLocalOnly     DataState = "localOnly"     // only on this device: to upload
	DataRemoteOnly    DataState = "remoteOnly"    // only in the sync folder: to download
	DataLocalChanged  DataState = "localChanged"  // changed on this device since the last sync
	DataRemoteChanged DataState = "remoteChanged" // changed in the sync folder since the last sync
	DataConflict      DataState = "conflict"      // changed (or deleted) on both sides, or different with no base
	DataLocalDeleted  DataState = "localDeleted"  // deleted on this device, unchanged in the sync folder
	DataRemoteDeleted DataState = "remoteDeleted" // deleted in the sync folder, unchanged on this device
	DataKindMismatch  DataState = "kindMismatch"  // one subscription ID of different kinds on the two sides
	DataTooLarge      DataState = "tooLarge"      // above MaxDataItemSize: never written
	DataIncomplete    DataState = "incomplete"    // the sync folder's file is not complete: decide later
)

// DataChoice is what to do with an item.
type DataChoice string

// The choices.
const (
	DataKeepLocal DataChoice = "keepLocal" // this device's copy (or its deletion) wins
	DataUseRemote DataChoice = "useRemote" // the sync folder's copy (or its deletion) wins
	DataKeepBoth  DataChoice = "keepBoth"  // the sync folder's copy is stored here as a copy under a new ID; this device's is uploaded
	DataSkip      DataChoice = "skip"      // leave both sides alone this time
)

// DataPlanItem is the plan for one item. Key is DataKey(Kind, ID). For a
// kindMismatch, Kind is this device's kind and RemoteKind the sync
// folder's; otherwise RemoteKind is empty. Name and Problems are left to
// the caller, which knows the names and why a file could not be read.
type DataPlanItem struct {
	Kind       DataKind
	ID, Name   string
	RemoteKind DataKind
	Local      DataSide
	Remote     DataSide
	Base       string // the item's MAC at the last sync; empty without one
	State      DataState
	Default    DataChoice
	Allowed    []DataChoice
	Problems   []string
}

// DataKey is the key of item kind/id in PlanData's maps and in the base
// (data-sync-state.json): "<kind>/<id>".
func DataKey(kind DataKind, id string) string { return string(kind) + "/" + id }

// ParseDataKey splits a DataKey; ok is false for a malformed key.
func ParseDataKey(key string) (kind DataKind, id string, ok bool) {
	k, id, found := strings.Cut(key, "/")
	kind = DataKind(k)
	if !found || !kind.Valid() || !idPattern.MatchString(id) {
		return "", "", false
	}
	return kind, id, true
}

// Key is DataKey(it.Kind, it.ID).
func (it DataPlanItem) Key() string { return DataKey(it.Kind, it.ID) }

// subscriptionKind reports whether items of kind k are keyed by a
// subscription ID: such items of different kinds share one ID space.
func subscriptionKind(k DataKind) bool {
	return k == DataLocal || k == DataAggregate || k == DataContent
}

// PlanData compares this device's items (local), the sync folder's
// (remote, from the manifest) and the base, all keyed by DataKey, and
// returns the plan of every item present on at least one side, sorted by
// kind and ID. A nil base, or a key missing from it, compares two ways.
// Malformed keys are ignored. An item gone from both sides needs nothing
// and is left out.
//
// Only a tombstone deletes in the sync folder: an item missing there
// without one (its tombstone pruned, or the folder reset) is uploaded
// again rather than deleted here. On this device an item missing is
// deleted when the base has it.
func PlanData(local, remote map[string]DataSide, base map[string]string) []DataPlanItem {
	keys := make(map[string]bool, len(local)+len(remote))
	for k := range local {
		keys[k] = true
	}
	for k := range remote {
		keys[k] = true
	}

	type ref struct {
		kind DataKind
		id   string
	}
	var plan []DataPlanItem
	// Subscription IDs present on one side only, by ID: candidates for a
	// kind mismatch with an item of the same ID on the other side.
	localOnly := map[string][]ref{}
	remoteOnly := map[string][]ref{}
	var rest []ref
	for k := range keys {
		kind, id, ok := ParseDataKey(k)
		if !ok {
			continue
		}
		l, r := local[k], remote[k]
		if !l.present() && !r.present() {
			continue
		}
		rf := ref{kind, id}
		switch {
		case subscriptionKind(kind) && l.present() && !r.present():
			localOnly[id] = append(localOnly[id], rf)
		case subscriptionKind(kind) && r.present() && !l.present():
			remoteOnly[id] = append(remoteOnly[id], rf)
		default:
			rest = append(rest, rf)
		}
	}

	byKind := func(a, b ref) int { return cmp.Compare(a.kind, b.kind) }
	for id, ls := range localOnly {
		rs := remoteOnly[id]
		slices.SortFunc(ls, byKind)
		slices.SortFunc(rs, byKind)
		n := min(len(ls), len(rs))
		for i := range n {
			lk, rk := DataKey(ls[i].kind, id), DataKey(rs[i].kind, id)
			it := DataPlanItem{
				Kind: ls[i].kind, ID: id, RemoteKind: rs[i].kind,
				Local: local[lk], Remote: remote[rk], Base: base[lk],
			}
			if !checkItem(&it) {
				it.State, it.Default, it.Allowed = DataKindMismatch, DataSkip, []DataChoice{DataKeepBoth, DataSkip}
			}
			plan = append(plan, it)
		}
		rest = append(rest, ls[n:]...)
		rest = append(rest, rs[n:]...)
		delete(remoteOnly, id)
	}
	for _, rs := range remoteOnly {
		rest = append(rest, rs...)
	}

	for _, rf := range rest {
		k := DataKey(rf.kind, rf.id)
		it := DataPlanItem{Kind: rf.kind, ID: rf.id, Local: local[k], Remote: remote[k], Base: base[k]}
		if !checkItem(&it) {
			compareItem(&it)
		}
		plan = append(plan, it)
	}

	slices.SortFunc(plan, func(a, b DataPlanItem) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.ID, b.ID), cmp.Compare(a.RemoteKind, b.RemoteKind))
	})
	return plan
}

// checkItem settles the states that come before the comparison: equal
// contents, an item too large to write, and an incomplete file. It
// reports whether it set the state.
func checkItem(it *DataPlanItem) bool {
	l, r := it.Local, it.Remote
	switch {
	case l.present() && r.present() && it.RemoteKind == "" && l.MAC == r.MAC:
		// Equal by MAC: nothing to write, the file is not needed.
		it.State, it.Default, it.Allowed = DataSame, DataSkip, []DataChoice{DataSkip}
	case l.present() && l.Size > MaxDataItemSize, r.present() && r.Size > MaxDataItemSize:
		it.State, it.Default, it.Allowed = DataTooLarge, DataSkip, []DataChoice{DataSkip}
	case r.present() && r.Incomplete:
		it.State, it.Default, it.Allowed = DataIncomplete, DataSkip, []DataChoice{DataSkip}
	default:
		return false
	}
	return true
}

// compareItem is the comparison of an item of one kind on both sides, at
// least one of which holds it and whose contents differ.
func compareItem(it *DataPlanItem) {
	l, r, b := it.Local, it.Remote, it.Base
	// keepBoth stores the sync folder's copy under a new ID; downloaded
	// content belongs to its link subscription and has no copy.
	both := []DataChoice{DataKeepLocal, DataUseRemote, DataKeepBoth, DataSkip}
	if it.Kind == DataContent {
		both = []DataChoice{DataKeepLocal, DataUseRemote, DataSkip}
	}
	oneGone := []DataChoice{DataKeepLocal, DataUseRemote, DataSkip}
	set := func(s DataState, def DataChoice, allowed []DataChoice) {
		it.State, it.Default, it.Allowed = s, def, allowed
	}
	switch {
	case l.present() && r.present(): // different contents
		switch {
		case b == "":
			set(DataConflict, DataSkip, both)
		case l.MAC == b:
			set(DataRemoteChanged, DataUseRemote, both)
		case r.MAC == b:
			set(DataLocalChanged, DataKeepLocal, both)
		default:
			set(DataConflict, DataSkip, both)
		}
	case l.present() && r.Deleted: // a tombstone in the sync folder
		if b != "" && l.MAC == b {
			set(DataRemoteDeleted, DataUseRemote, oneGone)
		} else {
			// Changed here since, or never synced here: the deletion
			// may not have seen this copy.
			set(DataConflict, DataSkip, oneGone)
		}
	case l.present(): // missing in the sync folder, no tombstone
		set(DataLocalOnly, DataKeepLocal, []DataChoice{DataKeepLocal, DataSkip})
	default: // only in the sync folder
		switch {
		case b == "":
			set(DataRemoteOnly, DataUseRemote, []DataChoice{DataUseRemote, DataSkip})
		case r.MAC == b:
			set(DataLocalDeleted, DataKeepLocal, oneGone)
		default:
			set(DataConflict, DataSkip, oneGone)
		}
	}
}

// DataTombstoneTTL is how long a tombstone stays in the manifest.
const DataTombstoneTTL = 30 * 24 * time.Hour

// PruneTombstones returns m without the tombstones whose ModifiedAt is
// DataTombstoneTTL or more before now; a tombstone without a time counts
// as expired. m itself is not changed.
func PruneTombstones(m DataManifest, now time.Time) DataManifest {
	items := make([]DataEntry, 0, len(m.Items))
	for _, e := range m.Items {
		if e.Deleted && now.Sub(e.ModifiedAt) >= DataTombstoneTTL {
			continue
		}
		items = append(items, e)
	}
	m.Items = items
	return m
}
