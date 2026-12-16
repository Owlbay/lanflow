package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// Authentication of lanflow.yaml on the loading side (specs/sync-integrity
// §2, §3): an external change loads by itself only when it is sealed with
// this machine's key, its MAC is right and its sequence number is not
// older than one accepted here; anything else waits for the user.

// ---- helpers (also used by the older sync tests) ----

// confirmPending checks that h's sync file has a change waiting for the
// user (for reason, "" = any) and confirms it.
func confirmPending(t *testing.T, h *harness, reason string) (model.ConfigApplyResult, error) {
	t.Helper()
	st := h.s.ConfigSyncStatus()
	if st.State != model.SyncStatePending || st.Pending == nil || st.Pending.Hash == "" || (reason != "" && st.Pending.Reason != reason) {
		t.Fatalf("no change pending (want reason %q): %+v pending %+v", reason, st, st.Pending)
	}
	return h.s.ConfirmSyncFile(st.Pending.Hash)
}

// mustConfirm is confirmPending that must load.
func mustConfirm(t *testing.T, h *harness, reason string) model.ConfigApplyResult {
	t.Helper()
	res, err := confirmPending(t, h, reason)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil {
		t.Fatalf("status after confirming = %+v", st)
	}
	return res
}

// sealSync turns the sync passphrase on for h, so its file is signed.
func sealSync(t *testing.T, h *harness) {
	t.Helper()
	if err := h.s.SetSyncPassphrase(sealPass); err != nil {
		t.Fatal(err)
	}
}

// writeSigned replaces the sync file as another device with the same
// passphrase would: edited, then stamped with the next sequence number
// under h's key.
func writeSigned(t *testing.T, h *harness, dir string, edit func(d *syncfile.Doc)) []byte {
	t.Helper()
	d := readSync(t, dir)
	edit(&d)
	key := h.s.sealKey()
	if key == nil || d.Encryption == nil {
		t.Fatal("writeSigned: the sync file is not sealed with a key this device has")
	}
	seq := max(d.Encryption.Seq, h.s.acceptedSeq(dir)) + 1
	if err := syncfile.StampDoc(&d, key, seq); err != nil {
		t.Fatal(err)
	}
	data := syncfile.Encode(d)
	if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func writeSyncBytes(t *testing.T, dir string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, syncfile.FileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pendingNotices counts the notices about a change to confirm.
func pendingNotices(h *harness) int {
	n := 0
	for _, nt := range h.s.TakeNotices() {
		if nt.Kind == "error" && nt.Title == "同步文件有待确认的改动" {
			n++
		}
	}
	return n
}

// unlockedPair is two devices with the same passphrase: A sealed the file,
// B (its core running) took it and entered the passphrase. Both have
// synced once.
func unlockedPair(t *testing.T) (a, b *harness, dir string) {
	t.Helper()
	a, _, dir = sealedDevice(t)
	b, _ = secondDevice(t, dir)
	if err := b.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := b.s.UnlockSync(sealPass); err != nil {
		t.Fatal(err)
	}
	step(b)
	step(a)
	if st := a.s.ConfigSyncStatus(); st.State != model.SyncStateOK {
		t.Fatalf("A after B joined = %+v", st)
	}
	return a, b, dir
}

// ---- tests ----

// TestSyncIntegritySignedChangesLoad: between two devices with the same
// passphrase every write carries a MAC and a growing sequence number,
// and each device loads the other's changes by itself.
func TestSyncIntegritySignedChangesLoad(t *testing.T) {
	t.Parallel()
	a, b, dir := unlockedPair(t)
	first := readSync(t, dir)
	if first.Encryption == nil || first.Encryption.MAC == "" || first.Encryption.Seq < 1 {
		t.Fatalf("A's file is not signed: %+v", first.Encryption)
	}
	if err := syncfile.VerifyDoc(first, a.s.sealKey()); err != nil {
		t.Fatalf("A's file does not verify: %v", err)
	}

	// A changes a setting: B loads it without asking
	set := a.s.Settings()
	set.LogLevel = "warning"
	if err := a.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	markDirty(a)
	step(a)
	fromA := readSync(t, dir)
	if fromA.Encryption.Seq <= first.Encryption.Seq || syncfile.VerifyDoc(fromA, a.s.sealKey()) != nil {
		t.Fatalf("A's write: seq %d after %d", fromA.Encryption.Seq, first.Encryption.Seq)
	}
	before := reloads(b)
	step(b)
	if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil || b.s.Settings().LogLevel != "warning" {
		t.Fatalf("B did not load A's signed change: %+v, log level %s", st, b.s.Settings().LogLevel)
	}
	if reloads(b) == before {
		t.Fatal("B's core was not reloaded with A's change")
	}
	if got := b.s.acceptedSeq(dir); got != fromA.Encryption.Seq {
		t.Fatalf("B accepted seq %d, want %d", got, fromA.Encryption.Seq)
	}
	if n := pendingNotices(b); n != 0 {
		t.Fatalf("%d pending notices for a verified change", n)
	}

	// B changes a rule: A loads it, and B's write is newer than A's
	if _, err := b.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "b.example", Target: "DIRECT"}); err != nil {
		t.Fatal(err)
	}
	markDirty(b)
	step(b)
	fromB := readSync(t, dir)
	if fromB.Encryption.Seq <= fromA.Encryption.Seq || fromB.Encryption.MAC == "" {
		t.Fatalf("B's write: seq %d after %d, mac %q", fromB.Encryption.Seq, fromA.Encryption.Seq, fromB.Encryption.MAC)
	}
	step(a)
	if st := a.s.ConfigSyncStatus(); st.State != model.SyncStateOK || len(a.s.CustomRules()) != 1 || a.s.CustomRules()[0].Payload != "b.example" {
		t.Fatalf("A did not load B's signed change: %+v rules %+v", st, a.s.CustomRules())
	}
	// the accepted sequence number is kept with the hashes
	data, err := os.ReadFile(a.s.syncStatePath())
	if err != nil {
		t.Fatal(err)
	}
	var p syncPersist
	if json.Unmarshal(data, &p) != nil || p.Seqs[syncPathKey(dir)] != fromB.Encryption.Seq {
		t.Fatalf("persisted seqs = %v, want %d", p.Seqs, fromB.Encryption.Seq)
	}
}

