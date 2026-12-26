package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The data bundle (specs/data-bundle-sync): what lanflow.yaml does not
// carry — local file subscriptions, aggregate subscriptions, aggregate
// templates and, optionally, link subscriptions' downloaded content — as
// one encrypted file per item in the sync folder's data/:
//
//	data/manifest.json        written last: the commit point
//	data/items/<kind>-<id>.lfd
//
// Nothing is written without the user's confirmation: DataBundlePlan
// compares this machine's items, the folder's and the base (the MACs of
// the last sync here, <DataDir>/data-sync-state.json) and keeps the plan
// with a fingerprint of both sides for dataPlanTTL. DataBundleApply
// collects both sides again and refuses with ErrDataPlanStale when they
// changed; otherwise it backs up what it replaces into
// <DataDir>/sync-backups/<time>/, applies the local side (rolled back on
// failure), writes the item files, the manifest (the next generation:
// past the folder's and the one synced here; signed), checks
// the files back and records the new base.
//
// Lock order: dbs.runMu → opMu → (the rest, see configsync.go); dbs.mu
// and dbs.waitMu are leaves.

const (
	dataDirName      = "data"
	dataItemsDir     = "items"
	dataManifestName = "manifest.json"
	dataItemExt      = ".lfd"
	dataStateFile    = "data-sync-state.json"
	dataPlanTTL      = 10 * time.Minute
)

// Errors of the data bundle. syncfile.ErrDataKeyMismatch (the passphrase
// was changed elsewhere) and syncfile.ErrDataForeign (a newer version
// wrote the bundle) come from the format.
var (
	ErrDataNeedsPassphrase = i18n.Error("数据包需要同步口令：请先在本机设置或输入同步口令。")
	ErrDataPlanStale       = i18n.Error("计划生成后本机或同步文件夹中的数据有变化，或计划已过期。请重新检查后再确认。")
	ErrDataIncomplete      = i18n.Error("同步文件夹中的数据包还没有下载完整，请稍后再试。")
)

// dataBundleState is the in-memory state of the data bundle.
type dataBundleState struct {
	runMu sync.Mutex // one plan or apply at a time
	mu    sync.Mutex // plans (a leaf)
	plans map[string]*dataPlanRec

	// unloaded: what a bundle brought is stored, and the core goes on without
	// it, until it takes what is stored (tookConfig).
	unloaded atomic.Bool

	// failLocal (tests) is called before each local change of an apply;
	// an error fails the apply there.
	failLocal func(kind, id string) error

	// Link subscriptions that arrived through lanflow.yaml and wait for
	// their content from the bundle instead of being downloaded
	// (specs/sync-use-saved-content §2, "waiting for content" below).
	// waitMu is a leaf.
	waitMu   sync.Mutex
	waits    map[string]time.Time // subscription ID → when its clock started (zero = locked: not started)
	waitLoop bool                 // contentWaitLoop runs
}

// dataPlanRec is a plan waiting for its apply.
type dataPlanRec struct {
	id      string
	created time.Time
	target  string
	fp      string // fingerprint of both sides when planned
	items   []syncfile.DataPlanItem

	// data bundle sync
	dir            string
	includeContent bool

	// unverified is the folder manifest's model.SyncUnverified* reason
	// when planned ("" = verified): the plan is not applied automatically.
	unverified string

	// .lanflow import
	pack   bool
	yaml   []byte
	macKey []byte            // the key of this plan's comparison
	remote map[string][]byte // the pack's items by key
}

// dataSyncState is data-sync-state.json: the base of the comparison.
type dataSyncState struct {
	Generation int               `json:"generation"`
	Items      map[string]string `json:"items"` // "<kind>/<id>" → MAC at the last sync
}

// bundleStore is the part of *profile.Store the data bundle uses.
type bundleStore interface {
	BundleItems(includeContent bool) ([]profile.BundleItem, error)
	ApplyBundleItem(it profile.BundleItem, newID string) error
	DeleteBundleItem(kind, id string) error
	SetSubscriptionUpdatedAt(id string, t time.Time) error
}

func (s *Service) bundleStore() (bundleStore, error) {
	bs, ok := s.d.store.(bundleStore)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	return bs, nil
}

// remoteItem is one readable item of the sync folder.
type remoteItem struct {
	entry syncfile.DataEntry
	file  []byte // the .lfd file
	plain []byte
}

// dataSnap is both sides of a data bundle comparison, and the base.
type dataSnap struct {
	dir            string
	key            []byte // the data key, or a plan's MAC key for a pack
	includeContent bool

	manifest    syncfile.DataManifest
	hasManifest bool
	manifestRaw []byte
	// unverified is why the manifest is not verified, a
	// model.SyncUnverified* code: unsigned (no MAC), badmac (the MAC does
	// not match) or rollback (a generation older than base.Generation).
	// "" when verified, or when the folder has no manifest. The plan is
	// made all the same, for the user to see (spec sync-integrity §4);
	// the user's apply of it writes a manifest of the user's choices only
	// (confirmUnverified).
	unverified string

	local      map[string]profile.BundleItem
	localSide  map[string]syncfile.DataSide
	remote     map[string]remoteItem
	remoteSide map[string]syncfile.DataSide
	base       dataSyncState
}

func dataPresent(d syncfile.DataSide) bool { return d.Present && !d.Deleted }

func dataItemFile(kind syncfile.DataKind, id string) string {
	return string(kind) + "-" + id + dataItemExt
}

func dataSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ---- collecting ----

// dataSyncDir is the sync folder and the plan target.
func (s *Service) dataSyncDir() (dir, target string, err error) {
	set := s.Settings().Sync
	dir = s.syncDir(set)
	if dir == "" {
		return "", "", errors.New(i18n.T("配置同步未开启。"))
	}
	target = model.DataTargetFolder
	if set.Mode == model.SyncICloud {
		target = model.DataTargetICloud
	}
	return dir, target, nil
}

// dataKeyFor is the data key of the sync folder dir: derived from this
// machine's sync key, when it opens lanflow.yaml's encryption block.
func (s *Service) dataKeyFor(dir string) ([]byte, error) {
	data, err := readSyncFile(filepath.Join(dir, syncfile.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if syncfile.Look(dir).Placeholder {
				s.dataAskDownload(filepath.Join(dir, syncfile.FileName))
				return nil, ErrDataIncomplete
			}
			return nil, ErrDataNeedsPassphrase
		}
		return nil, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return nil, fmt.Errorf(i18n.T("同步文件无效：%v"), err)
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return nil, err
	}
	if key.key == nil {
		return nil, ErrDataNeedsPassphrase
	}
	return syncfile.DeriveDataKey(key.key)
}

