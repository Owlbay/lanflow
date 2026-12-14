package syncfile

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func macOf(c byte) string { return strings.Repeat(string(c), 64) }

func have(c byte) DataSide { return DataSide{MAC: macOf(c), Present: true, Size: 100} }

var tomb = DataSide{Deleted: true}

func TestPlanDataStates(t *testing.T) {
	t.Parallel()
	all := []DataChoice{DataKeepLocal, DataUseRemote, DataKeepBoth, DataSkip}
	oneGone := []DataChoice{DataKeepLocal, DataUseRemote, DataSkip}
	only := func(c DataChoice) []DataChoice { return []DataChoice{c, DataSkip} }
	skip := []DataChoice{DataSkip}

	big := have('a')
	big.Size = MaxDataItemSize + 1
	atLimit := have('a')
	atLimit.Size = MaxDataItemSize
	partial := have('b')
	partial.Incomplete = true
	partialSame := have('a')
	partialSame.Incomplete = true

	const noBase = "-" // the key is missing from the base
	tests := []struct {
		name          string
		kind          DataKind
		local, remote DataSide
		base          string
		state         DataState
		def           DataChoice
		allowed       []DataChoice
	}{
		{"same", DataLocal, have('a'), have('a'), macOf('a'), DataSame, DataSkip, skip},
		{"same without base", DataLocal, have('a'), have('a'), noBase, DataSame, DataSkip, skip},
		{"same while remote incomplete", DataLocal, have('a'), partialSame, macOf('a'), DataSame, DataSkip, skip},
		{"local only", DataAggregate, have('a'), DataSide{}, noBase, DataLocalOnly, DataKeepLocal, only(DataKeepLocal)},
		{"local only, missing remotely without tombstone", DataAggregate, have('a'), DataSide{}, macOf('a'), DataLocalOnly, DataKeepLocal, only(DataKeepLocal)},
		{"remote only", DataTemplate, DataSide{}, have('a'), noBase, DataRemoteOnly, DataUseRemote, only(DataUseRemote)},
		{"local changed", DataLocal, have('b'), have('a'), macOf('a'), DataLocalChanged, DataKeepLocal, all},
		{"remote changed", DataLocal, have('a'), have('b'), macOf('a'), DataRemoteChanged, DataUseRemote, all},
		{"conflict: both changed", DataAggregate, have('b'), have('c'), macOf('a'), DataConflict, DataSkip, all},
		{"conflict: different without base", DataAggregate, have('b'), have('c'), noBase, DataConflict, DataSkip, all},
		{"content conflict has no copy", DataContent, have('b'), have('c'), macOf('a'), DataConflict, DataSkip, oneGone},
		{"content remote changed has no copy", DataContent, have('a'), have('b'), macOf('a'), DataRemoteChanged, DataUseRemote, oneGone},
		{"local deleted", DataLocal, DataSide{}, have('a'), macOf('a'), DataLocalDeleted, DataKeepLocal, oneGone},
		{"local deleted, local tombstone", DataLocal, tomb, have('a'), macOf('a'), DataLocalDeleted, DataKeepLocal, oneGone},
		{"conflict: deleted here, changed there", DataLocal, DataSide{}, have('b'), macOf('a'), DataConflict, DataSkip, oneGone},
		{"remote deleted", DataTemplate, have('a'), tomb, macOf('a'), DataRemoteDeleted, DataUseRemote, oneGone},
		{"conflict: changed here, deleted there", DataTemplate, have('b'), tomb, macOf('a'), DataConflict, DataSkip, oneGone},
		{"conflict: tombstone without base", DataTemplate, have('a'), tomb, noBase, DataConflict, DataSkip, oneGone},
		{"too large locally", DataLocal, big, DataSide{}, noBase, DataTooLarge, DataSkip, skip},
		{"too large remotely", DataLocal, DataSide{}, big, noBase, DataTooLarge, DataSkip, skip},
		{"too large, changed", DataLocal, have('b'), big, macOf('b'), DataTooLarge, DataSkip, skip},
		{"at the size limit", DataLocal, atLimit, DataSide{}, noBase, DataLocalOnly, DataKeepLocal, only(DataKeepLocal)},
		{"incomplete download", DataLocal, DataSide{}, partial, noBase, DataIncomplete, DataSkip, skip},
		{"incomplete, changed", DataLocal, have('a'), partial, macOf('a'), DataIncomplete, DataSkip, skip},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			key := DataKey(tc.kind, "abc")
			local, remote := map[string]DataSide{}, map[string]DataSide{}
			if tc.local != (DataSide{}) {
				local[key] = tc.local
			}
			if tc.remote != (DataSide{}) {
				remote[key] = tc.remote
			}
			base := map[string]string{}
			if tc.base != noBase {
				base[key] = tc.base
			}
			plan := PlanData(local, remote, base)
			if len(plan) != 1 {
				t.Fatalf("plan has %d items, want 1: %+v", len(plan), plan)
			}
			it := plan[0]
			if it.Kind != tc.kind || it.ID != "abc" || it.Key() != key || it.RemoteKind != "" {
				t.Fatalf("item %s/%s (remote kind %q), want %s", it.Kind, it.ID, it.RemoteKind, key)
			}
			if it.State != tc.state || it.Default != tc.def || !slices.Equal(it.Allowed, tc.allowed) {
				t.Fatalf("got %s default %s allowed %v, want %s default %s allowed %v",
					it.State, it.Default, it.Allowed, tc.state, tc.def, tc.allowed)
			}
			if !slices.Contains(it.Allowed, it.Default) {
				t.Fatalf("default %s not allowed in %v", it.Default, it.Allowed)
			}
			if it.Local != local[key] || it.Remote != remote[key] {
				t.Fatalf("sides not carried: %+v %+v", it.Local, it.Remote)
			}
			if want := base[key]; it.Base != want {
				t.Fatalf("base %q, want %q", it.Base, want)
			}
		})
	}
}

