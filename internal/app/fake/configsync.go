package fake

import (
	"errors"
	"path/filepath"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// Configuration sync: the fake keeps the setting and a status; the
// folder is never touched.

// SyncTest lets view tests shape the sync answers.
type SyncTest struct {
	NeedChoice   bool                    // SetConfigSync / SyncConfigNow without a choice returns app.ErrConfigSyncChoice
	Choices      []string                // the choices SetConfigSync received
	Status       *model.ConfigSyncStatus // returned by ConfigSyncStatus when set
	Resolved     []string                // ResolveConfigConflict calls, "name:copy" or "name:file"
	Passphrase   string                  // the right passphrase for UnlockSync / ImportConfigFile ("" = any)
	Calls        []string                // SetSyncPassphrase / UnlockSync / ForgetSyncPassphrase / SetConfigSyncAuto / SyncConfigNow / ImportConfigFile / ConfirmSyncFile calls
	ImportLocked bool                    // ImportConfigFile with empty passphrase returns app.ErrSyncPassphraseRequired
	ImportPaths  []string                // paths passed to ImportConfigFile
}

// Sync is the fake's SyncTest (guarded by the fake's lock: set it before use).
func (f *Fake) Sync() *SyncTest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.syncTest == nil {
		f.syncTest = &SyncTest{}
	}
	return f.syncTest
}

func (f *Fake) ConfigSyncStatus() model.ConfigSyncStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.syncTest != nil && f.syncTest.Status != nil {
		return *f.syncTest.Status
	}
	st := model.ConfigSyncStatus{State: model.SyncStateOff, Mode: f.set.Sync.Mode, AutoSync: !f.set.Sync.Manual}
	switch f.set.Sync.Mode {
	case model.SyncICloud:
		st.Dir = "/Users/demo/Library/Mobile Documents/com~apple~CloudDocs/Lanflow"
	case model.SyncFolder:
		st.Dir = f.set.Sync.Dir
	}
	if st.Dir != "" {
		st.Path, st.State = filepath.Join(st.Dir, "lanflow.yaml"), model.SyncStateOK
		if n := f.locked.newKeyFor(); n > 0 {
			st.State, st.Paused, st.NewKeyBackups = model.SyncStateError, true, n
			st.Error = "配置同步已暂停：本机的加密密钥不见了。请先新建密钥。"
		}
	}
	return st
}

// LookForICloud: the status of the fake needs no looking.
func (f *Fake) LookForICloud() {}

func (f *Fake) SetConfigSync(mode, dir, choice string) error {
	return f.do(func() error {
		if f.syncTest != nil {
			f.syncTest.Choices = append(f.syncTest.Choices, choice)
			if f.syncTest.NeedChoice && choice == "" && mode != model.SyncOff {
				return app.ErrConfigSyncChoice
			}
		}
		manual := f.set.Sync.Manual
		switch mode {
		case model.SyncOff:
			dir, manual = "", false
		case model.SyncICloud:
			dir = ""
		case model.SyncFolder:
			if dir == "" {
				return errors.New("请选择同步文件夹。")
			}
		}
		f.set.Sync = model.ConfigSyncSettings{Mode: mode, Dir: dir, Manual: manual}
		return nil
	}, app.TopicSettings)
}

func (f *Fake) SetConfigSyncAuto(auto bool) error {
	return f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		if auto {
			f.syncTest.Calls = append(f.syncTest.Calls, "auto:on")
		} else {
			f.syncTest.Calls = append(f.syncTest.Calls, "auto:off")
		}
		f.set.Sync.Manual = !auto
		if f.syncTest.Status != nil {
			f.syncTest.Status.AutoSync = auto
		}
		return nil
	}, app.TopicSettings)
}

func (f *Fake) SyncConfigNow(direction string) (model.ConfigSyncResult, error) {
	var res model.ConfigSyncResult
	err := f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "sync:"+direction)
		if f.syncTest.NeedChoice && direction == model.SyncDirBoth {
			return app.ErrConfigSyncChoice
		}
		switch direction {
		case model.SyncDirPush:
			res = model.ConfigSyncResult{Action: "pushed", Summary: "已将本机配置上传到同步文件"}
		case model.SyncDirPull:
			res = model.ConfigSyncResult{Action: "pulled", Summary: "已从同步文件加载配置"}
		default:
			res = model.ConfigSyncResult{Action: "unchanged", Summary: "本地配置与同步文件已一致"}
		}
		if f.syncTest.Status != nil {
			f.syncTest.Status.PendingLocal = false
		}
		return nil
	}, app.TopicSettings)
	return res, err
}

