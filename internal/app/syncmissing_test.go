package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// A password this machine lacks is not one the user has emptied (missingnodes.go).

// addNode adds a node with a password to h, and writes it.
func addNode(t *testing.T, h *harness, name, typ string) model.ManualNode {
	t.Helper()
	n := model.ManualNode{Name: name, Type: typ, Server: "n.example.com", Port: 1080, Password: "node-pw"}
	if typ == model.ProxyTypeSOCKS5 {
		n.Username = "u"
	}
	n, err := h.s.SaveManualNode(n)
	must(t, err)
	markDirty(h)
	step(h)
	return n
}

// passwordOf is the password of h's node, "<none>" without the node.
func passwordOf(h *harness, name string) string {
	for _, n := range h.s.ManualNodes() {
		if n.Name == name {
			return n.Password
		}
	}
	return "<none>"
}

// emptyPassword is the user emptying it.
func emptyPassword(t *testing.T, h *harness, name string) {
	t.Helper()
	for _, n := range h.s.ManualNodes() {
		if n.Name == name {
			n.Password = ""
			must(t, second(h.s.SaveManualNode(n)))
			waitEmitterIdle(t, h.s.em)
			return
		}
	}
	t.Fatalf("no node %s", name)
}

// takes has h look at the file, and its user load what is not verified: a device
// without the passphrase signs nothing.
func takes(t *testing.T, h *harness, dir string) {
	t.Helper()
	stepsOf(t, h, 1)
	if h.s.askedAbout(syncPath(dir)) {
		t.Fatal("asked which side to keep")
	}
	if p := h.s.ConfigSyncStatus().Pending; p != nil {
		must(t, second(h.s.ConfirmSyncFile(p.Hash)))
	}
	stepsOf(t, h, 1)
}

func lacks(t *testing.T, h *harness, when string, want ...string) {
	t.Helper()
	if got := h.s.ConfigSyncStatus().MissingNodeSecrets; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: lacks %q, want %q", when, got, want)
	}
}

// olderState makes h's sync-state.json one of a version that did not keep what
// is missing.
func olderState(t *testing.T, h *harness) {
	t.Helper()
	h.s.Shutdown()
	data, err := os.ReadFile(h.s.syncStatePath())
	must(t, err)
	var m map[string]json.RawMessage
	must(t, json.Unmarshal(data, &m))
	delete(m, "missing")
	delete(m, "missingAll")
	data, err = json.Marshal(m)
	must(t, err)
	must(t, os.WriteFile(h.s.syncStatePath(), data, 0o600))
	reopenAs(t, h)
}

// The passphrase entered late, over what was changed and a restart: the password
// comes, and no device loses it.
func TestLockedPasswordStays(t *testing.T) {
	for _, typ := range []string{model.ProxyTypeSOCKS5, model.ProxyTypeTrojan} {
		for i := range 16 {
			manual, restart, edit, older := i&1 != 0, i&2 != 0, i&4 != 0, i&8 != 0
			if older && !restart {
				continue
			}
			t.Run(fmt.Sprintf("%s, by hand %v, restarted %v, changed %v, older %v", typ, manual, restart, edit, older), func(t *testing.T) {
				t.Parallel()
				a, _, dir := sealedDevice(t)
				addNode(t, a, "N", typ)
				b, _ := secondDevice(t, dir)
				step(b)
				must(t, b.s.SetConfigSyncAuto(!manual))
				if edit && manual {
					setLevel(t, b, "debug") // never uploaded
				}
				switch {
				case older:
					olderState(t, b)
				case restart:
					reopenAs(t, b)
				}
				stepsOf(t, b, 1)
				if edit {
					setLevel(t, b, "debug")
				}
				stepsOf(t, b, 1) // written without the passphrase, in automatic mode
				if !older || !manual {
					lacks(t, b, "locked", "N")
				}
				if syncfile.IsSealed(readSync(t, dir).ManualNodes[0].Password) != true {
					t.Errorf("the file has %q", readSync(t, dir).ManualNodes[0].Password)
				}
				must(t, b.s.UnlockSync(sealPass))
				if got := passwordOf(b, "N"); got != "node-pw" {
					t.Errorf("unlocked, B has %q", got)
				}
				lacks(t, b, "unlocked")
				if manual {
					must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				}
				stepsOf(t, b, 2)
				takes(t, a, dir)
				if got := passwordOf(a, "N"); got != "node-pw" || b.s.askedAbout(syncPath(dir)) {
					t.Errorf("A has %q, asked %v", got, b.s.askedAbout(syncPath(dir)))
				}
				if want := b.s.Settings().LogLevel; edit && want != "debug" || a.s.Settings().LogLevel != want {
					t.Errorf("B has %q, A %q", want, a.s.Settings().LogLevel)
				}
			})
		}
	}
}

