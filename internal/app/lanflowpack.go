package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// The .lanflow export pack (specs/data-bundle-sync §3): lanflow.yaml as
// ExportSettings writes it and the data items as plaintext JSON in a zip
// (syncfile.PackLanflow), the whole zip sealed with an export passphrase
// (syncfile.SealBackupEnvelope) unless the user chose a plaintext export.
// The items are not sealed with the data key, so a device without the
// sync passphrase can import the pack. An import is planned like a data
// bundle sync, without a base (a two-way comparison), and applied only as
// confirmed; lanflow.yaml goes through ImportSettings' merge.

// maxPackFile bounds the .lanflow file read: the zip's limit, base64 in
// the envelope, and room for the headers.
const maxPackFile = syncfile.MaxDataTotalSize*3/2 + 16<<20

// ExportLanflowPack implements API.ExportLanflowPack.
func (s *Service) ExportLanflowPack(path, passphrase string, includeSecrets bool) (err error) {
	defer func() { s.logOp("export lanflow pack", err) }()
	if strings.TrimSpace(path) == "" {
		return errors.New(i18n.T("没有选择保存位置。"))
	}
	bs, err := s.bundleStore()
	if err != nil {
		return err
	}
	if err := s.configLocked(); err != nil {
		return err
	}
	// Link subscriptions' content is left out: an import gives the links
	// new IDs (ImportSettings), so the content would not find them.
	if ls, ok := s.d.store.(lockedStore); ok && ls.Locked().Aggregates {
		return s.whyLocked() // the pack holds the aggregates' sources
	}
	items, err := bs.BundleItems(false)
	if err != nil {
		return err
	}
	pack := make([]syncfile.PackItem, 0, len(items))
	for _, it := range items {
		kind := syncfile.DataKind(it.Kind)
		if _, _, ok := syncfile.ParseDataKey(syncfile.DataKey(kind, it.ID)); !ok {
			continue
		}
		if len(it.Plain) > syncfile.MaxDataItemSize {
			s.alog.Warnf("export lanflow pack: item %s/%s is over the size limit; left out", it.Kind, it.ID)
			continue
		}
		pack = append(pack, syncfile.PackItem{Kind: kind, ID: it.ID, Plain: it.Plain})
	}
	data, err := syncfile.PackLanflow(s.encodeExport(includeSecrets), pack)
	if err != nil {
		return err
	}
	if passphrase != "" {
		key, salt, err := syncfile.NewBackupMasterKey(passphrase)
		if err != nil {
			return err
		}
		data, err = syncfile.SealBackupEnvelope(data, key, salt)
		clear(key)
		if err != nil {
			return err
		}
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("写入 %s 失败：%v"), path, err)
	}
	return nil
}

// readPackFile reads a .lanflow file and opens its envelope.
func readPackFile(path, passphrase string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("读取文件失败：%v"), err)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPackFile+1))
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("读取文件失败：%v"), err)
	}
	if len(data) > maxPackFile {
		return nil, syncfile.ErrDataTooLarge
	}
	if !syncfile.IsBackupEnvelope(data) {
		return data, nil // a plaintext export
	}
	if passphrase == "" {
		return nil, syncfile.ErrBackupPassphraseRequired
	}
	return syncfile.OpenBackupEnvelopeWithPassphrase(data, passphrase)
}

// ImportLanflowPackPlan implements API.ImportLanflowPackPlan.
func (s *Service) ImportLanflowPackPlan(path, passphrase string) (plan model.DataPlan, err error) {
	defer func() { s.logOp("import lanflow pack plan "+filepath.Base(path), err) }()
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	bs, err := s.bundleStore()
	if err != nil {
		return plan, err
	}
	data, err := readPackFile(path, passphrase)
	if err != nil {
		return plan, err
	}
	yaml, items, err := syncfile.UnpackLanflow(data)
	if err != nil {
		return plan, err
	}
	if _, _, err := s.parseImport(yaml); err != nil {
		return plan, err
	}
	macKey := make([]byte, 32)
	if _, err := rand.Read(macKey); err != nil {
		return plan, err
	}
	remote := make(map[string][]byte, len(items))
	remoteSide := make(map[string]syncfile.DataSide, len(items))
	includeContent := false
	for _, it := range items {
		k := syncfile.DataKey(it.Kind, it.ID)
		remote[k] = it.Plain
		remoteSide[k] = syncfile.DataSide{MAC: syncfile.DataItemMAC(macKey, it.Kind, it.ID, it.Plain), Present: true, Size: int64(len(it.Plain))}
		includeContent = includeContent || it.Kind == syncfile.DataContent
	}
	local, localSide, err := collectLocal(bs, includeContent, macKey)
	if err != nil {
		return plan, s.itemsError(err)
	}
	snap := &dataSnap{includeContent: includeContent, localSide: localSide, remoteSide: remoteSide}
	var planItems []syncfile.DataPlanItem
	for _, it := range syncfile.PlanData(localSide, remoteSide, nil) {
		if it.State == syncfile.DataLocalOnly {
			continue // only here: the import leaves it alone
		}
		planItems = append(planItems, it)
	}
	rec := &dataPlanRec{target: model.DataTargetPack, fp: snap.fingerprint(), items: planItems,
		pack: true, yaml: yaml, macKey: macKey, remote: remote, includeContent: includeContent}
	s.savePlan(rec)
	return s.modelPlan(rec, local, remote, nil), nil
}