func (f *Fake) ImportConfigFile(path, passphrase string) (model.ConfigApplyResult, error) {
	var res model.ConfigApplyResult
	err := f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "import")
		f.syncTest.ImportPaths = append(f.syncTest.ImportPaths, path)
		if f.syncTest.ImportLocked {
			if passphrase == "" {
				return app.ErrSyncPassphraseRequired
			}
			if f.syncTest.Passphrase != "" && passphrase != f.syncTest.Passphrase {
				return syncfile.ErrWrongPassphrase
			}
		}
		res = model.ConfigApplyResult{Applied: true, Summary: "已导入设置和订阅"}
		return nil
	}, app.TopicSettings)
	return res, err
}

func (f *Fake) ResolveConfigConflict(name string, keepCopy bool) error {
	return f.do(func() error {
		if f.syncTest == nil {
			return errors.New("配置同步未开启。")
		}
		which := "file"
		if keepCopy {
			which = "copy"
		}
		f.syncTest.Resolved = append(f.syncTest.Resolved, name+":"+which)
		return nil
	}, app.TopicSettings)
}

func (f *Fake) ApplyConfigFile(path string, dryRun bool) (model.ConfigApplyResult, error) {
	if path == "" {
		return model.ConfigApplyResult{}, errors.New("配置同步未开启，请指定要加载的文件。")
	}
	return model.ConfigApplyResult{Summary: "文件与本机配置一致，没有需要加载的内容。"}, nil
}

func (f *Fake) SetSyncPassphrase(passphrase string) error {
	return f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		if passphrase == "" {
			f.syncTest.Calls = append(f.syncTest.Calls, "off")
			if f.syncTest.Status != nil {
				f.syncTest.Status.Encrypted, f.syncTest.Status.Locked = false, false
			}
			return nil
		}
		if len([]rune(passphrase)) < syncfile.MinPassphraseLen {
			return syncfile.ErrShortPassphrase
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "set")
		if f.syncTest.Status != nil {
			f.syncTest.Status.Encrypted, f.syncTest.Status.Locked = true, false
		}
		return nil
	}, app.TopicSettings)
}

// ConfirmSyncFile loads the pending change of SyncTest.Status when hash
// is its Pending.Hash; otherwise app.ErrSyncPendingChanged.
func (f *Fake) ConfirmSyncFile(hash string) (model.ConfigApplyResult, error) {
	var res model.ConfigApplyResult
	err := f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "confirm:"+hash)
		st := f.syncTest.Status
		if st == nil || st.Pending == nil || hash == "" || st.Pending.Hash != hash {
			return app.ErrSyncPendingChanged
		}
		res = model.ConfigApplyResult{Applied: len(st.Pending.Changed) > 0, Changed: append([]string(nil), st.Pending.Changed...), Summary: st.Pending.Summary}
		st.Pending, st.State = nil, model.SyncStateOK
		return nil
	}, app.TopicSettings)
	return res, err
}

func (f *Fake) UnlockSync(passphrase string) error {
	return f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "unlock")
		if f.syncTest.Passphrase != "" && passphrase != f.syncTest.Passphrase {
			return syncfile.ErrWrongPassphrase
		}
		if f.syncTest.Status != nil {
			f.syncTest.Status.Locked, f.syncTest.Status.PassphraseChanged, f.syncTest.Status.LockedSecrets = false, false, 0
		}
		return nil
	}, app.TopicSettings)
}

func (f *Fake) ForgetSyncPassphrase() error {
	return f.do(func() error {
		if f.syncTest == nil {
			f.syncTest = &SyncTest{}
		}
		f.syncTest.Calls = append(f.syncTest.Calls, "forget")
		if f.syncTest.Status != nil && f.syncTest.Status.Encrypted {
			f.syncTest.Status.Locked = true
		}
		return nil
	}, app.TopicSettings)
}