// TestSyncIntegrityUnverifiedChangesWait: a tampered field, a removed MAC,
// a removed encryption block and a replayed old file all wait for the
// user; the running configuration stays as it was.
func TestSyncIntegrityUnverifiedChangesWait(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, reason string
		write        func(t *testing.T, a, b *harness, dir string, old []byte)
	}{
		{"tampered field", model.SyncUnverifiedBadMAC, func(t *testing.T, a, b *harness, dir string, old []byte) {
			writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "debug" })
		}},
		{"tampered override", model.SyncUnverifiedBadMAC, func(t *testing.T, a, b *harness, dir string, old []byte) {
			writeExternal(t, dir, func(d *syncfile.Doc) {
				d.Overrides = append(d.Overrides, syncfile.Override{ID: "evil1", Name: "x", Enabled: true, Global: true, Text: "ipv6: false\n"})
			})
		}},
		{"mac removed", model.SyncUnverifiedNoMAC, func(t *testing.T, a, b *harness, dir string, old []byte) {
			writeExternal(t, dir, func(d *syncfile.Doc) {
				e := *d.Encryption
				e.MAC = ""
				d.Encryption = &e
				d.Settings.LogLevel = "debug"
			})
		}},
		{"encryption removed", model.SyncUnverifiedUnsigned, func(t *testing.T, a, b *harness, dir string, old []byte) {
			writeExternal(t, dir, func(d *syncfile.Doc) {
				*d = stripPassword(refsOnly(*d))
				d.Settings.LogLevel = "debug"
			})
		}},
		{"old file replayed", model.SyncUnverifiedRollback, func(t *testing.T, a, b *harness, dir string, old []byte) {
			writeSyncBytes(t, dir, old)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, b, dir := unlockedPair(t)
			old := syncFileBytes(t, dir) // signed, log level info
			// a newer signed version, loaded by B: the old one is a replay now
			writeSigned(t, a, dir, func(d *syncfile.Doc) { d.Settings.AllowLAN = true })
			step(b)
			if !b.s.Settings().AllowLAN || b.s.ConfigSyncStatus().State != model.SyncStateOK {
				t.Fatalf("signed change not loaded: %+v", b.s.ConfigSyncStatus())
			}
			pendingNotices(b)
			set, rules, ovs := b.s.Settings(), b.s.CustomRules(), b.s.OverrideList()
			loads, validated := reloads(b), len(b.core.validated)

			c.write(t, a, b, dir, old)
			ext := syncFileBytes(t, dir)
			step(b)
			st := b.s.ConfigSyncStatus()
			if st.State != model.SyncStatePending || st.Pending == nil || st.Pending.Reason != c.reason {
				t.Fatalf("status = %+v pending %+v, want reason %s", st, st.Pending, c.reason)
			}
			if st.Pending.Hash != syncfile.Hash(ext) || st.Pending.Detail == "" || st.Pending.Summary == "" || len(st.Pending.Changed) == 0 {
				t.Fatalf("pending = %+v", st.Pending)
			}
			got := b.s.Settings()
			if got.LogLevel != set.LogLevel || got.AllowLAN != set.AllowLAN || len(b.s.CustomRules()) != len(rules) || len(b.s.OverrideList()) != len(ovs) {
				t.Fatalf("an unverified change was loaded: log %s lan %v", got.LogLevel, got.AllowLAN)
			}
			if reloads(b) != loads || len(b.core.validated) != validated {
				t.Fatal("an unverified change reached the core")
			}
			if n := pendingNotices(b); n != 1 {
				t.Fatalf("%d notices, want 1", n)
			}
			// it stays pending: asked once, and nothing is written over it
			if _, err := b.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "local.example", Target: "DIRECT"}); err != nil {
				t.Fatal(err)
			}
			markDirty(b)
			step(b)
			step(b)
			if got := syncFileBytes(t, dir); string(got) != string(ext) {
				t.Fatal("the pending file was written over")
			}
			if st := b.s.ConfigSyncStatus(); st.State != model.SyncStatePending {
				t.Fatalf("no longer pending: %+v", st)
			}
			if n := pendingNotices(b); n != 0 {
				t.Fatalf("%d more notices for the same change", n)
			}
		})
	}
}