// ImportLanflowPackApply implements API.ImportLanflowPackApply: the data
// items as chosen (rolled back on failure), then lanflow.yaml through
// ImportSettings' merge, whose failures are listed in Errors.
func (s *Service) ImportLanflowPackApply(planID string, choices map[string]string) (res model.DataApplyResult, err error) {
	defer func() { s.logOp("import lanflow pack apply", err) }()
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	rec, err := s.lookupPlan(planID, true)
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
	local, localSide, err := collectLocal(bs, rec.includeContent, rec.macKey)
	if err != nil {
		return res, s.itemsError(err)
	}
	remoteSide := make(map[string]syncfile.DataSide, len(rec.remote))
	for k, plain := range rec.remote {
		kind, id, _ := syncfile.ParseDataKey(k)
		remoteSide[k] = syncfile.DataSide{MAC: syncfile.DataItemMAC(rec.macKey, kind, id, plain), Present: true, Size: int64(len(plain))}
	}
	if err := s.needKey(); err != nil {
		return res, err // the plan stays
	}
	s.dropDataPlan(planID)
	snap := &dataSnap{includeContent: rec.includeContent, localSide: localSide, remoteSide: remoteSide}
	if snap.fingerprint() != rec.fp {
		return res, ErrDataPlanStale
	}

	a := s.newApplier(bs, local, remoteSide)
	for i, it := range rec.items {
		a.planPack(rec, local, it, chosen[i])
	}
	if err := a.backup(nil); err != nil {
		return a.res, err
	}
	if err := s.applyPackLocal(a); err != nil {
		return a.res, err
	}
	if _, err := s.mergeSettings(syncfile.FileName, rec.yaml, true); err != nil {
		a.res.Errors = append(a.res.Errors, err.Error())
	}
	return a.res, nil
}

// applyPackLocal makes the local changes of an import under opMu.
func (s *Service) applyPackLocal(a *dataApplier) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if _, err := a.applyLocal(); err != nil {
		s.refreshStore(TopicSubs)
		return fmt.Errorf(i18n.T("应用到本机失败，已恢复原状：%w"), err)
	}
	a.afterLocal(false)
	return nil
}

// planPack plans one item of an import with choice c: the pack's copy is
// written here (useRemote), or stored as a copy (keepBoth); keepLocal
// leaves this machine's item as it is.
func (a *dataApplier) planPack(rec *dataPlanRec, local map[string]profile.BundleItem, it syncfile.DataPlanItem, c syncfile.DataChoice) {
	rk := it.Kind
	if it.RemoteKind != "" {
		rk = it.RemoteKind
	}
	plain := rec.remote[syncfile.DataKey(rk, it.ID)]
	name := dataItemName(rk, plain)
	if l, ok := local[it.Key()]; ok && l.Name != "" {
		name = l.Name
	}
	if name == "" {
		name = it.ID
	}
	switch {
	case it.State == syncfile.DataSame:
		return
	case c == syncfile.DataSkip:
		a.res.Skipped++
		return
	case c == syncfile.DataUseRemote:
		if why := a.guardApply(rk, it.ID, name); why != "" {
			a.res.Skipped++
			a.res.Errors = append(a.res.Errors, why)
			return
		}
		a.useItem(rk, it.ID, plain, false)
	case c == syncfile.DataKeepBoth:
		a.useItem(rk, it.ID, plain, true)
	}
	a.res.Applied++
}
