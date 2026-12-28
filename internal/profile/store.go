package profile

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// File names under Store.Dir (see the package comment for the layout).
const (
	indexFile        = "profiles.json"
	customRulesFile  = "custom-rules.json"
	manualNodesFile  = "manual-nodes.json"
	aggTemplatesFile = "aggregate-templates.json"
	proxyChainsFile  = "proxy-chains.json"
	profilesDir      = "profiles"
	overridesDir     = "overrides"
	overrideGlobal   = "global"
)

// indexEntry is model.Subscription without runtime flags; Current is derived
// from fileIndex.Current.
type indexEntry struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Source          string    `json:"source"`
	URL             string    `json:"url,omitempty"`
	FilePath        string    `json:"filePath,omitempty"`
	Upload          int64     `json:"upload,omitempty"`
	Download        int64     `json:"download,omitempty"`
	Total           int64     `json:"total,omitempty"`
	Expire          time.Time `json:"expire,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt,omitempty"`
	LastError       string    `json:"lastError,omitempty"`
	SourceProblems  bool      `json:"sourceProblems,omitempty"`
	AutoUpdateHours int       `json:"autoUpdateHours,omitempty"`
	UserAgent       string    `json:"userAgent,omitempty"`
	ViaProxy        bool      `json:"viaProxy,omitempty"`
	HomePage        string    `json:"homePage,omitempty"`
	TimeoutSec      int       `json:"timeoutSec,omitempty"`
	Overrides       []string  `json:"overrides,omitempty"`
	ETag            string    `json:"etag,omitempty"`
	LastModified    string    `json:"lastModified,omitempty"`
	ContentHash     string    `json:"contentHash,omitempty"`
}

// fileIndex is profiles.json with its links opened; diskIndex is the file.
type fileIndex struct {
	Current       string       `json:"current"`
	Subscriptions []indexEntry `json:"subscriptions"`
}

func toEntry(s model.Subscription) indexEntry {
	return indexEntry{
		ID: s.ID, Name: s.Name, Source: s.Source, URL: s.URL, FilePath: s.FilePath,
		Upload: s.Upload, Download: s.Download, Total: s.Total, Expire: s.Expire,
		UpdatedAt: s.UpdatedAt, LastError: s.LastError, SourceProblems: s.SourceProblems, AutoUpdateHours: s.AutoUpdateHours,
		UserAgent: s.UserAgent, ViaProxy: s.ViaProxy, HomePage: s.HomePage, TimeoutSec: s.TimeoutSec,
		Overrides: append([]string(nil), s.Overrides...),
		ETag:      s.ETag, LastModified: s.LastModified, ContentHash: s.ContentHash,
	}
}

func (e indexEntry) toModel(current string) model.Subscription {
	return model.Subscription{
		ID: e.ID, Name: e.Name, Source: e.Source, URL: e.URL, FilePath: e.FilePath,
		Current: e.ID == current, Upload: e.Upload, Download: e.Download, Total: e.Total,
		Expire: e.Expire, UpdatedAt: e.UpdatedAt, LastError: e.LastError, SourceProblems: e.SourceProblems,
		AutoUpdateHours: e.AutoUpdateHours, UserAgent: e.UserAgent, ViaProxy: e.ViaProxy,
		HomePage: e.HomePage, TimeoutSec: e.TimeoutSec, Overrides: append([]string(nil), e.Overrides...),
		ETag: e.ETag, LastModified: e.LastModified, ContentHash: e.ContentHash,
	}
}

// store is the implementation behind Store. The index and custom rules are
// kept in memory and written through; content and override files are read
// from disk on demand. mu guards both the memory and the files.
type store struct {
	dir    string
	mu     sync.RWMutex
	vault  *Vault
	locked lockedFields      // sealed values the vault does not open (locked.go)
	sealed map[string]Stored // the others as the disk has them, by AAD
	// sealedBefore is what the disk had before that.
	sealedBefore map[string]Stored
	index        fileIndex
	rules        []model.CustomRule
	manualNodes  []model.ManualNode
	chains       []model.ProxyChain
	ovs          []model.Override // the ordered override list (overrides.go)
}

