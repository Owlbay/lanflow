package app

import (
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// Two devices share a folder. Whatever happens to them, in whatever order, what
// nobody took away stays: a rule, a subscription, a node, its password, a
// setting. Where one side is to give way, the user of that device was asked.
// So is the user before a device that has seen the file with a passphrase goes on
// without: anyone who can write the folder can take it off.

// randomSide is what a side of the sync has: "rule x", "sub x", "node x" → its
// link or password ("" when it is not known there).
type randomSide map[string]string

func randomLocal(h *harness) randomSide {
	m := randomSide{}
	for _, r := range h.store.CustomRules() {
		m["rule "+r.Payload] = ""
	}
	for _, sub := range h.store.List() {
		if strings.HasPrefix(sub.ID, "feed") {
			m["sub "+sub.ID] = sub.URL
		}
	}
	for _, n := range h.store.ManualNodes() {
		m["node "+n.Name] = n.Password
	}
	return m
}

func randomFile(t *testing.T, dir string) randomSide {
	t.Helper()
	m, doc := randomSide{}, readSync(t, dir)
	for _, r := range doc.CustomRules {
		m["rule "+r.Payload] = ""
	}
	for _, sub := range doc.Subscriptions {
		if strings.HasPrefix(sub.ID, "feed") {
			if m["sub "+sub.ID] = sub.URL; !syncfile.IsSealed(sub.URL) {
				m["sub "+sub.ID] = "" // a reference says no more than none: whoever has the link keeps it
			}
		}
	}
	for _, n := range doc.ManualNodes {
		m["node "+n.Name] = n.Password
	}
	return m
}

const takesFile = "takes the file's"

func randomSetting(set model.Settings) string { return strings.Join(set.Bypass, " ") }

type randomDevice struct {
	name             string
	h                *harness
	ks               *flakySecrets
	readOnly, noKey  bool
	away             string          // why it does not see the file: "not downloaded", "not readable"
	sealed           bool            // it has seen the file with a passphrase, and its user has let in none without since
	gone, noPassword map[string]bool // what the user of this device took away, until someone brings it back
	set              string          // a setting changed here, and not in the file yet
}

type randomSync struct {
	t       *testing.T
	seed    int64
	rng     *rand.Rand
	dir     string
	plain   bool // no passphrase
	devices []*randomDevice
	taken   string          // the file as someone took the passphrase off it, by hash
	gone    map[string]bool // taken away on some device, or given up when asked
	emptied map[string]bool // nodes whose password was
	n       int
	log     []string
}

func (r *randomSync) say(f string, a ...any) { r.log = append(r.log, fmt.Sprintf(f, a...)) }

func (r *randomSync) bad(f string, a ...any) {
	r.t.Helper()
	r.t.Errorf("seed %d: %s\n%s", r.seed, fmt.Sprintf(f, a...), strings.Join(r.log, "\n"))
}

// hide has the file away for d, until show.
func (r *randomSync) hide(d *randomDevice) (show func()) {
	file, ph := syncPath(r.dir), filepath.Join(r.dir, syncfile.PlaceholderName(syncfile.FileName))
	switch d.away {
	case "not downloaded":
		must(r.t, os.Rename(file, ph))
		return func() {
			if _, err := os.Stat(file); err == nil {
				r.bad("%s wrote a file that was not downloaded", d.name)
			}
			must(r.t, os.Rename(ph, file))
		}
	case "not readable":
		must(r.t, os.Chmod(file, 0))
		return func() { must(r.t, os.Chmod(file, 0o600)) }
	}
	return func() {}
}

// run does op on d and looks at what came of it. choice: the user chose a side.
func (r *randomSync) run(d *randomDevice, what string, choice bool, op func()) {
	t := r.t
	t.Helper()
	if t.Failed() {
		return
	}
	here, file := randomLocal(d.h), randomFile(t, r.dir)
	had := readSync(t, r.dir)
	sealed := had.Encryption != nil
	show := r.hide(d)
	if d.readOnly {
		must(t, os.Chmod(r.dir, 0o500))
	}
	op()
	waitEmitterIdle(t, d.h.s.em)
	must(t, os.Chmod(r.dir, 0o700))
	show()
	here2, file2 := randomLocal(d.h), randomFile(t, r.dir)
	st := d.h.s.ConfigSyncStatus()
	r.say("%s %s: %s pending=%v locked=%v readonly=%v nokey=%v %s %.80q here=%v file=%v", d.name, what, st.State, st.Pending != nil, st.Locked, d.readOnly, d.noKey, d.away, st.Error,
		slices.Sorted(maps.Keys(here2)), slices.Sorted(maps.Keys(file2)))
	switch letIn := choice || what == "syncs"; {
	case sealed && readSync(t, r.dir).Encryption == nil:
		r.bad("%s took the passphrase off the file", d.name)
	case !letIn && d.sealed && d.h.s.knownHash(syncPath(r.dir)) == r.taken && r.taken != "":
		r.bad("%s goes on without the passphrase", d.name)
	case letIn && d.away == "" && !sealed:
		d.sealed = readSync(t, r.dir).Encryption != nil
	case what == "step" && d.away == "" && sealed && d.h.s.syncActive() && !d.h.s.syncSettings().Manual:
		d.sealed = true
	}
	set, fileSet := randomSetting(d.h.s.Settings()), randomSetting(readSync(t, r.dir).Settings)
	if choice {
		takes := what == takesFile
		for x := range here {
			if _, ok := here2[x]; !ok {
				r.gone[x] = true
			}
		}
		for x := range file {
			if _, ok := file2[x]; !ok {
				r.gone[x] = true
			}
		}
		for x := range file2 {
			if _, ok := file[x]; !ok {
				for _, o := range r.devices {
					delete(o.gone, x) // brought back
				}
			}
			delete(d.gone, x)
			switch {
			case file[x] == "" && file2[x] != "":
				for _, o := range r.devices {
					delete(o.noPassword, x)
				}
			case takes:
				if file[x] != "" { // it comes with the passphrase, if not now
					delete(d.noPassword, x)
				}
			case d.noPassword[x] && file2[x] != "" && st.State == model.SyncStateOK:
				r.bad("%s kept its own, and the password of %s is in the file", d.name, x)
			}
			if here[x] != "" && here2[x] == "" || file[x] != "" && file2[x] == "" {
				r.emptied[x] = true
			}
		}
		d.set = ""
		return
	}
	for x, was := range here {
		now, ok := here2[x]
		switch {
		case !ok && !r.gone[x]:
			r.bad("%s lost %s here", d.name, x)
		case ok && was != "" && now == "" && !r.emptied[x]:
			r.bad("%s lost the password or link of %s here", d.name, x)
		}
	}
	for x, was := range file {
		now, ok := file2[x]
		switch {
		case !ok && !r.gone[x]:
			r.bad("%s wrote over %s in the file", d.name, x)
		case ok && was != "" && now == "" && !r.emptied[x]:
			r.bad("%s wrote over the password or link of %s", d.name, x)
		}
	}
	for x, now := range here2 {
		if d.gone[x] {
			r.bad("%s came back unasked", x)
		}
		if d.noPassword[x] && now != "" {
			r.bad("the password of %s came back unasked", x)
		}
	}
	if old := randomSetting(had.Settings); fileSet != old && fileSet != d.set {
		r.bad("%s changed the setting in the file from %s to %s, which its user did not", d.name, old, fileSet)
	}
	if d.set != "" && set != d.set {
		r.bad("%s lost its setting %s", d.name, d.set)
	}
	if fileSet == d.set {
		d.set = ""
	}
}

func (r *randomSync) step(d *randomDevice) {
	r.t.Helper()
	r.run(d, "step", false, func() { step(d.h) })
}

// edit is a change by the user: the background has looked at the folder in the
// second before, and does in the one after.
func (r *randomSync) edit(d *randomDevice) {
	r.t.Helper()
	r.step(d)
	if r.t.Failed() {
		return
	}
	r.n++
	id, has := strconv.Itoa(r.n), randomLocal(d.h)
	pick := func(kind string) string {
		var of []string
		for x := range has {
			if strings.HasPrefix(x, kind) {
				of = append(of, x)
			}
		}
		if len(of) == 0 {
			return ""
		}
		slices.Sort(of)
		return of[r.rng.Intn(len(of))]
	}
	save := func(name string, change func(n *model.ManualNode)) {
		for _, n := range d.h.s.ManualNodes() {
			if n.Name == name {
				change(&n)
				must(r.t, second(d.h.s.SaveManualNode(n)))
			}
		}
	}
	what, do := "", func() {}
	switch x := pick(""); r.rng.Intn(8) {
	case 0:
		what, do = "adds a rule", func() {
			must(r.t, second(d.h.store.SetCustomRules(append(d.h.store.CustomRules(), model.CustomRule{Type: "DOMAIN", Payload: "r" + id + ".example", Target: "DIRECT"}))))
		}
	case 1:
		what, do = "adds a subscription", func() {
			must(r.t, second(d.h.store.Put(model.Subscription{ID: fmt.Sprintf("feed%04d", r.n), Name: fmt.Sprintf("feed%04d", r.n), Source: urlSubscriptionK, URL: "https://x.example/" + id})))
		}
	case 2, 3:
		what, do = "adds a node", func() {
			typ := []string{model.ProxyTypeSOCKS5, model.ProxyTypeTrojan}[r.rng.Intn(2)]
			must(r.t, second(d.h.s.SaveManualNode(model.ManualNode{Name: "n" + id, Type: typ, Server: "n.example.com", Port: 1080, Password: "pw" + id})))
		}
	case 4:
		if x == "" {
			return
		}
		d.gone[x], r.gone[x], r.emptied[x] = true, true, true
		what, do = "deletes "+x, func() {
			kind, key, _ := strings.Cut(x, " ")
			switch kind {
			case "rule":
				must(r.t, second(d.h.store.SetCustomRules(slices.DeleteFunc(d.h.store.CustomRules(), func(c model.CustomRule) bool { return c.Payload == key }))))
			case "sub":
				must(r.t, d.h.store.Delete(key))
			default:
				for _, n := range d.h.s.ManualNodes() {
					if n.Name == key {
						must(r.t, d.h.s.DeleteManualNode(n.ID))
					}
				}
			}
		}
	case 5:
		x = pick("node ")
		if x == "" || has[x] == "" {
			return
		}
		_, name, _ := strings.Cut(x, " ")
		if i := slices.IndexFunc(d.h.s.ManualNodes(), func(n model.ManualNode) bool { return n.Name == name }); d.h.s.ManualNodes()[i].Type != model.ProxyTypeSOCKS5 {
			return
		}
		d.noPassword[x], r.emptied[x] = true, true
		what, do = "empties the password of "+x, func() { save(name, func(n *model.ManualNode) { n.Password = "" }) }
	default:
		r.set(d, "s"+id+".example")
		return
	}
	r.does(d, what, do)
}

func (r *randomSync) does(d *randomDevice, what string, do func()) {
	r.t.Helper()
	r.run(d, what, false, func() {
		do()
		d.h.s.refreshStore(TopicSubs)
		d.h.s.markSyncDirty()
	})
	r.step(d)
}

func (r *randomSync) set(d *randomDevice, to string) {
	r.t.Helper()
	d.set = to
	r.does(d, "sets "+to, func() {
		set := d.h.s.Settings()
		set.Bypass = strings.Fields(to)
		must(r.t, d.h.s.SaveSettings(set))
	})
}

func (r *randomSync) syncs(d *randomDevice) {
	r.t.Helper()
	r.run(d, "syncs", false, func() { _ = second(d.h.s.SyncConfigNow(model.SyncDirBoth)) })
}

// changesBack: what d changed, the other device has, and its user changes it back.
func (r *randomSync) changesBack(d *randomDevice) {
	r.t.Helper()
	other := r.devices[0]
	if other == d {
		other = r.devices[1]
	}
	r.step(d)
	was := randomSetting(readSync(r.t, r.dir).Settings)
	if r.rng.Intn(4) == 0 {
		r.restart(d)
	}
	r.n++
	r.set(d, fmt.Sprintf("s%d.example", r.n))
	if r.syncs(other); randomSetting(other.h.s.Settings()) != randomSetting(d.h.s.Settings()) {
		return // it did not get there
	}
	r.set(other, was)
	if r.rng.Intn(2) == 0 {
		r.syncs(d)
	}
	r.step(d)
}

// answer has the user of d choose a side when asked to, or the file's.
func (r *randomSync) answer(d *randomDevice, file bool) {
	r.t.Helper()
	if d.h.s.ConfigSyncStatus().Pending != nil && r.plain && r.rng.Intn(3) > 0 {
		r.syncs(d) // the background loads nothing without a passphrase
	}
	p := d.h.s.ConfigSyncStatus().Pending
	switch {
	case p == nil:
	case !file && r.rng.Intn(2) == 0:
		r.run(d, "keeps its own", true, func() { _ = second(d.h.s.SyncConfigNow(model.SyncDirPush)) })
	default:
		r.run(d, takesFile, true, func() { _ = second(d.h.s.ConfirmSyncFile(p.Hash)) })
	}
}

// takeOff is someone taking the passphrase off the file.
func (r *randomSync) takeOff() {
	r.t.Helper()
	if d := readSync(r.t, r.dir); d.Encryption != nil {
		unseal(r.t, r.dir)
		r.taken = syncfile.Hash([]byte(syncBytes(r.t, r.dir)))
		r.say("the passphrase is taken off the file")
	}
}

func (r *randomSync) setKey(d *randomDevice, no bool) {
	d.noKey = no
	d.ks.mu.Lock()
	delete(d.ks.gets, syncKeySecret)
	if no {
		d.ks.gets[syncKeySecret] = 1 << 30
	}
	d.ks.mu.Unlock()
	if !no {
		d.h.s.retrySecrets()
	}
}

func (r *randomSync) restart(d *randomDevice) {
	r.t.Helper()
	r.run(d, "restarts", false, func() { reopenAs(r.t, d.h) })
	r.step(d)
}

func (r *randomSync) unlock(d *randomDevice) {
	r.t.Helper()
	if d.h.s.ConfigSyncStatus().Locked && !d.noKey {
		r.run(d, "enters the passphrase", false, func() { _ = d.h.s.UnlockSync(sealPass) })
	}
}

// pick has d sync with the folder, from off or once more, and its user choose a
// side when asked to.
func (r *randomSync) pick(d *randomDevice, always bool) {
	r.t.Helper()
	var err error
	r.run(d, "picks the folder", false, func() { err = d.h.s.SetConfigSync(model.SyncFolder, r.dir, "") })
	if !errors.Is(err, ErrConfigSyncChoice) || !always && r.rng.Intn(4) == 0 {
		return
	}
	what, choice := takesFile, model.SyncUseFile
	if r.rng.Intn(2) == 0 {
		what, choice = "keeps its own, turning it on", model.SyncUseLocal
	}
	r.run(d, what, true, func() { err = d.h.s.SetConfigSync(model.SyncFolder, r.dir, choice) })
	r.say("  %v", err)
}

// apart has d go without the file for a while, as both devices are used, and
// then not any more.
func (r *randomSync) apart(d *randomDevice) {
	r.t.Helper()
	off := func() {
		r.run(d, "turns it off", false, func() { must(r.t, d.h.s.SetConfigSync(model.SyncOff, "", "")) })
	}
	auto := func(auto bool) {
		r.run(d, fmt.Sprintf("automatic %v", auto), false, func() { must(r.t, d.h.s.SetConfigSyncAuto(auto)) })
	}
	back := func() { d.away = "" }
	switch r.rng.Intn(5) {
	case 0, 1:
		d.away = "not downloaded"
	case 2:
		d.away = "not readable"
	case 3:
		off()
		back = func() { r.pick(d, false) }
	default:
		auto(false)
		r.pick(d, true)
		back = func() { auto(true) }
	}
	for range 2 + r.rng.Intn(3) {
		r.edit(r.devices[r.rng.Intn(2)])
	}
	if r.rng.Intn(4) == 0 {
		r.restart(d)
	}
	back()
	r.step(d)
}

func (r *randomSync) act(d *randomDevice) {
	r.t.Helper()
	switch x := r.rng.Intn(128); {
	case x >= 124:
		r.changesBack(d)
	case x >= 121:
		r.takeOff()
	case x >= 117:
		d.away = []string{"", "not downloaded", "not readable"}[r.rng.Intn(3)]
	case x >= 114 || x >= 112 && !d.h.s.syncActive():
		r.pick(d, false)
	case x >= 112:
		r.run(d, "turns it off", false, func() { must(r.t, d.h.s.SetConfigSync(model.SyncOff, "", "")) })
	case x >= 100:
		r.apart(d)
	case x < 28:
		r.edit(d)
	case x < 44:
		if r.rng.Intn(3) == 0 {
			writeNow(d.h)
		}
		r.step(d)
	case x < 50:
		d.readOnly = !d.readOnly
	case x < 54:
		r.setKey(d, !d.noKey)
	case x < 65:
		r.restart(d)
	case x < 73:
		r.answer(d, false)
	case x < 78:
		r.syncs(d)
	case x < 82:
		r.run(d, "automatic or by hand", false, func() { must(r.t, d.h.s.SetConfigSyncAuto(d.h.s.syncSettings().Manual)) })
	case d.h.s.ConfigSyncStatus().Locked:
		r.unlock(d)
	case d.h.s.sealOn():
		r.run(d, "forgets the passphrase", false, func() { must(r.t, d.h.s.ForgetSyncPassphrase()) })
	}
}

func randomRun(t *testing.T, plain bool, seed int64, acts int) {
	var a, b *harness
	var dir string
	if plain {
		a, _, dir = syncHarness(t)
		must(t, a.s.SetConfigSync(model.SyncFolder, dir, ""))
		addNode(t, a, "n0", model.ProxyTypeSOCKS5)
		b, _ = secondDevice(t, dir)
	} else {
		a, _, dir = sealedDevice(t)
		addNode(t, a, "n0", model.ProxyTypeSOCKS5)
		b = otherDevice(t, a, dir)
	}
	stepsOf(t, b, 1)
	stepsOf(t, a, 1)
	r := &randomSync{t: t, plain: plain, seed: seed, rng: rand.New(rand.NewSource(seed)), dir: dir, gone: map[string]bool{}, emptied: map[string]bool{}}
	for i, h := range []*harness{a, b} {
		d := &randomDevice{name: []string{"A", "B"}[i], h: h, sealed: !plain, gone: map[string]bool{}, noPassword: map[string]bool{}}
		d.ks = &flakySecrets{fakeSecrets: h.s.cs.secrets.(*fakeSecrets), gets: map[string]int{}, sets: map[string]int{}}
		h.s.cs.secrets = d.ks
		r.devices = append(r.devices, d)
	}
	for range acts {
		if r.act(r.devices[r.rng.Intn(2)]); t.Failed() {
			return
		}
	}
	r.say("nothing is in the way any more")
	for _, d := range r.devices {
		d.readOnly, d.away = false, ""
		r.setKey(d, false)
		if !d.h.s.syncActive() {
			r.pick(d, true)
		}
		must(t, d.h.s.SetConfigSyncAuto(true))
	}
	for i := range 8 {
		for _, d := range r.devices {
			writeNow(d.h)
			r.step(d)
			r.unlock(d)
			if i < 5 {
				r.answer(d, i == 4) // they come to agree
			}
			if t.Failed() {
				return
			}
		}
	}
	x, y, file := randomLocal(a), randomLocal(b), randomFile(t, dir)
	// Of a file that was overwritten, this side does not take what it lacks: it
	// says so, and the file goes on having it.
	for i, d := range r.devices {
		m, other := x, y
		if i == 1 {
			m, other = y, x
		}
		for _, name := range d.h.s.ConfigSyncStatus().MissingNodeSecrets {
			if k := "node " + name; m[k] == "" {
				m[k] = other[k]
			}
		}
		for _, sub := range d.h.s.Subscriptions() {
			if k := "sub " + sub.ID; sub.NeedsURL && m[k] == "" {
				m[k] = other[k]
			}
		}
	}
	if !maps.Equal(x, y) || len(x) != len(file) ||
		randomSetting(a.s.Settings()) != randomSetting(b.s.Settings()) || randomSetting(a.s.Settings()) != randomSetting(readSync(t, dir).Settings) {
		r.bad("not one: A %v, B %v, file %v", x, y, file)
	}
	if readSync(t, dir).Encryption == nil {
		if a.s.sealOn() || b.s.sealOn() {
			r.bad("the file has no passphrase, a device has")
		}
		return // nor links and passwords
	}
	for k, v := range x {
		if sealed := syncfile.IsSealed(file[k]); v != "" && !sealed || v == "" && !strings.HasPrefix(k, "rule") && (sealed || !r.emptied[k]) {
			r.bad("%s is %q here and %q in the file", k, v, file[k])
		}
	}
}

// More of them: LANFLOW_SYNC_SEEDS=from-to.
func TestTwoDevicesLoseNothing(t *testing.T) {
	readOnly(t, t.TempDir()) // skips where that is not possible
	// They fail where missing credentials, a waiting version, an empty list, a
	// file that was away or has lost its passphrase, or a folder picked by hand
	// are not looked after.
	seeds := map[string][]int64{"passphrase": {1, 2, 13, 38, 42, 44, 47, 48}, "none": {4, 15, 26, 29}}
	if from, to, ok := strings.Cut(os.Getenv("LANFLOW_SYNC_SEEDS"), "-"); ok {
		x, _ := strconv.ParseInt(from, 10, 64)
		y, _ := strconv.ParseInt(to, 10, 64)
		var all []int64
		for ; x <= y; x++ {
			all = append(all, x)
		}
		seeds = map[string][]int64{"passphrase": all, "none": all}
	}
	for kind, seeds := range seeds {
		for _, seed := range seeds {
			t.Run(fmt.Sprintf("%s/%d", kind, seed), func(t *testing.T) {
				t.Parallel()
				randomRun(t, kind == "none", seed, 40)
			})
		}
	}
}
