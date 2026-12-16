package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"lanflow/internal/i18n"
	"lanflow/internal/syncfile"
)

// The data bundle when the sync passphrase changes (specs/data-bundle-sync
// §3 修改或关闭同步口令). Its key is derived from the sync key, so:
//
//   - a new passphrase seals every item file of data/ again under the new
//     data key and rewrites the manifest (the next generation, the new keyCheck
//     and MACs); the base of this machine (data-sync-state.json) moves to
//     the new MACs, so the next plan here compares as before;
//   - turning the passphrase off leaves data/ in place and marks the
//     manifest disabled (the next generation): the bundle cannot be kept in the
//     clear, and its files are kept until the user clears them.
//
// Everything is read and opened before anything changes: a bundle that is
// not complete here (placeholders, files still arriving) refuses the
// change with ErrDataIncomplete, as do a damaged item and a manifest this
// build cannot rewrite. The files are written before the new key is
// saved, and put back when saving it fails. A bundle already under
// another key (keyCheck does not match), or already disabled, is left as
// it is. SetSyncPassphrase holds dbs.runMu before cs.runMu, so no plan or
// apply of the bundle runs meanwhile.

// dataReseal is the data bundle of the sync folder as read before a
// passphrase change.
type dataReseal struct {
	s    *Service
	dir  string // the sync folder's data/
	m    syncfile.DataManifest
	raw  []byte            // the manifest file
	key  []byte            // the data key of the current passphrase (nil when turning off)
	file map[string][]byte // item key → its .lfd file
	open map[string][]byte // item key → its plaintext

	// signKey signs the disabled manifest when turning off: the data key
	// of the current passphrase, when the manifest is under it (nil
	// otherwise: then it is written without a MAC).
	signKey []byte

	written []string          // item keys written by reseal
	macs    map[string]string // old MAC → new MAC, after reseal
	gen     int               // the manifest's generation before
	next    int               // the generation written: past the manifest's and this machine's (decision 15)
}

// prepareDataReseal reads the bundle of the sync folder dir for a
// passphrase change; syncKey is the key of the current passphrase, nil
// when turning it off. Nil without error: there is nothing to change.
func (s *Service) prepareDataReseal(dir string, syncKey []byte, off bool) (*dataReseal, error) {
	base := filepath.Join(dir, dataDirName)
	raw, err := s.dataReadFile(filepath.Join(base, dataManifestName))
	switch {
	case errors.Is(err, errDataPlaceholder):
		return nil, ErrDataIncomplete
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf(i18n.T("读取数据包清单失败：%v"), err)
	}
	m, err := syncfile.DecodeDataManifest(raw)
	if err != nil {
		return nil, err
	}
	if m.Disabled {
		return nil, nil
	}
	rs := &dataReseal{s: s, dir: base, m: m, raw: raw, gen: m.Generation, next: max(m.Generation, s.readDataState().Generation) + 1}
	key, err := syncfile.DeriveDataKey(syncKey)
	if off {
		if err == nil && m.CheckKey(key) == nil {
			rs.signKey = key
		}
		return rs, nil
	}
	if err != nil {
		return nil, err
	}
	if m.CheckKey(key) != nil {
		s.alog.Warnf("data bundle: the manifest is under another key; not sealing it again")
		return nil, nil
	}
	rs.key, rs.file, rs.open = key, map[string][]byte{}, map[string][]byte{}
	for _, e := range m.Items {
		if e.Deleted {
			continue
		}
		k := syncfile.DataKey(e.Kind, e.ID)
		f, err := s.dataReadFile(filepath.Join(base, dataItemsDir, dataItemFile(e.Kind, e.ID)))
		switch {
		case errors.Is(err, errDataPlaceholder), errors.Is(err, os.ErrNotExist):
			return nil, ErrDataIncomplete
		case err != nil:
			return nil, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
		case dataSHA(f) != e.FileSha256:
			return nil, ErrDataIncomplete
		}
		plain, err := syncfile.OpenDataItem(key, e.Kind, e.ID, f)
		if err == nil && syncfile.DataItemMAC(key, e.Kind, e.ID, plain) != e.MAC {
			err = syncfile.ErrDataItemDamaged
		}
		if err != nil {
			s.alog.Warnf("data bundle: item %s: %v", k, err)
			return nil, err
		}
		rs.file[k], rs.open[k] = f, plain
	}
	return rs, nil
}

// stamp makes m the next generation, written now by this machine.
func (rs *dataReseal) stamp(m *syncfile.DataManifest) {
	m.Generation = rs.next
	m.WrittenAt = rs.s.d.now()
	m.Device, _ = os.Hostname()
}