func openStore(dir string) (*store, error) {
	return openStoreWithVault(dir, nil)
}

func openStoreWithVault(dir string, v *Vault) (*store, error) {
	if dir == "" {
		return nil, errors.New(i18n.T("配置目录为空"))
	}
	for _, d := range []string{dir, filepath.Join(dir, profilesDir), filepath.Join(dir, overridesDir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf(i18n.T("无法创建配置目录 %s：%w"), d, err)
		}
	}
	s := &store{dir: dir, vault: v, locked: lockedFields{}, sealed: map[string]Stored{}, sealedBefore: map[string]Stored{}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *store) setVault(v *Vault) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vault = v
	if v == nil || len(s.locked) == 0 {
		return nil
	}
	was := s.locked
	s.locked = lockedFields{}
	// open reads the field again when it is still empty; a value entered
	// meanwhile stays.
	open := func(aad string, p *string) (err error) {
		if kept := was[aad]; kept.Sealed() && *p == "" {
			*p, err = s.openField(v, aad, kept)
		}
		return err
	}
	var first error
	for i := range s.index.Subscriptions {
		e := &s.index.Subscriptions[i]
		if err := open(profileURLAAD(e.ID), &e.URL); err != nil && first == nil {
			first = fmt.Errorf(i18n.T("订阅索引 %s 解密失败：%w"), indexFile, err)
		}
	}
	for i := range s.manualNodes {
		n := &s.manualNodes[i]
		for _, f := range manualNodeSecretFields(n) {
			if err := open(manualNodeFieldAAD(n.ID, f.name), f.ptr); err != nil && first == nil {
				first = fmt.Errorf(i18n.T("手动节点 %s 解密失败：%w"), manualNodesFile, err)
			}
		}
	}
	return first
}

// openIndexEntries returns the entries read from the disk with their links
// opened. Those that cannot be opened are left empty and kept in s.locked; it
// also returns the first error.
func (s *store) openIndexEntries(disk []diskEntry) ([]indexEntry, error) {
	var first error
	out := make([]indexEntry, len(disk))
	for i, d := range disk {
		e := d.indexEntry
		var err error
		if e.URL, err = s.openField(s.vault, profileURLAAD(e.ID), d.URL); err != nil && first == nil {
			first = err
		}
		out[i] = e
	}
	return out, first
}