// Another version came while this device was locked, and the user keeps what is
// here: that has the password by then, also after a restart.
func TestLockedPasswordStaysWhenThisSideIsKept(t *testing.T) {
	for _, restart := range []bool{false, true} {
		for _, unlock := range []bool{false, true} {
			t.Run(fmt.Sprintf("restarted %v, unlocked %v", restart, unlock), func(t *testing.T) {
				a, _, dir := sealedDevice(t)
				addNode(t, a, "S5", model.ProxyTypeSOCKS5)
				b, _ := secondDevice(t, dir)
				step(b)
				setLevel(t, a, "warning")
				step(a)
				stepsOf(t, b, 1)
				if p := b.s.ConfigSyncStatus().Pending; p == nil || p.Reason != model.SyncUnverifiedLocked {
					t.Fatalf("not held: %+v", p)
				}
				setLevel(t, b, "debug")
				if restart {
					reopenAs(t, b)
				}
				stepsOf(t, b, 1)
				if unlock {
					must(t, b.s.UnlockSync(sealPass))
				}
				if !b.s.askedAbout(syncPath(dir)) && (unlock || restart) {
					t.Error("not asked")
				}
				must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
				stepsOf(t, b, 1)
				if !unlock {
					must(t, b.s.UnlockSync(sealPass))
					setLevel(t, b, "error") // the file of a locked device is not signed
				}
				stepsOf(t, b, 1)
				takes(t, a, dir)
				if x, y := passwordOf(a, "S5"), passwordOf(b, "S5"); x != "node-pw" || y != "node-pw" {
					t.Errorf("A has %q, B %q", x, y)
				}
				if got := a.s.Settings().LogLevel; got != b.s.Settings().LogLevel {
					t.Errorf("A has the level %q", got)
				}
			})
		}
	}
}

// Without a passphrase: the reference this device cannot resolve stays in the
// file, and the status goes on naming the node.
func TestReferenceStays(t *testing.T) {
	for _, typ := range []string{model.ProxyTypeSOCKS5, model.ProxyTypeTrojan} {
		for _, older := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, older %v", typ, older), func(t *testing.T) {
				a, _, dir := syncHarness(t)
				must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
				n := addNode(t, a, "N", typ)
				ref := syncfile.ManualNodeSecretRef(n.ID, "password")
				b, _ := secondDevice(t, dir)
				stepsOf(t, b, 2)
				lacks(t, b, "loaded", "N")
				file := syncBytes(t, dir)
				if older {
					olderState(t, b)
				} else {
					reopenAs(t, b)
					lacks(t, b, "restarted", "N")
				}
				stepsOf(t, b, 2)
				lacks(t, b, "a step later", "N")
				if syncBytes(t, dir) != file {
					t.Error("written with nothing changed")
				}
				setLevel(t, b, "debug")
				stepsOf(t, b, 2)
				if got := readSync(t, dir).ManualNodes[0].Password; got != ref || fileLevel(t, dir) != "debug" {
					t.Errorf("the file has %q, level %q", got, fileLevel(t, dir))
				}
				stepsOf(t, a, 1)
				must(t, second(a.s.ConfirmSyncFile(a.s.ConfigSyncStatus().Pending.Hash)))
				if got := passwordOf(a, "N"); got != "node-pw" {
					t.Errorf("A has %q", got)
				}
				if state, _ := os.ReadFile(b.s.syncStatePath()); strings.Contains(string(state), "node-pw") {
					t.Error("the password is in the state")
				}
			})
		}
	}
}