// TestSyncPendingUnsignedConfirm: without a passphrase every external
// change waits for the user; confirming loads it and the state is ok
// again.
func TestSyncPendingUnsignedConfirm(t *testing.T) {
	t.Parallel()
	h, _, dir := syncHarness(t)
	if err := h.s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	loads := reloads(h)
	ext := writeExternal(t, dir, func(d *syncfile.Doc) {
		d.Settings.LogLevel = "warning"
		d.CustomRules = append(d.CustomRules, syncfile.Rule{Type: "DOMAIN", Payload: "u.example", Target: "DIRECT"})
	})
	step(h)
	st := h.s.ConfigSyncStatus()
	if st.State != model.SyncStatePending || st.Pending == nil || st.Pending.Reason != model.SyncUnverifiedUnsigned || st.Pending.Hash != syncfile.Hash(ext) {
		t.Fatalf("status = %+v pending %+v", st, st.Pending)
	}
	if !strings.Contains(st.Pending.Summary, "设置") || !strings.Contains(strings.Join(st.Pending.Changed, ","), "customRules") {
		t.Fatalf("pending summary = %q changed %v", st.Pending.Summary, st.Pending.Changed)
	}
	if h.s.Settings().LogLevel == "warning" || len(h.s.CustomRules()) != 0 || reloads(h) != loads {
		t.Fatal("an unsigned external change was loaded by itself")
	}
	if n := pendingNotices(h); n != 1 {
		t.Fatalf("%d notices, want 1", n)
	}
	res := mustConfirm(t, h, model.SyncUnverifiedUnsigned)
	if !res.Applied || h.s.Settings().LogLevel != "warning" || len(h.s.CustomRules()) != 1 || reloads(h) == loads {
		t.Fatalf("confirmed change not loaded: %+v", res)
	}
	if st := h.s.ConfigSyncStatus(); st.LastAppliedAt.IsZero() || st.Error != "" {
		t.Fatalf("status after confirming = %+v", st)
	}
	// loaded: this machine's own file now, not asked again
	step(h)
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil {
		t.Fatalf("asked again: %+v", st)
	}
	if n := pendingNotices(h); n != 0 {
		t.Fatalf("%d notices after confirming", n)
	}
	// unsigned: no sequence number recorded
	if got := h.s.acceptedSeq(dir); got != 0 {
		t.Fatalf("accepted seq = %d for an unsigned file", got)
	}
}