func (s *store) sealIndexEntries(entries []indexEntry) ([]diskEntry, error) {
	out := make([]diskEntry, len(entries))
	for i, e := range entries {
		var err error
		out[i].indexEntry = e
		if out[i].URL, err = s.sealField(profileURLAAD(e.ID), e.URL); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// openManualNodes is openIndexEntries for the credentials of the nodes.
func (s *store) openManualNodes(disk []diskNode) ([]model.ManualNode, error) {
	var first error
	out := make([]model.ManualNode, len(disk))
	for i := range disk {
		n, stored := disk[i].ManualNode, disk[i].stored()
		for j, f := range manualNodeSecretFields(&n) {
			var err error
			if *f.ptr, err = s.openField(s.vault, manualNodeFieldAAD(n.ID, f.name), *stored[j]); err != nil && first == nil {
				first = err
			}
		}
		out[i] = n
	}
	return out, first
}

func (s *store) sealManualNodes(nodes []model.ManualNode) ([]diskNode, error) {
	out := make([]diskNode, len(nodes))
	for i, n := range nodes {
		out[i].ManualNode = n
		stored := out[i].stored()
		for j, f := range manualNodeSecretFields(&n) {
			var err error
			if *stored[j], err = s.sealField(manualNodeFieldAAD(n.ID, f.name), *f.ptr); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func openAggregateSpec(v *Vault, id string, disk diskSpec) (model.AggregateSpec, error) {
	aad := aggregateSourceAAD(id)
	spec := disk.AggregateSpec
	if disk.Sources != nil {
		spec.Sources = make([]model.AggregateSource, len(disk.Sources))
	}
	for i := range disk.Sources {
		d := &disk.Sources[i]
		for _, f := range d.secrets() {
			var err error
			if *f.plain, err = v.OpenString(aad, *f.disk); err != nil {
				return model.AggregateSpec{}, err
			}
		}
		spec.Sources[i] = d.AggregateSource
	}
	return spec, nil
}

func sealAggregateSpec(v *Vault, id string, spec model.AggregateSpec) (diskSpec, error) {
	aad := aggregateSourceAAD(id)
	disk := diskSpec{AggregateSpec: spec}
	if spec.Sources != nil {
		disk.Sources = make([]diskSource, len(spec.Sources))
	}
	for i := range disk.Sources {
		d := &disk.Sources[i]
		d.AggregateSource = spec.Sources[i]
		for _, f := range d.secrets() {
			var err error
			if *f.disk, err = v.SealString(aad, *f.plain); err != nil {
				return diskSpec{}, err
			}
		}
	}
	return disk, nil
}

func (s *store) load() error {
	data, err := os.ReadFile(filepath.Join(s.dir, indexFile))
	var index diskIndex
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &index); err != nil {
				return fmt.Errorf(i18n.T("订阅索引 %s 已损坏：%w"), indexFile, err)
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return fmt.Errorf(i18n.T("无法读取订阅索引：%w"), err)
	}
	s.index.Current = index.Current
	// Without a vault this is not an error: the key may come (setVault).
	if s.index.Subscriptions, err = s.openIndexEntries(index.Subscriptions); err != nil && s.vault != nil {
		return fmt.Errorf(i18n.T("订阅索引 %s 解密失败：%w"), indexFile, err)
	}
	// A dangling current pointer is cleared rather than reported.
	if s.index.Current != "" && s.find(s.index.Current) < 0 {
		s.index.Current = ""
	}

	data, err = os.ReadFile(filepath.Join(s.dir, customRulesFile))
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &s.rules); err != nil {
				return fmt.Errorf(i18n.T("自定义规则 %s 已损坏：%w"), customRulesFile, err)
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return fmt.Errorf(i18n.T("无法读取自定义规则：%w"), err)
	}
	if s.rules == nil {
		s.rules = []model.CustomRule{}
	}

	if err := s.loadManualNodes(); err != nil {
		return err
	}

	data, err = os.ReadFile(filepath.Join(s.dir, proxyChainsFile))
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &s.chains); err != nil {
				return fmt.Errorf(i18n.T("链式代理 %s 已损坏：%w"), proxyChainsFile, err)
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return fmt.Errorf(i18n.T("无法读取链式代理：%w"), err)
	}
	if s.chains == nil {
		s.chains = []model.ProxyChain{}
	}
	return s.loadOverrides()
}

func (s *store) loadManualNodes() error {
	data, err := os.ReadFile(filepath.Join(s.dir, manualNodesFile))
	var disk []diskNode
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &disk); err != nil {
				return fmt.Errorf(i18n.T("手动节点 %s 已损坏：%w"), manualNodesFile, err)
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return fmt.Errorf(i18n.T("无法读取手动节点：%w"), err)
	}
	if s.manualNodes, err = s.openManualNodes(disk); err != nil && s.vault != nil {
		return fmt.Errorf(i18n.T("手动节点 %s 解密失败：%w"), manualNodesFile, err)
	}
	return nil
}

// find returns the index position of id, -1 if absent. Caller holds mu.
func (s *store) find(id string) int {
	for i, e := range s.index.Subscriptions {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// newID returns a short random hex ID not present in taken.
func newID(taken func(string) bool) string {
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic("profile: crypto/rand failed: " + err.Error())
		}
		id := hex.EncodeToString(b[:])
		if !taken(id) {
			return id
		}
	}
}

// AssignNodeIDs gives those of nodes that have no ID one, as storing them does.
func AssignNodeIDs(nodes []model.ManualNode) {
	assignIDs(nodes, func(n *model.ManualNode) *string { return &n.ID })
}

// AssignChainIDs is AssignNodeIDs for chains.
func AssignChainIDs(chains []model.ProxyChain) {
	assignIDs(chains, func(c *model.ProxyChain) *string { return &c.ID })
}

func assignIDs[T any](list []T, id func(*T) *string) {
	taken := map[string]bool{}
	for i := range list {
		taken[*id(&list[i])] = true
	}
	for i := range list {
		if p := id(&list[i]); *p == "" {
			*p = newID(func(id string) bool { return taken[id] })
			taken[*p] = true
		}
	}
}

// validID accepts IDs we generated (lowercase hex) and rejects anything
// that could escape the directory.
func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// atomicWrite writes data to path atomically and durably (fsx.WriteFile).
// The file ends up 0600.
func atomicWrite(path string, data []byte) error {
	if err := fsx.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("无法保存 %s：%w"), filepath.Base(path), err)
	}
	return nil
}