// Turned off and on again, this side chosen: what it lacks stays in the file.
func TestReferenceStaysWhenTurnedOnAgain(t *testing.T) {
	for _, sealed := range []bool{false, true} {
		a, _, dir := syncHarness(t)
		must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
		if sealed {
			must(t, a.s.SetSyncPassphrase(sealPass))
		}
		addNode(t, a, "S5", model.ProxyTypeSOCKS5)
		b, _ := secondDevice(t, dir)
		stepsOf(t, b, 1)
		was := readSync(t, dir).ManualNodes[0].Password
		must(t, b.s.SetConfigSync(model.SyncOff, "", ""))
		setLevel(t, b, "debug")
		must(t, b.s.SetConfigSync(model.SyncFolder, dir, model.SyncUseLocal))
		stepsOf(t, b, 1)
		if got := readSync(t, dir).ManualNodes[0].Password; got != was || fileLevel(t, dir) != "debug" {
			t.Errorf("sealed %v: the file has %q, level %q", sealed, got, fileLevel(t, dir))
		}
	}
}

// Emptied by the user, a password is gone from the file, and the old one does
// not come back with the passphrase unless the user says so.
func TestEmptiedPasswordStaysEmpty(t *testing.T) {
	for _, c := range []struct {
		name                          string
		manual, restart, had, another bool // had: B had the password; another: A has changed the passphrase
	}{
		{name: "automatic", had: true},
		{name: "automatic, restarted", had: true, restart: true},
		{name: "by hand", had: true, manual: true},
		{name: "by hand, restarted", had: true, manual: true, restart: true},
		{name: "filled in and emptied"},
		{name: "filled in and emptied, by hand", manual: true},
		{name: "filled in and emptied, by hand, restarted", manual: true, restart: true},
		{name: "another passphrase", had: true, another: true},
		{name: "another passphrase, restarted", had: true, another: true, restart: true},
		{name: "another passphrase, by hand", had: true, another: true, manual: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, _, dir := sealedDevice(t)
			addNode(t, a, "S5", model.ProxyTypeSOCKS5)
			b, _ := secondDevice(t, dir)
			pass := sealPass
			if c.had {
				must(t, b.s.UnlockSync(sealPass))
				stepsOf(t, b, 1)
				if c.another {
					pass = "another passphrase"
					must(t, a.s.SetSyncPassphrase(pass))
					stepsOf(t, a, 1)
				} else {
					must(t, b.s.ForgetSyncPassphrase())
				}
			}
			stepsOf(t, b, 1)
			must(t, b.s.SetConfigSyncAuto(!c.manual))
			if !c.had {
				n := b.s.ManualNodes()[0]
				n.Password = "typed"
				must(t, second(b.s.SaveManualNode(n)))
			}
			emptyPassword(t, b, "S5")
			lacks(t, b, "emptied")
			if c.restart {
				reopenAs(t, b)
			}
			markDirty(b)
			stepsOf(t, b, 2)
			must(t, b.s.UnlockSync(pass))
			stepsOf(t, b, 2)
			if got := passwordOf(b, "S5"); got != "" {
				t.Errorf("back unasked: %q", got)
			}
			if c.another && !b.s.askedAbout(syncPath(dir)) {
				t.Error("not asked")
			}
			must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
			if got := readSync(t, dir).ManualNodes[0].Password; got != "" {
				t.Errorf("the file has %q", got)
			}
			takes(t, a, dir)
			if got := passwordOf(a, "S5"); got != "" {
				t.Errorf("A has %q", got)
			}
		})
	}
}