// TestConfirmSyncFileRefusesAnotherVersion: only the change the user saw
// is loaded.
func TestConfirmSyncFileRefusesAnotherVersion(t *testing.T) {
	t.Parallel()
	h, _, dir := syncHarness(t)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.ConfirmSyncFile("anything"); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("nothing pending: %v", err)
	}
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	step(h)
	st := h.s.ConfigSyncStatus()
	if st.Pending == nil {
		t.Fatalf("not pending: %+v", st)
	}
	seen := st.Pending.Hash
	if _, err := h.s.ConfirmSyncFile("0123"); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("wrong hash: %v", err)
	}
	if _, err := h.s.ConfirmSyncFile(""); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("empty hash: %v", err)
	}
	// the file changes again before the user confirms what they saw
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "debug" })
	if _, err := h.s.ConfirmSyncFile(seen); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("changed file: %v", err)
	}
	if lvl := h.s.Settings().LogLevel; lvl == "warning" || lvl == "debug" {
		t.Fatalf("a refused confirmation loaded the file: %s", lvl)
	}
	// the new version is pending in its turn, and that one loads
	step(h)
	st = h.s.ConfigSyncStatus()
	if st.Pending == nil || st.Pending.Hash == seen {
		t.Fatalf("the new version is not pending: %+v", st.Pending)
	}
	mustConfirm(t, h, model.SyncUnverifiedUnsigned)
	if h.s.Settings().LogLevel != "debug" {
		t.Fatal("the confirmed version was not loaded")
	}
	if _, err := h.s.ConfirmSyncFile(st.Pending.Hash); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("confirming twice: %v", err)
	}
	// a pending change replaced by an invalid file: refused as before,
	// nothing pending any more
	writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	step(h)
	waiting := h.s.ConfigSyncStatus().Pending
	if waiting == nil {
		t.Fatal("not pending")
	}
	bad := strings.Replace(string(syncFileBytes(t, dir)), "mixedPort: 7890", "mixedPort: lots", 1)
	writeSyncBytes(t, dir, []byte(bad))
	step(h)
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateError || st.Pending != nil || st.ErrorLine == 0 {
		t.Fatalf("invalid file over a pending one: %+v", st)
	}
	if _, err := h.s.ConfirmSyncFile(waiting.Hash); !errors.Is(err, ErrSyncPendingChanged) {
		t.Fatalf("confirming a replaced change: %v", err)
	}
}

// TestSyncPendingPushClears: overwriting the file with this machine's
// configuration is the other answer; the change is no longer pending,
// and local changes made meanwhile reach the file.
func TestSyncPendingPushClears(t *testing.T) {
	t.Parallel()
	for _, sealed := range []bool{false, true} {
		name := "unsigned"
		if sealed {
			name = "tampered"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _, dir := syncHarness(t)
			if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
				t.Fatal(err)
			}
			if sealed {
				sealSync(t, h)
			}
			ext := writeExternal(t, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "error" })
			step(h)
			if st := h.s.ConfigSyncStatus(); st.State != model.SyncStatePending {
				t.Fatalf("status = %+v", st)
			}
			localChange(t, h, "mine.example")
			step(h)
			if got := syncFileBytes(t, dir); string(got) != string(ext) {
				t.Fatal("a local change was written over the pending file")
			}
			res, err := h.s.SyncConfigNow(model.SyncDirPush)
			if err != nil || res.Action != "pushed" {
				t.Fatalf("push: %+v %v", res, err)
			}
			st := h.s.ConfigSyncStatus()
			if st.State != model.SyncStateOK || st.Pending != nil {
				t.Fatalf("still pending after the push: %+v", st)
			}
			doc := readSync(t, dir)
			if doc.Settings.LogLevel == "error" || len(doc.CustomRules) != 1 || doc.CustomRules[0].Payload != "mine.example" {
				t.Fatalf("this machine's configuration not written: %+v", doc.CustomRules)
			}
			if sealed && (doc.Encryption == nil || syncfile.VerifyDoc(doc, h.s.sealKey()) != nil) {
				t.Fatal("the pushed file is not signed")
			}
			if h.s.Settings().LogLevel == "error" {
				t.Fatal("the rejected change was loaded")
			}
			step(h)
			if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil {
				t.Fatalf("pending again after the push: %+v", st)
			}
		})
	}
}