func (s *store) saveIndex() error {
	entries, err := s.sealIndexEntries(s.index.Subscriptions)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(diskIndex{Current: s.index.Current, Subscriptions: entries}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.dir, indexFile), append(data, '\n'))
}

func (s *store) saveRules() error {
	data, err := json.MarshalIndent(s.rules, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.dir, customRulesFile), append(data, '\n'))
}

func (s *store) saveManualNodes() error {
	disk, err := s.sealManualNodes(s.manualNodes)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.dir, manualNodesFile), append(data, '\n'))
}

func (s *store) contentPath(id string) string {
	return filepath.Join(s.dir, profilesDir, id+".yaml")
}

// aggregatePath is where an aggregate subscription's spec is kept, next
// to its generated content.
func (s *store) aggregatePath(id string) string {
	return filepath.Join(s.dir, profilesDir, id+".aggregate.json")
}

func (s *store) aggregateSpec(id string) (model.AggregateSpec, bool) {
	if !validID(id) {
		return model.AggregateSpec{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.aggregatePath(id))
	if err != nil {
		return model.AggregateSpec{}, false
	}
	spec, err := s.decodeAggregateSpec(id, data)
	if err != nil {
		return model.AggregateSpec{}, false
	}
	return UpgradeAggregateSpec(spec), true
}

// decodeAggregateSpec reads the spec file of aggregate id with its sealed
// sources opened.
func (s *store) decodeAggregateSpec(id string, data []byte) (model.AggregateSpec, error) {
	var disk diskSpec
	if err := json.Unmarshal(data, &disk); err != nil {
		return model.AggregateSpec{}, err
	}
	return openAggregateSpec(s.vault, id, disk)
}

// aggregateTemplates reads the user's aggregate templates (我的模板).
func (s *store) aggregateTemplates() ([]model.AggregateTemplate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(filepath.Join(s.dir, aggTemplatesFile))
	if errors.Is(err, os.ErrNotExist) {
		return []model.AggregateTemplate{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []model.AggregateTemplate
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf(i18n.T("聚合模板 %s 已损坏：%w"), aggTemplatesFile, err)
	}
	for i := range out {
		out[i].Spec = UpgradeAggregateSpec(out[i].Spec)
	}
	return out, nil
}

func (s *store) setAggregateTemplates(list []model.AggregateTemplate) error {
	if list == nil {
		list = []model.AggregateTemplate{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return atomicWrite(filepath.Join(s.dir, aggTemplatesFile), append(data, '\n'))
}

func (s *store) setAggregateSpec(id string, spec model.AggregateSpec) error {
	if !validID(id) {
		return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.find(id) < 0 {
		return fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
	}
	if s.aggregateLocked(id) {
		return ErrVaultLocked // never written over: nobody has seen what is there
	}
	return s.writeAggregateSpec(id, spec)
}

// writeAggregateSpec stores spec; mu held.
func (s *store) writeAggregateSpec(id string, spec model.AggregateSpec) error {
	disk, err := sealAggregateSpec(s.vault, id, spec)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(s.aggregatePath(id), append(data, '\n'))
}

func (s *store) overridePath(key string) string {
	return filepath.Join(s.dir, overridesDir, key+".yaml")
}

func (s *store) list() []model.Subscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Subscription, len(s.index.Subscriptions))
	for i, e := range s.index.Subscriptions {
		out[i] = e.toModel(s.index.Current)
	}
	return out
}

func (s *store) get(id string) (model.Subscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i := s.find(id)
	if i < 0 {
		return model.Subscription{}, false
	}
	return s.index.Subscriptions[i].toModel(s.index.Current), true
}

func (s *store) current() (model.Subscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.index.Current == "" {
		return model.Subscription{}, false
	}
	i := s.find(s.index.Current)
	if i < 0 {
		return model.Subscription{}, false
	}
	return s.index.Subscriptions[i].toModel(s.index.Current), true
}

func (s *store) setCurrent(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" && s.find(id) < 0 {
		return fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
	}
	old := s.index.Current
	s.index.Current = id
	if err := s.saveIndex(); err != nil {
		s.index.Current = old
		return err
	}
	return nil
}

func (s *store) put(sub model.Subscription) (model.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub.ID == "" {
		sub.ID = newID(func(id string) bool { return s.find(id) >= 0 })
	} else if !validID(sub.ID) {
		return sub, fmt.Errorf(i18n.T("订阅 ID 无效：%q"), sub.ID)
	}
	entry := toEntry(sub)
	backup := append([]indexEntry(nil), s.index.Subscriptions...)
	if i := s.find(sub.ID); i >= 0 {
		s.index.Subscriptions[i] = entry
	} else {
		s.index.Subscriptions = append(s.index.Subscriptions, entry)
	}
	if err := s.saveIndex(); err != nil {
		s.index.Subscriptions = backup
		return sub, err
	}
	out := entry.toModel(s.index.Current)
	out.Updating = sub.Updating
	return out, nil
}

func (s *store) update(id string, fn func(*model.Subscription)) (model.Subscription, error) {
	if !validID(id) {
		return model.Subscription{}, fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return model.Subscription{}, fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
	}
	cur := s.index.Subscriptions[i].toModel(s.index.Current)
	if fn != nil {
		fn(&cur)
	}
	cur.ID = id
	entry := toEntry(cur)
	backup := s.index.Subscriptions[i]
	s.index.Subscriptions[i] = entry
	if err := s.saveIndex(); err != nil {
		s.index.Subscriptions[i] = backup
		return model.Subscription{}, err
	}
	out := entry.toModel(s.index.Current)
	out.Updating = cur.Updating
	return out, nil
}

func (s *store) delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return fmt.Errorf(i18n.T("订阅不存在（%s），可能已被删除"), id)
	}
	backup := append([]indexEntry(nil), s.index.Subscriptions...)
	oldCurrent := s.index.Current
	s.index.Subscriptions = append(s.index.Subscriptions[:i:i], s.index.Subscriptions[i+1:]...)
	if s.index.Current == id {
		s.index.Current = ""
	}
	if err := s.saveIndex(); err != nil {
		s.index.Subscriptions = backup
		s.index.Current = oldCurrent
		return err
	}
	// The index is authoritative; leftover files are harmless, so errors
	// removing them are ignored.
	_ = os.Remove(s.contentPath(id))
	_ = os.Remove(s.aggregatePath(id))
	_ = os.Remove(s.overridePath(id))
	// The subscription's own (legacy) override entry goes with it.
	if i := s.findOverride(id); i >= 0 {
		s.ovs = append(s.ovs[:i:i], s.ovs[i+1:]...)
		_ = s.saveOverrides()
	}
	return nil
}