// Emptied before the first file is read by the version that keeps the list: that
// is no missing one.
func TestEmptiedInAnOlderState(t *testing.T) {
	a, _, dir := sealedDevice(t)
	addNode(t, a, "S5", model.ProxyTypeSOCKS5)
	b := otherDevice(t, a, dir)
	must(t, b.s.SetConfigSyncAuto(false))
	olderState(t, b)
	emptyPassword(t, b, "S5")
	reopenAs(t, b)
	must(t, second(b.s.SyncConfigNow(model.SyncDirPush)))
	lacks(t, b, "uploaded")
	if got := readSync(t, dir).ManualNodes[0].Password; got != "" {
		t.Errorf("the file has %q", got)
	}
}

// What another device adds to or takes from a node counts though nothing that
// can be compared here changes by it.
func TestMissingFollowsTheFile(t *testing.T) {
	a, _, dir := syncHarness(t)
	must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
	n := addNode(t, a, "S5", model.ProxyTypeSOCKS5)
	b, _ := secondDevice(t, dir)
	stepsOf(t, b, 1)
	take := func() {
		t.Helper()
		markDirty(a)
		stepsOf(t, a, 1)
		must(t, second(b.s.SyncConfigNow(model.SyncDirPull)))
		stepsOf(t, b, 1)
	}
	emptyPassword(t, a, "S5")
	take()
	lacks(t, b, "emptied there")
	n.Password = "new"
	must(t, second(a.s.SaveManualNode(n)))
	take()
	lacks(t, b, "entered there", "S5")
	setLevel(t, b, "debug")
	stepsOf(t, b, 1)
	if got := readSync(t, dir).ManualNodes[0].Password; got != syncfile.ManualNodeSecretRef(n.ID, "password") {
		t.Errorf("the file has %q", got)
	}
}

// A node that is renamed still lacks its password; one that is filled in or
// deleted no longer does.
func TestMissingFollowsTheNode(t *testing.T) {
	a, _, dir := sealedDevice(t)
	addNode(t, a, "S5", model.ProxyTypeSOCKS5)
	addNode(t, a, "S6", model.ProxyTypeSOCKS5)
	b, _ := secondDevice(t, dir)
	stepsOf(t, b, 1)
	n := b.s.ManualNodes()[0]
	n.Name = "renamed"
	must(t, second(b.s.SaveManualNode(n)))
	markDirty(b)
	stepsOf(t, b, 1)
	lacks(t, b, "renamed", "renamed", "S6")
	if e := readSync(t, dir).ManualNodes[0]; e.Name != "renamed" || !syncfile.IsSealed(e.Password) {
		t.Errorf("the file has %+v", e)
	}
	n.Password = "typed"
	must(t, second(b.s.SaveManualNode(n)))
	lacks(t, b, "filled in", "S6")
	must(t, b.s.DeleteManualNode(b.s.ManualNodes()[1].ID))
	lacks(t, b, "deleted")
	if m := b.s.missingNodeRefs(); len(m) != 0 {
		t.Errorf("still kept: %v", m)
	}
}

// Another protocol, or another way to log in, has no use for what was missing.
func TestMissingOfWhatIsNotUsed(t *testing.T) {
	a, _, dir := sealedDevice(t)
	must(t, second(a.s.SaveManualNode(model.ManualNode{Name: "T", Type: model.ProxyTypeTUIC, Server: "n.example.com", Port: 443, Token: "tok"})))
	markDirty(a)
	step(a)
	b, _ := secondDevice(t, dir)
	stepsOf(t, b, 1)
	lacks(t, b, "loaded", "T")
	n := b.s.ManualNodes()[0]
	n.UUID, n.Password = "2d1e1c0e-5e7c-4a53-9a2b-6f5b1f3f0a11", "pw"
	must(t, second(b.s.SaveManualNode(n)))
	lacks(t, b, "logs in otherwise")
	markDirty(b)
	stepsOf(t, b, 1)
	if got := readSync(t, dir).ManualNodes[0].Token; got != "" {
		t.Errorf("the file has the token %q", got)
	}
}