// reseal writes every item file sealed under the data key of syncKey,
// then the manifest. On a failure it puts the old files back.
func (rs *dataReseal) reseal(syncKey []byte) error {
	key, err := syncfile.DeriveDataKey(syncKey)
	if err != nil {
		return err
	}
	m := rs.m
	m.Items = make([]syncfile.DataEntry, len(rs.m.Items))
	files := map[string][]byte{}
	macs := map[string]string{}
	for i, e := range rs.m.Items {
		if !e.Deleted {
			k := syncfile.DataKey(e.Kind, e.ID)
			plain := rs.open[k]
			f, err := syncfile.SealDataItem(key, e.Kind, e.ID, plain)
			if err != nil {
				return err
			}
			files[k] = f
			mac := syncfile.DataItemMAC(key, e.Kind, e.ID, plain)
			macs[e.MAC] = mac
			e.FileSha256, e.MAC = dataSHA(f), mac
		}
		m.Items[i] = e
	}
	m.KeyCheck = syncfile.DataKeyCheck(key)
	rs.stamp(&m)
	syncfile.SignDataManifest(&m, key)

	for _, e := range m.Items {
		k := syncfile.DataKey(e.Kind, e.ID)
		f, ok := files[k]
		if !ok {
			continue
		}
		if err := rs.s.dataWriteFile(filepath.Join(rs.dir, dataItemsDir, dataItemFile(e.Kind, e.ID)), f); err != nil {
			rs.restore()
			return fmt.Errorf(i18n.T("写入同步文件夹失败：%v"), err)
		}
		rs.written = append(rs.written, k)
	}
	if err := rs.s.dataWriteFile(filepath.Join(rs.dir, dataManifestName), m.Encode()); err != nil {
		rs.restore()
		return fmt.Errorf(i18n.T("写入数据包清单失败：%v"), err)
	}
	rs.macs = macs
	rs.s.alog.Infof("data bundle: sealed %d items again under the new passphrase (generation %d)", len(files), m.Generation)
	return nil
}

// disable rewrites the manifest marked disabled.
func (rs *dataReseal) disable() error {
	m := rs.m
	m.Disabled = true
	rs.stamp(&m)
	m.MAC = "" // the old one does not cover this manifest
	if rs.signKey != nil {
		syncfile.SignDataManifest(&m, rs.signKey)
	}
	if err := rs.s.dataWriteFile(filepath.Join(rs.dir, dataManifestName), m.Encode()); err != nil {
		return fmt.Errorf(i18n.T("写入数据包清单失败：%v"), err)
	}
	rs.s.alog.Infof("data bundle: disabled with the sync passphrase (generation %d)", m.Generation)
	return nil
}

// restore puts back the item files reseal wrote and the manifest, the
// manifest as it was (its bytes, with the MAC it had: the key is put back
// as well).
func (rs *dataReseal) restore() {
	for _, k := range rs.written {
		kind, id, _ := syncfile.ParseDataKey(k)
		if err := rs.s.dataWriteFile(filepath.Join(rs.dir, dataItemsDir, dataItemFile(kind, id)), rs.file[k]); err != nil {
			rs.s.alog.Errorf("data bundle: put back item %s: %v", k, err)
		}
	}
	rs.written = nil
	if err := rs.s.dataWriteFile(filepath.Join(rs.dir, dataManifestName), rs.raw); err != nil {
		rs.s.alog.Errorf("data bundle: put back the manifest: %v", err)
	}
}

// rebase moves this machine's base to the MACs under the new key. A base
// MAC of this machine's item as it is now, or of the folder's item, maps
// to the new MAC of the same plaintext; any other (both sides changed
// since) stays, still matching neither side.
func (rs *dataReseal) rebase(syncKey []byte) {
	s := rs.s
	if _, err := os.Stat(s.dataStatePath()); err != nil {
		return // no base here yet
	}
	macs := rs.macs
	if bs, err := s.bundleStore(); err == nil {
		key, kerr := syncfile.DeriveDataKey(syncKey)
		items, err := bs.BundleItems(rs.m.Options.IncludeContent)
		if kerr == nil && err == nil {
			for _, it := range items {
				kind := syncfile.DataKind(it.Kind)
				if _, _, ok := syncfile.ParseDataKey(syncfile.DataKey(kind, it.ID)); !ok {
					continue
				}
				macs[syncfile.DataItemMAC(rs.key, kind, it.ID, it.Plain)] = syncfile.DataItemMAC(key, kind, it.ID, it.Plain)
			}
		} else {
			s.alog.Warnf("data bundle: read this machine's items for the base: %v", errors.Join(kerr, err))
		}
	}
	st := s.readDataState()
	for k, v := range st.Items {
		if nv, ok := macs[v]; ok {
			st.Items[k] = nv
		}
	}
	if st.Generation >= rs.gen { // in step with the folder: the new manifest is the one synced
		st.Generation = rs.next
	}
	data, _ := json.Marshal(st)
	if err := writeFileAtomic(s.dataStatePath(), data, 0o600); err != nil {
		s.alog.Warnf("data bundle: %s: %v", dataStateFile, err)
	}
}