func (s *store) content(id string) ([]byte, error) {
	if !validID(id) {
		return nil, fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.contentPath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New(i18n.T("订阅内容尚未下载，请先更新订阅"))
		}
		return nil, fmt.Errorf(i18n.T("无法读取订阅内容：%w"), err)
	}
	return data, nil
}

func (s *store) setContent(id string, data []byte) error {
	if !validID(id) {
		return fmt.Errorf(i18n.T("订阅 ID 无效：%q"), id)
	}
	// The (large) content is written and synced outside the lock; only the
	// rename happens under it, so readers never wait for the disk.
	path := s.contentPath(id)
	f, err := fsx.CreateTemp(path, 0o600)
	if err != nil {
		return fmt.Errorf(i18n.T("无法写入 %s：%w"), filepath.Base(path), err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return fmt.Errorf(i18n.T("无法写入 %s：%w"), filepath.Base(path), err)
	}
	if err := fsx.Sync(f); err != nil {
		f.Close()
		os.Remove(f.Name())
		return fmt.Errorf(i18n.T("无法写入 %s：%w"), filepath.Base(path), err)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return fmt.Errorf(i18n.T("无法写入 %s：%w"), filepath.Base(path), err)
	}
	s.mu.Lock()
	err = fsx.Rename(f.Name(), path) // retries while Windows reports the file busy
	s.mu.Unlock()
	if err != nil {
		os.Remove(f.Name())
		return fmt.Errorf(i18n.T("无法保存 %s：%w"), filepath.Base(path), err)
	}
	fsx.SyncDir(filepath.Dir(path))
	return nil
}

func validOverrideKey(key string) bool {
	return key == overrideGlobal || validID(key)
}

// override and setOverride are the legacy single-text accessors, now views
// of the override list (overrides.go).
func (s *store) override(key string) string { return s.legacyOverride(key) }
func (s *store) setOverride(key, typ, text string) error {
	return s.setLegacyOverride(key, typ, text)
}

func (s *store) customRules() []model.CustomRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.CustomRule{}, s.rules...)
}