// TestPlanDataImport is the two-way comparison of an import: no base at
// all, so a difference is a conflict, never a one-sided change.
func TestPlanDataImport(t *testing.T) {
	t.Parallel()
	local := map[string]DataSide{
		"local/same":      have('a'),
		"local/differ":    have('a'),
		"aggregate/mine":  have('a'),
		"template/differ": have('a'),
	}
	remote := map[string]DataSide{
		"local/same":      have('a'),
		"local/differ":    have('b'),
		"aggregate/new":   have('a'),
		"template/differ": have('c'),
	}
	got := map[string]DataState{}
	for _, it := range PlanData(local, remote, nil) {
		got[it.Key()] = it.State
		if it.Base != "" {
			t.Fatalf("%s: base %q without a base", it.Key(), it.Base)
		}
	}
	want := map[string]DataState{
		"local/same":      DataSame,
		"local/differ":    DataConflict,
		"aggregate/mine":  DataLocalOnly,
		"aggregate/new":   DataRemoteOnly,
		"template/differ": DataConflict,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, s := range want {
		if got[k] != s {
			t.Fatalf("%s: %s, want %s (all: %v)", k, got[k], s, got)
		}
	}
}

func TestPlanDataKindMismatch(t *testing.T) {
	t.Parallel()
	local := map[string]DataSide{
		"local/x":     have('a'),
		"aggregate/y": have('a'),
		"local/z":     have('a'),
	}
	remote := map[string]DataSide{
		"aggregate/x": have('b'),
		"content/y":   have('b'),
		"template/z":  have('b'), // templates have their own IDs: no mismatch
	}
	base := map[string]string{"local/x": macOf('a')}
	plan := PlanData(local, remote, base)
	type row struct {
		kind, remoteKind DataKind
		id               string
		state            DataState
	}
	var got []row
	for _, it := range plan {
		got = append(got, row{it.Kind, it.RemoteKind, it.ID, it.State})
		if it.State == DataKindMismatch {
			if it.Default != DataSkip || !slices.Equal(it.Allowed, []DataChoice{DataKeepBoth, DataSkip}) {
				t.Fatalf("%s: default %s allowed %v", it.ID, it.Default, it.Allowed)
			}
			if it.Local != local[DataKey(it.Kind, it.ID)] || it.Remote != remote[DataKey(it.RemoteKind, it.ID)] {
				t.Fatalf("%s: sides not carried: %+v", it.ID, it)
			}
		}
	}
	want := []row{
		{DataAggregate, DataContent, "y", DataKindMismatch},
		{DataLocal, DataAggregate, "x", DataKindMismatch},
		{DataLocal, "", "z", DataLocalOnly},
		{DataTemplate, "", "z", DataRemoteOnly},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if plan[1].Base != macOf('a') {
		t.Fatalf("mismatch base %q, want this device's", plan[1].Base)
	}
}

// TestPlanDataKindMismatchChecks: a mismatched pair that is too large or
// incomplete reports that, not the mismatch.
func TestPlanDataKindMismatchChecks(t *testing.T) {
	t.Parallel()
	big := have('a')
	big.Size = MaxDataItemSize + 1
	partial := have('b')
	partial.Incomplete = true
	plan := PlanData(
		map[string]DataSide{"local/x": big, "local/y": have('a')},
		map[string]DataSide{"aggregate/x": have('b'), "aggregate/y": partial},
		nil)
	if len(plan) != 2 || plan[0].State != DataTooLarge || plan[1].State != DataIncomplete {
		t.Fatalf("got %+v", plan)
	}
	if plan[0].RemoteKind != DataAggregate || plan[1].RemoteKind != DataAggregate {
		t.Fatalf("pair lost its remote kind: %+v", plan)
	}
}

// TestPlanDataTombstones: an item deleted on both sides, or only a
// tombstone left, needs nothing; a mismatch is not paired with a
// tombstone.
func TestPlanDataTombstones(t *testing.T) {
	t.Parallel()
	local := map[string]DataSide{
		"local/gone":  tomb,
		"local/x":     have('a'),
		"aggregate/y": have('a'),
	}
	remote := map[string]DataSide{
		"local/gone":  tomb,
		"local/old":   tomb,
		"aggregate/x": tomb,
		"aggregate/y": tomb,
	}
	base := map[string]string{"local/gone": macOf('a'), "local/old": macOf('a'), "aggregate/y": macOf('a')}
	plan := PlanData(local, remote, base)
	var got []string
	for _, it := range plan {
		got = append(got, it.Key()+"="+string(it.State))
	}
	want := []string{"aggregate/y=remoteDeleted", "local/x=localOnly"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPlanDataIgnoresMalformedKeys(t *testing.T) {
	t.Parallel()
	plan := PlanData(
		map[string]DataSide{"bogus/x": have('a'), "local": have('a'), "local/a/b": have('a'), "local/ok": have('a')},
		map[string]DataSide{"/x": have('a')},
		nil)
	if len(plan) != 1 || plan[0].Key() != "local/ok" {
		t.Fatalf("got %+v", plan)
	}
	if PlanData(nil, nil, nil) != nil {
		t.Fatal("empty plan not nil")
	}
}

func TestPlanDataSorted(t *testing.T) {
	t.Parallel()
	local := map[string]DataSide{}
	for _, k := range []string{"template/b", "local/c", "aggregate/z", "local/a", "content/m"} {
		local[k] = have('a')
	}
	for range 5 { // map order varies; the plan's must not
		var got []string
		for _, it := range PlanData(local, nil, nil) {
			got = append(got, it.Key())
		}
		want := []string{"aggregate/z", "content/m", "local/a", "local/c", "template/b"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestParseDataKey(t *testing.T) {
	t.Parallel()
	kind, id, ok := ParseDataKey(DataKey(DataAggregate, "a1-b_2"))
	if !ok || kind != DataAggregate || id != "a1-b_2" {
		t.Fatalf("got %q %q %v", kind, id, ok)
	}
	for _, k := range []string{"", "local", "local/", "/id", "nope/id", "local/a/b", "local/a b"} {
		if _, _, ok := ParseDataKey(k); ok {
			t.Fatalf("%q parsed", k)
		}
	}
}

func TestPlanDataPruneTombstones(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	m := DataManifest{Format: DataManifestFormat, V: 1, Items: []DataEntry{
		{Kind: DataLocal, ID: "live", MAC: macOf('a'), FileSha256: macOf('b'), ModifiedAt: now.Add(-400 * 24 * time.Hour)},
		{Kind: DataLocal, ID: "fresh", Deleted: true, ModifiedAt: now.Add(-DataTombstoneTTL + time.Second)},
		{Kind: DataLocal, ID: "expired", Deleted: true, ModifiedAt: now.Add(-DataTombstoneTTL)},
		{Kind: DataLocal, ID: "old", Deleted: true, ModifiedAt: now.Add(-90 * 24 * time.Hour)},
		{Kind: DataLocal, ID: "untimed", Deleted: true},
		{Kind: DataLocal, ID: "future", Deleted: true, ModifiedAt: now.Add(time.Hour)},
	}}
	before := slices.Clone(m.Items)
	got := PruneTombstones(m, now)
	var ids []string
	for _, e := range got.Items {
		ids = append(ids, e.ID)
	}
	if want := []string{"live", "fresh", "future"}; !slices.Equal(ids, want) {
		t.Fatalf("kept %v, want %v", ids, want)
	}
	if !slices.Equal(m.Items, before) {
		t.Fatal("the input manifest was changed")
	}
	if got.Format != m.Format || got.V != m.V {
		t.Fatal("manifest fields lost")
	}
}