// TestSyncPendingPushSameContent: a pending file that holds this
// machine's configuration but is not signed (its MAC was removed) is
// written again, signed, on push; it does not come back as pending.
func TestSyncPendingPushSameContent(t *testing.T) {
	t.Parallel()
	h, _, dir := syncHarness(t)
	if err := h.s.SetConfigSync(model.SyncFolder, dir, ""); err != nil {
		t.Fatal(err)
	}
	sealSync(t, h)
	writeExternal(t, dir, func(d *syncfile.Doc) {
		e := *d.Encryption
		e.MAC, e.Seq = "", 0
		d.Encryption = &e
	})
	step(h)
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStatePending || st.Pending.Reason != model.SyncUnverifiedNoMAC {
		t.Fatalf("status = %+v", st)
	}
	if _, err := h.s.SyncConfigNow(model.SyncDirPush); err != nil {
		t.Fatal(err)
	}
	if doc := readSync(t, dir); syncfile.VerifyDoc(doc, h.s.sealKey()) != nil {
		t.Fatal("the file was not signed again")
	}
	step(h)
	if st := h.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil {
		t.Fatalf("status = %+v", st)
	}
}

// TestSyncIntegrityNoRewriteWhenUnchanged: the stamp differs on every
// write, so an unchanged configuration must not be written again —
// neither on a step, nor after loading another device's change.
func TestSyncIntegrityNoRewriteWhenUnchanged(t *testing.T) {
	t.Parallel()
	a, b, dir := unlockedPair(t)
	// every write logs one line (and sets LastWrittenAt)
	written := func(h *harness) int {
		n := 0
		for _, e := range h.s.AppLogs() {
			if strings.Contains(e.Payload, "config sync: wrote ") {
				n++
			}
		}
		return n
	}
	text := syncBytes(t, dir)
	aw, bw := written(a), written(b)
	for i := 0; i < 3; i++ {
		markDirty(a)
		step(a)
		markDirty(b)
		step(b)
	}
	if syncBytes(t, dir) != text || written(a) != aw || written(b) != bw {
		t.Fatalf("an unchanged configuration was written again (A %d→%d, B %d→%d)", aw, written(a), bw, written(b))
	}
	// a change from A, loaded by B: B does not write it back
	set := a.s.Settings()
	set.LogLevel = "warning"
	if err := a.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	markDirty(a)
	step(a)
	text = syncBytes(t, dir)
	bw = written(b)
	step(b)
	step(b)
	if b.s.Settings().LogLevel != "warning" {
		t.Fatal("not loaded")
	}
	if syncBytes(t, dir) != text || written(b) != bw {
		t.Fatalf("the loaded change was written back (B %d→%d)", bw, written(b))
	}
	// a restart (canonical text forgotten) does not rewrite either
	b.s.resetSeal()
	b.s.cs.mu.Lock()
	b.s.cs.dirty, b.s.cs.canon = true, nil
	b.s.cs.mu.Unlock()
	step(b)
	if syncBytes(t, dir) != text || written(b) != bw {
		t.Fatal("a restart rewrote the unchanged file")
	}
}