func (s *store) setCustomRules(r []model.CustomRule) ([]model.CustomRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.CustomRule, len(r))
	copy(out, r)
	assignIDs(out, func(c *model.CustomRule) *string { return &c.ID })
	backup := s.rules
	s.rules = out
	if err := s.saveRules(); err != nil {
		s.rules = backup
		return nil, err
	}
	return append([]model.CustomRule{}, out...), nil
}

func (s *store) manualNodesList() []model.ManualNode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return model.CloneManualNodes(s.manualNodes)
}

func (s *store) setManualNodes(nodes []model.ManualNode) ([]model.ManualNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := model.CloneManualNodes(nodes)
	if out == nil {
		out = []model.ManualNode{}
	}
	AssignNodeIDs(out)
	backup := s.manualNodes
	s.manualNodes = out
	if err := s.saveManualNodes(); err != nil {
		s.manualNodes = backup
		return nil, err
	}
	return model.CloneManualNodes(out), nil
}

func (s *store) proxyChainsList() []model.ProxyChain {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return model.CloneProxyChains(s.chains)
}

// setProxyChains replaces the chains, assigning IDs to the ones without.
func (s *store) setProxyChains(chains []model.ProxyChain) ([]model.ProxyChain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := model.CloneProxyChains(chains)
	if out == nil {
		out = []model.ProxyChain{}
	}
	AssignChainIDs(out)
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := atomicWrite(filepath.Join(s.dir, proxyChainsFile), append(data, '\n')); err != nil {
		return nil, err
	}
	s.chains = out
	return model.CloneProxyChains(out), nil
}