// collectLocal reads this machine's items, with their MACs under macKey.
func collectLocal(bs bundleStore, includeContent bool, macKey []byte) (map[string]profile.BundleItem, map[string]syncfile.DataSide, error) {
	items, err := bs.BundleItems(includeContent)
	if err != nil {
		return nil, nil, err
	}
	local := make(map[string]profile.BundleItem, len(items))
	side := make(map[string]syncfile.DataSide, len(items))
	for _, it := range items {
		kind := syncfile.DataKind(it.Kind)
		key := syncfile.DataKey(kind, it.ID)
		if _, _, ok := syncfile.ParseDataKey(key); !ok {
			continue // an ID the bundle cannot name
		}
		local[key] = it
		side[key] = syncfile.DataSide{
			MAC: syncfile.DataItemMAC(macKey, kind, it.ID, it.Plain), Present: true, Size: int64(len(it.Plain)),
		}
	}
	return local, side, nil
}

// dataSnapshot collects both sides of the sync folder dir and the base.
// Content is included when includeContent or the folder's manifest says
// so; firstContent is the option when the folder has no manifest yet.
func (s *Service) dataSnapshot(dir string, includeContent, firstContent bool) (*dataSnap, error) {
	bs, err := s.bundleStore()
	if err != nil {
		return nil, err
	}
	key, err := s.dataKeyFor(dir)
	if err != nil {
		return nil, err
	}
	snap := &dataSnap{dir: dir, key: key, remote: map[string]remoteItem{}, remoteSide: map[string]syncfile.DataSide{}}
	snap.base = s.readDataState() // before collectRemote: it checks the generation against it
	if err := s.collectRemote(snap); err != nil {
		return nil, err
	}
	// The option is the bundle's: once on, every device carries content.
	snap.includeContent = includeContent || snap.manifest.Options.IncludeContent || (!snap.hasManifest && firstContent)
	if snap.local, snap.localSide, err = collectLocal(bs, snap.includeContent, key); err != nil {
		return nil, s.itemsError(err)
	}
	return snap, nil
}

// collectRemote reads the manifest and every item file it names. A file
// missing, still a placeholder, failing its fileSha256 or not opening is
// an incomplete item; a placeholder manifest is ErrDataIncomplete. The
// manifest's MAC and generation are checked against the data key and
// snap.base; the result goes into snap.unverified.
func (s *Service) collectRemote(snap *dataSnap) error {
	base := filepath.Join(snap.dir, dataDirName)
	raw, err := s.dataReadFile(filepath.Join(base, dataManifestName))
	switch {
	case errors.Is(err, errDataPlaceholder):
		return ErrDataIncomplete
	case errors.Is(err, os.ErrNotExist):
		snap.manifest = syncfile.DataManifest{Format: syncfile.DataManifestFormat, V: syncfile.DataManifestVersion}
		return nil
	case err != nil:
		return fmt.Errorf(i18n.T("读取数据包清单失败：%v"), err)
	}
	m, err := syncfile.DecodeDataManifest(raw)
	if err != nil {
		return err
	}
	if err := m.CheckKey(snap.key); err != nil {
		return err
	}
	snap.manifest, snap.hasManifest, snap.manifestRaw = m, true, raw
	snap.unverified = manifestUnverified(m, snap.key, snap.base.Generation)
	if snap.unverified != "" {
		s.alog.Warnf("data bundle: the manifest is not verified (%s, generation %d, synced here %d)", snap.unverified, m.Generation, snap.base.Generation)
	}
	for _, e := range m.Items {
		k := syncfile.DataKey(e.Kind, e.ID)
		if e.Deleted {
			snap.remoteSide[k] = syncfile.DataSide{Present: true, Deleted: true}
			continue
		}
		side := syncfile.DataSide{MAC: e.MAC, Present: true, Size: e.Size}
		file, err := s.dataReadFile(filepath.Join(base, dataItemsDir, dataItemFile(e.Kind, e.ID)))
		var plain []byte
		switch {
		case err != nil:
		case dataSHA(file) != e.FileSha256:
			err = ErrDataIncomplete
		default:
			plain, err = syncfile.OpenDataItem(snap.key, e.Kind, e.ID, file)
			if err == nil && syncfile.DataItemMAC(snap.key, e.Kind, e.ID, plain) != e.MAC {
				err = syncfile.ErrDataItemDamaged
			}
		}
		if err != nil {
			side.Incomplete = true
			if !errors.Is(err, errDataPlaceholder) && !errors.Is(err, ErrDataIncomplete) {
				s.alog.Warnf("data bundle: item %s: %v", k, err)
			}
		} else {
			snap.remote[k] = remoteItem{entry: e, file: file, plain: plain}
		}
		snap.remoteSide[k] = side
	}
	return nil
}

// manifestUnverified is why manifest m is not verified under dataKey,
// a model.SyncUnverified* code, "" when it is: its MAC is checked, then
// its generation against seen, the one this machine last synced.
func manifestUnverified(m syncfile.DataManifest, dataKey []byte, seen int) string {
	switch err := syncfile.VerifyDataManifest(m, dataKey); {
	case errors.Is(err, syncfile.ErrDataManifestUnsigned):
		return model.SyncUnverifiedUnsigned
	case err != nil:
		return model.SyncUnverifiedBadMAC
	case m.Generation < seen:
		return model.SyncUnverifiedRollback
	}
	return ""
}

// dataUnverifiedNote is DataSyncStatus.Unverified for the reason code
// ("" for none).
func dataUnverifiedNote(reason string) string {
	switch reason {
	case "":
		return ""
	case model.SyncUnverifiedUnsigned:
		return i18n.T("同步文件夹里的数据包清单没有校验码，可能由旧版本写入，或校验码被删除。在确认之前，订阅数据不会自动同步；请在「设置 › 同步 › 配置同步」中查看计划并确认。")
	case model.SyncUnverifiedRollback:
		return i18n.T("同步文件夹里的数据包清单比本机已同步过的版本旧，可能是旧的清单被放回。在确认之前，订阅数据不会自动同步；请在「设置 › 同步 › 配置同步」中查看计划并确认。")
	default:
		return i18n.T("同步文件夹里的数据包清单校验码不符，清单可能被改动过。在确认之前，订阅数据不会自动同步；请在「设置 › 同步 › 配置同步」中查看计划并确认。")
	}
}