// TestSyncIntegrityLockedDeviceWritesUnsigned: a device without the key
// still writes its changes (sealed values passed through) but cannot
// sign them; the device with the key asks before loading them.
func TestSyncIntegrityLockedDeviceWritesUnsigned(t *testing.T) {
	t.Parallel()
	a, _, dir := sealedDevice(t)
	b, _ := secondDevice(t, dir)
	set := b.s.Settings()
	set.LogLevel = "warning"
	if err := b.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	markDirty(b)
	step(b)
	doc := readSync(t, dir)
	if doc.Encryption == nil || doc.Encryption.MAC != "" || doc.Settings.LogLevel != "warning" {
		t.Fatalf("locked write: %+v", doc.Encryption)
	}
	step(a)
	if st := a.s.ConfigSyncStatus(); st.State != model.SyncStatePending || st.Pending.Reason != model.SyncUnverifiedNoMAC {
		t.Fatalf("A = %+v", st)
	}
	if a.s.Settings().LogLevel == "warning" {
		t.Fatal("loaded without asking")
	}
	mustConfirm(t, a, model.SyncUnverifiedNoMAC)
	if a.s.Settings().LogLevel != "warning" || subURL(a, "cafe0001") != sealLink {
		t.Fatal("confirmed locked write not loaded, or A lost its link")
	}
}

// TestSyncPendingLockedUnlock: a file sealed under a passphrase changed
// on another device waits as locked; entering the new passphrase loads
// it, being signed under it.
func TestSyncPendingLockedUnlock(t *testing.T) {
	t.Parallel()
	a, b, _ := unlockedPair(t)
	if err := a.s.SetSyncPassphrase(sealPass2); err != nil {
		t.Fatal(err)
	}
	set := a.s.Settings()
	set.LogLevel = "error"
	if err := a.s.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	markDirty(a)
	step(a)
	step(b)
	if st := b.s.ConfigSyncStatus(); st.State != model.SyncStatePending || st.Pending.Reason != model.SyncUnverifiedLocked {
		t.Fatalf("B = %+v", st)
	}
	if b.s.Settings().LogLevel == "error" {
		t.Fatal("loaded without the key")
	}
	if err := b.s.UnlockSync(sealPass2); err != nil {
		t.Fatal(err)
	}
	if st := b.s.ConfigSyncStatus(); st.State != model.SyncStateOK || st.Pending != nil || st.Locked || b.s.Settings().LogLevel != "error" {
		t.Fatalf("after unlocking: %+v", st)
	}
}

// TestConfirmSyncFileRollbackKeepsSeq: confirming a replayed old file
// loads it but does not lower the accepted sequence number.
func TestConfirmSyncFileRollbackKeepsSeq(t *testing.T) {
	t.Parallel()
	a, b, dir := unlockedPair(t)
	old := syncFileBytes(t, dir)
	writeSigned(t, a, dir, func(d *syncfile.Doc) { d.Settings.LogLevel = "warning" })
	step(b)
	high := b.s.acceptedSeq(dir)
	if b.s.Settings().LogLevel != "warning" || high == 0 {
		t.Fatalf("newer version not loaded (seq %d)", high)
	}
	writeSyncBytes(t, dir, old)
	step(b)
	mustConfirm(t, b, model.SyncUnverifiedRollback)
	if b.s.Settings().LogLevel == "warning" {
		t.Fatal("the confirmed old version was not loaded")
	}
	if got := b.s.acceptedSeq(dir); got != high {
		t.Fatalf("accepted seq %d after confirming a replay, want %d", got, high)
	}
	// B's next write is newer than anything seen, and A loads it
	if _, err := b.s.SaveCustomRule(model.CustomRule{Type: "DOMAIN", Payload: "after.example", Target: "DIRECT"}); err != nil {
		t.Fatal(err)
	}
	markDirty(b)
	step(b)
	if doc := readSync(t, dir); doc.Encryption.Seq <= high {
		t.Fatalf("B wrote seq %d, not above %d", doc.Encryption.Seq, high)
	}
	step(a)
	if st := a.s.ConfigSyncStatus(); st.State != model.SyncStateOK || len(a.s.CustomRules()) != 1 {
		t.Fatalf("A = %+v", st)
	}
}