func (s *Service) dataStatePath() string { return filepath.Join(s.opt.DataDir, dataStateFile) }

// readDataState reads the base; none (or an unreadable one) is empty, so
// the comparison is two-way and changes on both sides are conflicts.
func (s *Service) readDataState() dataSyncState {
	st := dataSyncState{Items: map[string]string{}}
	data, err := os.ReadFile(s.dataStatePath())
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, &st); err != nil {
		s.alog.Warnf("data bundle: %s: %v", dataStateFile, err)
		return dataSyncState{Items: map[string]string{}}
	}
	if st.Items == nil {
		st.Items = map[string]string{}
	}
	return st
}

// fingerprint sums up everything the plan was made from.
func (snap *dataSnap) fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "content=%t manifest=%s\n", snap.includeContent, dataSHA(snap.manifestRaw))
	for _, k := range dataSortedKeys(snap.localSide) {
		d := snap.localSide[k]
		fmt.Fprintf(h, "L %s %s %d\n", k, d.MAC, d.Size)
	}
	for _, k := range dataSortedKeys(snap.remoteSide) {
		d := snap.remoteSide[k]
		fmt.Fprintf(h, "R %s %s %t %t %d\n", k, d.MAC, d.Deleted, d.Incomplete, d.Size)
	}
	for _, k := range dataSortedKeys(snap.base.Items) {
		fmt.Fprintf(h, "B %s %s\n", k, snap.base.Items[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func dataSortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// ---- plans ----

// capDataTotal marks the items past MaxDataTotalSize as too large, in
// the plan's order (kind, then ID), and reports how many it marked.
func capDataTotal(items []syncfile.DataPlanItem) int {
	var total int64
	n := 0
	for i := range items {
		it := &items[i]
		if it.State == syncfile.DataTooLarge || it.State == syncfile.DataIncomplete {
			continue
		}
		var size int64
		if dataPresent(it.Local) {
			size = it.Local.Size
		}
		if dataPresent(it.Remote) && it.Remote.Size > size {
			size = it.Remote.Size
		}
		if total+size > syncfile.MaxDataTotalSize {
			it.State, it.Default, it.Allowed = syncfile.DataTooLarge, syncfile.DataSkip, []syncfile.DataChoice{syncfile.DataSkip}
			it.Problems = append(it.Problems, i18n.T("数据总量超过 200 MiB 的上限，这一项不会写入。"))
			n++
			continue
		}
		total += size
	}
	return n
}

// savePlan keeps rec under a new ID, dropping expired plans.
func (s *Service) savePlan(rec *dataPlanRec) {
	var b [16]byte
	_, _ = rand.Read(b[:])
	rec.id, rec.created = hex.EncodeToString(b[:]), s.d.now()
	s.dbs.mu.Lock()
	defer s.dbs.mu.Unlock()
	if s.dbs.plans == nil {
		s.dbs.plans = map[string]*dataPlanRec{}
	}
	for id, p := range s.dbs.plans {
		if rec.created.Sub(p.created) > dataPlanTTL {
			delete(s.dbs.plans, id)
		}
	}
	s.dbs.plans[rec.id] = rec
}

// lookupPlan returns the plan id of the given sort; an unknown or
// expired one is ErrDataPlanStale.
func (s *Service) lookupPlan(id string, pack bool) (*dataPlanRec, error) {
	s.dbs.mu.Lock()
	defer s.dbs.mu.Unlock()
	rec := s.dbs.plans[id]
	if rec == nil || rec.pack != pack {
		return nil, ErrDataPlanStale
	}
	if s.d.now().Sub(rec.created) > dataPlanTTL {
		delete(s.dbs.plans, id)
		return nil, ErrDataPlanStale
	}
	return rec, nil
}

func (s *Service) dropDataPlan(id string) {
	s.dbs.mu.Lock()
	delete(s.dbs.plans, id)
	s.dbs.mu.Unlock()
}

// dataItemName is the name shown for an item from its plaintext.
func dataItemName(kind syncfile.DataKind, plain []byte) string {
	switch kind {
	case syncfile.DataLocal, syncfile.DataAggregate:
		var p struct {
			Sub model.Subscription `json:"sub"`
		}
		if json.Unmarshal(plain, &p) == nil {
			return p.Sub.Name
		}
	case syncfile.DataTemplate:
		var t model.AggregateTemplate
		if json.Unmarshal(plain, &t) == nil {
			return t.Name
		}
	}
	return ""
}

// modelPlan is rec as the API returns it. local and remote are the
// plaintexts the names come from.
func (s *Service) modelPlan(rec *dataPlanRec, local map[string]profile.BundleItem, remote map[string][]byte, warnings []string) model.DataPlan {
	out := model.DataPlan{ID: rec.id, Target: rec.target, Warnings: warnings, Items: []model.DataPlanItem{}}
	for _, it := range rec.items {
		rk := it.Kind
		if it.RemoteKind != "" {
			rk = it.RemoteKind
		}
		name := ""
		if l, ok := local[it.Key()]; ok {
			name = l.Name
		}
		if name == "" {
			name = dataItemName(rk, remote[syncfile.DataKey(rk, it.ID)])
		}
		if name == "" && it.Kind == syncfile.DataContent {
			if sub, ok := s.d.store.Get(it.ID); ok {
				name = sub.Name
			}
		}
		if name == "" {
			name = it.ID
		}
		problems := append([]string(nil), it.Problems...)
		if it.State != syncfile.DataSame {
			if note := bundledOverrideNote(rk, remote[syncfile.DataKey(rk, it.ID)]); note != "" {
				problems = append(problems, note)
			}
		}
		switch {
		case it.State == syncfile.DataIncomplete:
			problems = append(problems, i18n.T("同步文件夹中的这一项还没有下载完整，或文件已损坏。"))
		case it.State == syncfile.DataTooLarge && len(problems) == 0:
			problems = append(problems, i18n.T("这一项超过 20 MiB 的单项上限，不会写入。"))
		}
		allowed := make([]string, len(it.Allowed))
		for i, c := range it.Allowed {
			allowed[i] = string(c)
		}
		out.Items = append(out.Items, model.DataPlanItem{
			Key: it.Key(), Kind: string(it.Kind), ID: it.ID, Name: name, RemoteKind: string(it.RemoteKind),
			State: string(it.State), Default: string(it.Default), Allowed: allowed, Problems: problems,
		})
	}
	return out
}

// DataBundlePlan implements API.DataBundlePlan: the plan of syncing this
// machine's data items with the sync folder's data/. It writes nothing.
func (s *Service) DataBundlePlan(includeContent bool) (plan model.DataPlan, err error) {
	defer func() { s.logOp("data bundle plan", err) }()
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	dir, target, err := s.dataSyncDir()
	if err != nil {
		return plan, err
	}
	snap, err := s.dataSnapshot(dir, includeContent, false)
	if err != nil {
		return plan, s.authNeeded(err)
	}
	items := syncfile.PlanData(snap.localSide, snap.remoteSide, snap.base.Items)
	var warnings []string
	if n := capDataTotal(items); n > 0 {
		warnings = append(warnings, i18n.Tf("数据总量超过 200 MiB 的上限，有 %d 项不会写入。", n))
	}
	rec := &dataPlanRec{target: target, fp: snap.fingerprint(), items: items, dir: dir, includeContent: snap.includeContent}
	s.savePlan(rec)
	remote := make(map[string][]byte, len(snap.remote))
	for k, r := range snap.remote {
		remote[k] = r.plain
	}
	return s.modelPlan(rec, snap.local, remote, warnings), nil
}

// ---- apply ----

// resolveChoices turns the user's choices into one per item of the plan
// (the default where none was given), refusing unknown keys and choices
// an item does not allow.
func resolveChoices(items []syncfile.DataPlanItem, choices map[string]string) ([]syncfile.DataChoice, error) {
	idx := make(map[string]int, len(items))
	for i, it := range items {
		idx[it.Key()] = i
	}
	for k := range choices {
		if _, ok := idx[k]; !ok {
			return nil, fmt.Errorf(i18n.T("计划中没有这一项：%s"), k)
		}
	}
	out := make([]syncfile.DataChoice, len(items))
	for i, it := range items {
		c := it.Default
		if v, ok := choices[it.Key()]; ok && v != "" {
			c = syncfile.DataChoice(v)
		}
		if !slices.Contains(it.Allowed, c) {
			return nil, fmt.Errorf(i18n.T("数据项 %s 不能选择「%s」"), it.Key(), c)
		}
		out[i] = c
	}
	return out, nil
}

// dataLocalOp is one change of this machine's items.
type dataLocalOp struct {
	kind, id string              // the item changed here (id is the new ID of a copy)
	apply    *profile.BundleItem // nil = delete
	newID    string
}

// dataRemoteOp is one change of the sync folder's items.
type dataRemoteOp struct {
	kind  syncfile.DataKind
	id    string
	plain []byte // nil = a tombstone
	mac   string
	file  []byte // the sealed file
}

// dataApplier carries what an apply does.
type dataApplier struct {
	s      *Service
	bs     bundleStore
	local  map[string]profile.BundleItem // this machine's items before the apply
	ops    []dataLocalOp
	remote []dataRemoteOp
	res    model.DataApplyResult
	base   map[string]*string // key → new base MAC (nil = remove)
	taken  map[string]bool    // subscription IDs in use (for copies)
	tpls   map[string]bool    // template IDs in use (for copies)
	touch  map[string]bool    // subscription IDs changed here

	// contentAt is the folder's link subscription content written here:
	// subscription ID → the item's modifiedAt in the manifest.
	contentAt map[string]time.Time

	// Over an unverified manifest (decision 14): kept is the folder's
	// entries the user's choices keep as they are (the same as here, or
	// applied here); drop is the entries left out of the manifest written.
	kept map[string]bool
	drop map[string]bool
}

func (s *Service) newApplier(bs bundleStore, local map[string]profile.BundleItem, others ...map[string]syncfile.DataSide) *dataApplier {
	a := &dataApplier{s: s, bs: bs, local: local, base: map[string]*string{}, taken: map[string]bool{}, tpls: map[string]bool{}, touch: map[string]bool{},
		contentAt: map[string]time.Time{}, kept: map[string]bool{}, drop: map[string]bool{}}
	for _, sub := range s.d.store.List() {
		a.taken[sub.ID] = true
	}
	mark := func(k string) {
		kind, id, ok := syncfile.ParseDataKey(k)
		if !ok {
			return
		}
		if kind == syncfile.DataTemplate {
			a.tpls[id] = true
		} else {
			a.taken[id] = true
		}
	}
	for k := range local {
		mark(k)
	}
	for _, m := range others {
		for k := range m {
			mark(k)
		}
	}
	return a
}

// newID is a fresh ID for a copy of an item of kind.
func (a *dataApplier) newID(kind syncfile.DataKind) string {
	in := a.taken
	if kind == syncfile.DataTemplate {
		in = a.tpls
	}
	for {
		var b [4]byte
		_, _ = rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		if !in[id] {
			in[id] = true
			return id
		}
	}
}

func (a *dataApplier) setBase(key, mac string) { a.base[key] = &mac }
func (a *dataApplier) dropBase(key string)     { a.base[key] = nil }

// guardApply says why the item kind/id from the other side cannot be
// written here ("" = it can).
func (a *dataApplier) guardApply(kind syncfile.DataKind, id, name string) string {
	switch kind {
	case syncfile.DataContent:
		if _, ok := a.s.d.store.Get(id); !ok {
			return i18n.Tf("订阅「%s」不在本机，它的下载内容没有应用。", name)
		}
	case syncfile.DataLocal, syncfile.DataAggregate:
		want := fileSubscriptionK
		if kind == syncfile.DataAggregate {
			want = model.SourceAggregate
		}
		if cur, ok := a.s.d.store.Get(id); ok && cur.Source != want {
			return i18n.Tf("本机已有同一 ID 但类型不同的订阅「%s」，这一项没有应用。", cur.Name)
		}
	}
	return ""
}

// guardDelete says why item kind/id cannot be deleted here ("" = it can).
func (a *dataApplier) guardDelete(kind syncfile.DataKind, id string) string {
	if kind != syncfile.DataLocal && kind != syncfile.DataAggregate {
		return ""
	}
	if cur, ok := a.s.d.store.Current(); ok && cur.ID == id {
		return i18n.Tf("「%s」正在使用中，无法删除。请先切换到其他订阅。", cur.Name)
	}
	return ""
}

// useItem plans writing the other side's item here (as a copy when copy).
func (a *dataApplier) useItem(kind syncfile.DataKind, id string, plain []byte, copy bool) {
	it := profile.BundleItem{Kind: string(kind), ID: id, Plain: plain}
	op := dataLocalOp{kind: string(kind), id: id, apply: &it}
	if copy {
		op.newID = a.newID(kind)
		op.id = op.newID
	}
	a.ops = append(a.ops, op)
	if kind != syncfile.DataTemplate {
		a.touch[op.id] = true
	}
}

// localUndo is what restores this machine's item kind/id after a change.
func (a *dataApplier) localUndo(kind, id string) func() error {
	if old, ok := a.local[syncfile.DataKey(syncfile.DataKind(kind), id)]; ok {
		return func() error { return a.bs.ApplyBundleItem(old, "") }
	}
	return func() error { return a.bs.DeleteBundleItem(kind, id) }
}

// applyLocal makes the local changes; on a failure it undoes every
// change made (the failing one included) and returns the error. opMu held.
func (a *dataApplier) applyLocal() (undo func(), err error) {
	var undos []func() error
	rollback := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			if err := undos[i](); err != nil {
				a.s.alog.Errorf("data bundle: roll back: %v", err)
			}
		}
	}
	for _, op := range a.ops {
		undos = append(undos, a.localUndo(op.kind, op.id))
		if hook := a.s.dbs.failLocal; hook != nil {
			if err := hook(op.kind, op.id); err != nil {
				rollback()
				return nil, err
			}
		}
		if op.apply != nil {
			err = a.bs.ApplyBundleItem(*op.apply, op.newID)
		} else {
			err = a.bs.DeleteBundleItem(op.kind, op.id)
		}
		if err != nil {
			rollback()
			return nil, err
		}
	}
	return rollback, nil
}

// backup copies what the apply replaces into a new folder of
// sync-backups: the folder's manifest and item files, and this machine's
// items (sealed with the local vault when there is one).
func (a *dataApplier) backup(snap *dataSnap) error {
	if len(a.ops) == 0 && len(a.remote) == 0 && len(a.drop) == 0 {
		return nil
	}
	dir := filepath.Join(a.s.opt.DataDir, syncBackupDir, a.s.d.now().Format("20060102-150405.000"))
	write := func(rel string, data []byte) error {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		return writeFileAtomic(p, data, 0o600)
	}
	fail := func(err error) error { return fmt.Errorf(i18n.T("备份数据包失败：%v"), err) }
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	if snap != nil && snap.hasManifest {
		if err := write(filepath.Join("remote", dataManifestName), snap.manifestRaw); err != nil {
			return fail(err)
		}
		for _, op := range a.remote {
			if r, ok := snap.remote[syncfile.DataKey(op.kind, op.id)]; ok {
				if err := write(filepath.Join("remote", dataItemsDir, dataItemFile(op.kind, op.id)), r.file); err != nil {
					return fail(err)
				}
			}
		}
	}
	vault := a.s.localVault()
	for _, op := range a.ops {
		old, ok := a.local[syncfile.DataKey(syncfile.DataKind(op.kind), op.id)]
		if !ok {
			continue
		}
		data := old.Plain
		if vault != nil {
			sealed, err := vault.SealString(backupAAD(op.kind, op.id), string(old.Plain))
			if err != nil {
				return fail(err)
			}
			if data, err = sealed.MarshalText(); err != nil {
				return fail(err)
			}
		}
		if err := write(filepath.Join("local", op.kind+"-"+op.id+".json"), data); err != nil {
			return fail(err)
		}
	}
	a.res.BackupDir = dir
	return nil
}

// afterLocal refreshes the service after local changes and reloads the
// core when the subscription in use changed; itself: prepared.itself. opMu held.
func (a *dataApplier) afterLocal(itself bool) {
	if len(a.ops) == 0 {
		return
	}
	a.checkBundledOverrides()
	a.s.refreshStore(TopicSubs)
	a.s.markSyncDirty()
	if cur, ok := a.s.d.store.Current(); ok && a.touch[cur.ID] {
		// What the VPN does not start with stays: the other side has it by now.
		if err := a.s.reloadForLocked(itself); err != nil {
			a.s.dbs.unloaded.Store(true)
			a.res.Errors = append(a.res.Errors, err.Error())
		}
	}
}

// bundledOverride returns the override a local file subscription item
// carries (its legacyOverride) and its type; "" when it has none.
func bundledOverride(kind syncfile.DataKind, plain []byte) (text, typ string) {
	if kind != syncfile.DataLocal {
		return "", ""
	}
	var p struct {
		Text string `json:"legacyOverride"`
		Type string `json:"legacyOverrideType"`
	}
	if json.Unmarshal(plain, &p) != nil {
		return "", ""
	}
	return p.Text, p.Type
}

// bundledOverrideNote is the plan's line for an item that brings an
// override: the user sees that it will rewrite the subscription's config,
// and whether it is a script, before choosing.
func bundledOverrideNote(kind syncfile.DataKind, plain []byte) string {
	text, typ := bundledOverride(kind, plain)
	switch {
	case strings.TrimSpace(text) == "":
		return ""
	case typ == model.OverrideJS:
		return i18n.T("附带 JavaScript 脚本覆写：应用后会由脚本改写这个订阅生成的配置。")
	}
	return i18n.T("附带 YAML 覆写：应用后会改写这个订阅生成的配置。")
}

// checkBundledOverrides checks the overrides that applied local file
// subscription items brought, as SaveOverride checks one the user saves
// (its syntax, then the composed config with mihomo -t). They were
// stored without it (profile.applyBundleItem): one that fails is kept,
// turned off, and named in the result's errors. opMu held.
func (a *dataApplier) checkBundledOverrides() {
	for _, op := range a.ops {
		if op.apply == nil {
			continue
		}
		if text, _ := bundledOverride(syncfile.DataKind(op.apply.Kind), op.apply.Plain); strings.TrimSpace(text) == "" {
			continue
		}
		o, ok := a.s.d.store.GetOverride(op.id)
		if !ok || !o.Enabled {
			continue
		}
		err := checkOverrideSyntax(o)
		if err == nil {
			var p prepared
			if p, err = a.s.prepare(composeArgs{subID: op.id, ov: &o}); err == nil {
				p.discard()
			}
		}
		if err == nil {
			continue
		}
		o.Enabled = false
		if _, perr := a.s.d.store.PutOverride(o); perr != nil {
			a.s.alog.Errorf("data bundle: turn off the override of %s: %v", op.id, perr)
		}
		name := dataItemName(syncfile.DataLocal, op.apply.Plain)
		if name == "" {
			name = op.id
		}
		a.res.Errors = append(a.res.Errors, i18n.Tf("「%s」附带的覆写未通过校验，已停用：%v", name, err))
	}
}

// checkOverrideSyntax checks an override's text on its own: a script
// compiles and defines main, YAML applies to an empty config.
func checkOverrideSyntax(o model.Override) error {
	if strings.TrimSpace(o.Text) == "" {
		return nil
	}
	if o.IsScript() {
		return profile.CheckOverrideScript(o.Text)
	}
	_, err := profile.ApplyOverride([]byte("{}\n"), o.Text)
	return err
}

// DataBundleApply implements API.DataBundleApply.
func (s *Service) DataBundleApply(planID string, choices map[string]string) (model.DataApplyResult, error) {
	return s.applyDataPlan(planID, choices, false)
}

// applyDataPlan is DataBundleApply; itself: prepared.itself.
func (s *Service) applyDataPlan(planID string, choices map[string]string, itself bool) (res model.DataApplyResult, err error) {
	defer func() { s.logOp("data bundle apply", err) }()
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	rec, err := s.lookupPlan(planID, false)
	if err != nil {
		return res, err
	}
	chosen, err := resolveChoices(rec.items, choices)
	if err != nil {
		return res, err
	}
	bs, err := s.bundleStore()
	if err != nil {
		return res, err
	}
	if dir, _, err := s.dataSyncDir(); err != nil || dir != rec.dir {
		s.dropDataPlan(planID)
		return res, ErrDataPlanStale
	}
	snap, err := s.dataSnapshot(rec.dir, rec.includeContent, false)
	if err != nil {
		return res, s.authNeeded(err)
	}
	if !itself {
		if err := s.needKey(); err != nil {
			return res, err // the plan stays
		}
	}
	s.dropDataPlan(planID)
	if snap.fingerprint() != rec.fp {
		return res, ErrDataPlanStale
	}

	a := s.newApplier(bs, snap.local, snap.remoteSide)
	for i, it := range rec.items {
		a.planSync(snap, it, chosen[i])
	}
	a.confirmUnverified(snap, rec.items)
	if err := a.sealUploads(snap); err != nil {
		return a.res, err
	}
	if err := a.backup(snap); err != nil {
		return a.res, err
	}

	if err := a.applySync(snap, itself); err != nil {
		return a.res, err
	}
	a.useContent()
	return a.res, nil
}

// applySync makes the local changes and writes the folder under opMu; itself:
// prepared.itself.
func (a *dataApplier) applySync(snap *dataSnap, itself bool) error {
	s := a.s
	s.opMu.Lock()
	defer s.opMu.Unlock()
	undo, err := a.applyLocal()
	if err != nil {
		s.refreshStore(TopicSubs)
		return fmt.Errorf(i18n.T("应用到本机失败，已恢复原状：%w"), err)
	}
	if err := a.writeRemote(snap); err != nil {
		undo()
		s.refreshStore(TopicSubs)
		return err
	}
	a.stampContent()
	a.afterLocal(itself)
	return nil
}

// stampContent gives each link subscription whose content was written
// from the folder the time that content was saved (its modifiedAt; never
// moving UpdatedAt back) and ends its wait for the content. opMu held.
func (a *dataApplier) stampContent() {
	for id, at := range a.contentAt {
		if err := a.bs.SetSubscriptionUpdatedAt(id, at); err != nil {
			a.s.alog.Warnf("data bundle: content %s: set its update time: %v", id, err)
		}
		a.s.endContentWait(id)
		a.s.SettleAbout(UntilSubValid, id) // it no longer uses the content before
	}
}

// useContent makes the first link subscription whose content was written
// from the folder the current one when this machine has none, as
// downloadSynced does (in the background: UseSubscription may start the
// core). The current one was reloaded by afterLocal.
func (a *dataApplier) useContent() {
	if len(a.contentAt) == 0 {
		return
	}
	if _, ok := a.s.d.store.Current(); ok {
		return
	}
	ids := dataSortedKeys(a.contentAt)
	s := a.s
	s.goBackground(func() {
		for _, id := range ids {
			if _, ok := s.d.store.Current(); ok {
				return
			}
			if _, ok := s.d.store.Get(id); !ok {
				continue
			}
			if _, err := s.useSubscription(id, forLanflow); err != nil {
				s.alog.Warnf("data bundle: use %s: %v", id, err)
				continue
			}
			return
		}
	})
}

// planSync plans one item of a data bundle sync with choice c.
func (a *dataApplier) planSync(snap *dataSnap, it syncfile.DataPlanItem, c syncfile.DataChoice) {
	key := it.Key()
	rk := it.Kind
	if it.RemoteKind != "" {
		rk = it.RemoteKind
	}
	rkey := syncfile.DataKey(rk, it.ID)
	name := it.ID
	if l, ok := snap.local[key]; ok && l.Name != "" {
		name = l.Name
	} else if n := dataItemName(rk, snap.remote[rkey].plain); n != "" {
		name = n
	}
	upload := func() {
		l := snap.local[key]
		a.remote = append(a.remote, dataRemoteOp{kind: it.Kind, id: it.ID, plain: l.Plain, mac: it.Local.MAC})
		a.setBase(key, it.Local.MAC)
	}
	skip := func(why string) {
		a.res.Skipped++
		if why != "" {
			a.res.Errors = append(a.res.Errors, why)
		}
	}
	switch {
	case it.State == syncfile.DataSame:
		a.setBase(key, it.Local.MAC)
		a.kept[key] = true
		return
	case c == syncfile.DataSkip:
		skip("")
		return
	case c == syncfile.DataKeepLocal && dataPresent(it.Local):
		upload()
	case c == syncfile.DataKeepLocal:
		a.remote = append(a.remote, dataRemoteOp{kind: it.Kind, id: it.ID})
		a.dropBase(key)
	case c == syncfile.DataUseRemote && dataPresent(it.Remote):
		if why := a.guardApply(it.Kind, it.ID, name); why != "" {
			skip(why)
			return
		}
		a.useItem(it.Kind, it.ID, snap.remote[key].plain, false)
		a.setBase(key, it.Remote.MAC)
		a.kept[key] = true
		if it.Kind == syncfile.DataContent {
			a.contentAt[it.ID] = snap.remote[key].entry.ModifiedAt
		}
	case c == syncfile.DataUseRemote:
		if why := a.guardDelete(it.Kind, it.ID); why != "" {
			skip(why)
			return
		}
		a.ops = append(a.ops, dataLocalOp{kind: string(it.Kind), id: it.ID})
		a.touch[it.ID] = it.Kind != syncfile.DataTemplate
		a.dropBase(key)
		a.kept[key] = true // the folder's tombstone, applied here
	case c == syncfile.DataKeepBoth:
		a.useItem(rk, it.ID, snap.remote[rkey].plain, true)
		upload()
		if it.RemoteKind != "" {
			// the folder's item of the other kind now lives here as the copy
			a.remote = append(a.remote, dataRemoteOp{kind: it.RemoteKind, id: it.ID})
			a.dropBase(rkey)
		}
	}
	a.res.Applied++
}

// confirmUnverified makes the manifest written over an unverified one
// hold the user's choices only (decision 14): the folder's entries the
// user took (or that are the same as here) and the uploads stay; of the
// rest — skipped, refused here, or not in the plan — a tombstone is left
// out, and an item is replaced by this machine's version when there is
// one it can write (the base moves to it), left out otherwise. Nothing
// of an unverified manifest is signed unless the user took it.
func (a *dataApplier) confirmUnverified(snap *dataSnap, items []syncfile.DataPlanItem) {
	if snap.unverified == "" {
		return
	}
	queued := map[string]bool{}
	for _, op := range a.remote {
		queued[syncfile.DataKey(op.kind, op.id)] = true
	}
	tooLarge := map[string]bool{}
	for _, it := range items {
		if it.State == syncfile.DataTooLarge {
			tooLarge[it.Key()] = true
		}
	}
	for _, e := range snap.manifest.Items {
		k := syncfile.DataKey(e.Kind, e.ID)
		if a.kept[k] || queued[k] {
			continue
		}
		if l, ok := snap.local[k]; ok && !e.Deleted && !tooLarge[k] {
			mac := snap.localSide[k].MAC
			a.remote = append(a.remote, dataRemoteOp{kind: e.Kind, id: e.ID, plain: l.Plain, mac: mac})
			a.setBase(k, mac)
			continue
		}
		a.drop[k] = true
	}
}

// sealUploads seals the files to write and checks the bundle's total.
func (a *dataApplier) sealUploads(snap *dataSnap) error {
	var total int64
	sizes := map[string]int64{}
	for _, e := range snap.manifest.Items {
		if !e.Deleted {
			sizes[syncfile.DataKey(e.Kind, e.ID)] = e.Size
		}
	}
	for i := range a.remote {
		op := &a.remote[i]
		k := syncfile.DataKey(op.kind, op.id)
		if op.plain == nil {
			delete(sizes, k)
			continue
		}
		f, err := syncfile.SealDataItem(snap.key, op.kind, op.id, op.plain)
		if err != nil {
			return err
		}
		op.file = f
		sizes[k] = int64(len(op.plain))
	}
	for k := range a.drop {
		delete(sizes, k)
	}
	for _, n := range sizes {
		total += n
	}
	if total > syncfile.MaxDataTotalSize {
		return syncfile.ErrDataTooLarge
	}
	return nil
}

// writeRemote writes the item files, then the manifest, checks the files
// back and records the new base. A failure before the manifest is
// written puts the replaced files back and returns the error.
func (a *dataApplier) writeRemote(snap *dataSnap) error {
	s := a.s
	now := s.d.now()
	base := filepath.Join(snap.dir, dataDirName)
	m := syncfile.PruneTombstones(snap.manifest, now)
	pruned := len(m.Items) != len(snap.manifest.Items)
	entries := make(map[string]syncfile.DataEntry, len(m.Items))
	for _, e := range m.Items {
		entries[syncfile.DataKey(e.Kind, e.ID)] = e
	}
	type written struct{ path, sha, key string }
	var done []written
	restore := func() {
		for _, w := range done {
			if r, ok := snap.remote[w.key]; ok {
				_ = s.dataWriteFile(w.path, r.file)
			} else {
				_ = os.Remove(w.path)
			}
		}
	}
	for _, op := range a.remote {
		k := syncfile.DataKey(op.kind, op.id)
		if op.plain == nil {
			entries[k] = syncfile.DataEntry{Kind: op.kind, ID: op.id, Deleted: true, ModifiedAt: now}
			continue
		}
		path := filepath.Join(base, dataItemsDir, dataItemFile(op.kind, op.id))
		if err := s.dataWriteFile(path, op.file); err != nil {
			restore()
			return fmt.Errorf(i18n.T("写入同步文件夹失败：%v"), err)
		}
		sha := dataSHA(op.file)
		done = append(done, written{path, sha, k})
		entries[k] = syncfile.DataEntry{Kind: op.kind, ID: op.id, FileSha256: sha, MAC: op.mac, Size: int64(len(op.plain)), ModifiedAt: now}
	}
	// The generation this machine has synced never goes back
	// (decision 15): a manifest written is past both it and the folder's.
	gen := max(snap.manifest.Generation, snap.base.Generation)
	for k := range a.drop { // not confirmed from an unverified manifest
		delete(entries, k)
	}
	// An unverified manifest is always written again, signed: it then
	// holds what the user confirmed only (decision 14).
	if len(a.remote) > 0 || !snap.hasManifest || pruned || snap.unverified != "" {
		m.Format, m.V = syncfile.DataManifestFormat, syncfile.DataManifestVersion
		m.Generation = gen + 1
		m.KeyCheck = syncfile.DataKeyCheck(snap.key)
		m.Options = syncfile.DataOptions{IncludeContent: snap.includeContent}
		m.WrittenAt = now
		m.Device, _ = os.Hostname()
		m.Items = make([]syncfile.DataEntry, 0, len(entries))
		for _, k := range dataSortedKeys(entries) {
			m.Items = append(m.Items, entries[k])
		}
		syncfile.SignDataManifest(&m, snap.key) // last: every other field is set
		if err := s.dataWriteFile(filepath.Join(base, dataManifestName), m.Encode()); err != nil {
			restore()
			return fmt.Errorf(i18n.T("写入数据包清单失败：%v"), err)
		}
		gen = m.Generation
	}
	for _, w := range done {
		b, err := platformCoordinatedRead(w.path)
		if err != nil || dataSHA(b) != w.sha {
			a.res.Errors = append(a.res.Errors, i18n.Tf("数据项 %s 写入后校验失败。", w.key))
		}
	}

	st := dataSyncState{Generation: gen, Items: map[string]string{}}
	for k, v := range snap.base.Items {
		st.Items[k] = v
	}
	for k, v := range a.base {
		if v == nil {
			delete(st.Items, k)
		} else {
			st.Items[k] = *v
		}
	}
	for k := range st.Items { // gone from both sides
		if !dataPresent(snap.localSide[k]) && !dataPresent(snap.remoteSide[k]) && a.base[k] == nil {
			delete(st.Items, k)
		}
	}
	data, _ := json.Marshal(st)
	if err := writeFileAtomic(s.dataStatePath(), data, 0o600); err != nil {
		a.res.Errors = append(a.res.Errors, fmt.Sprintf(i18n.T("保存同步状态失败：%v"), err))
	}
	return nil
}

// ---- waiting for content ----

// A link subscription that arrives through lanflow.yaml is downloaded at
// once (downloadSynced), unless the folder's manifest has its content, or
// the folder has data/ whose manifest cannot be read yet: then it waits
// for that content (specs/sync-use-saved-content §2, decision 6). The
// automatic update skips it meanwhile. The wait ends when the content is
// written here (stampContent), when an update of the subscription
// succeeds (updateSubClaimed), when the subscription is deleted, or when
// it has not been written contentWaitMax after this machine could open
// the bundle: then the subscription is downloaded after all. While this
// machine is locked the wait goes on, and its clock starts at the unlock.
// The waits live in memory only.

const (
	contentWaitMax  = 10 * time.Minute
	contentWaitPoll = 15 * time.Second
)

// bundleContentIDs is the set of link subscriptions whose content the
// manifest of sync folder dir has (not deleted). The manifest is plain
// metadata: no key is needed. None (nil) without a folder, when the
// folder has no data/, or when the bundle is disabled. unread says the
// folder has data/ but its manifest cannot be read yet (not there, an
// iCloud placeholder, or still downloading): any new link may have its
// content there, so every one waits, ended by contentWaitMax at the
// latest (specs/sync-use-saved-content, decision 6). Reading the
// manifest asks iCloud to download the files of data/ not downloaded
// yet (dataReadFile).
func (s *Service) bundleContentIDs(dir string) (ids map[string]bool, unread bool) {
	if dir == "" {
		return nil, false
	}
	dataDir := filepath.Join(dir, dataDirName)
	raw, err := s.dataReadFile(filepath.Join(dataDir, dataManifestName))
	if err != nil {
		fi, serr := os.Stat(dataDir)
		return nil, serr == nil && fi.IsDir()
	}
	m, err := syncfile.DecodeDataManifest(raw)
	if err != nil || m.Disabled {
		return nil, false
	}
	for _, e := range m.Items {
		if e.Kind != syncfile.DataContent || e.Deleted {
			continue
		}
		if ids == nil {
			ids = map[string]bool{}
		}
		ids[e.ID] = true
	}
	return ids, false
}

// syncUnlocked reports whether this machine can open the data bundle as
// far as it knows: not while the sync file is sealed and this machine has
// no key for it, nor before the file's encryption is known. With sync
// off there is nothing to wait for.
func (s *Service) syncUnlocked() bool {
	if !s.syncActive() {
		return true
	}
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.primed && (ss.header == nil || ss.key != nil)
}

// waitContent records that subscription id waits for its content from
// the data bundle, starting the loop that ends overdue waits.
func (s *Service) waitContent(id string) {
	var start time.Time
	if s.syncUnlocked() {
		start = s.d.now()
	}
	s.dbs.waitMu.Lock()
	if s.dbs.waits == nil {
		s.dbs.waits = map[string]time.Time{}
	}
	s.dbs.waits[id] = start
	run := !s.dbs.waitLoop
	s.dbs.waitLoop = true
	s.dbs.waitMu.Unlock()
	s.alog.Infof("config sync: subscription %s waits for its content from the data bundle", id)
	if run {
		s.goBackground(s.contentWaitLoop)
	}
}

// endContentWait ends subscription id's wait, if it has one.
func (s *Service) endContentWait(id string) {
	s.dbs.waitMu.Lock()
	delete(s.dbs.waits, id)
	s.dbs.waitMu.Unlock()
}

// contentWaiting reports whether subscription id waits for its content.
func (s *Service) contentWaiting(id string) bool {
	s.dbs.waitMu.Lock()
	defer s.dbs.waitMu.Unlock()
	_, ok := s.dbs.waits[id]
	return ok
}

// contentWaitLoop checks the waits every contentWaitPoll until none is left.
func (s *Service) contentWaitLoop() {
	t := time.NewTicker(contentWaitPoll)
	defer t.Stop()
	for {
		select {
		case <-s.rootCtx.Done():
			s.dbs.waitMu.Lock()
			s.dbs.waitLoop = false
			s.dbs.waitMu.Unlock()
			return
		case <-t.C:
			if !s.checkContentWaits() {
				return
			}
		}
	}
}

// checkContentWaits ends the waits of deleted subscriptions, starts the
// clock of those waiting since before the unlock, and downloads those
// waiting longer than contentWaitMax since. It reports whether any wait
// is left; when none is, the loop is marked stopped.
func (s *Service) checkContentWaits() bool {
	now := s.d.now()
	unlocked := s.syncUnlocked()
	s.dbs.waitMu.Lock()
	ids := dataSortedKeys(s.dbs.waits)
	s.dbs.waitMu.Unlock()
	gone := map[string]bool{}
	for _, id := range ids {
		if _, ok := s.d.store.Get(id); !ok {
			gone[id] = true
		}
	}
	var due []string
	s.dbs.waitMu.Lock()
	for _, id := range ids {
		start, ok := s.dbs.waits[id]
		switch {
		case !ok:
		case gone[id]:
			delete(s.dbs.waits, id)
		case !unlocked:
			s.dbs.waits[id] = time.Time{} // locked again: the clock starts at the next unlock
		case start.IsZero():
			s.dbs.waits[id] = now
		case now.Sub(start) >= contentWaitMax:
			delete(s.dbs.waits, id)
			due = append(due, id)
		}
	}
	left := len(s.dbs.waits) > 0
	if !left {
		s.dbs.waitLoop = false
	}
	s.dbs.waitMu.Unlock()
	for _, id := range due {
		s.alog.Warnf("config sync: the content of subscription %s did not arrive from the data bundle; downloading it", id)
		s.goBackground(func() { s.downloadSynced(id) })
	}
	return left
}
