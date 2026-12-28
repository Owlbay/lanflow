package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// The sync folder may be one the system does not let Lanflow read (macOS asks
// for Desktop, Documents, iCloud Drive and more). Reading it again would only
// fail again, so sync stops at the first time. It is read once more only with
// the user there: a folder picked, a sync asked for, the window coming to the
// front, 授权 opening (specs/permission-on-use §1.4, §4).
//
// Both sides may have changed for days by then, so syncPersist.Stopped keeps
// that the folder was stopped, also over a restart, until both were compared
// and something came of it: the same, written, loaded, or waiting for the user.
// Until then the file goes only through resumeSyncLocked, never the way a
// change of the last second does (loadExternal, writeSyncFile). A file iCloud
// has yet to download, or one that cannot be read or opened, leaves it. It is
// the same after waiting for the keychain or a new key (pauseSync), and after a
// write that failed (notWritten).

// syncReadDir is os.ReadDir (a variable for tests).
var syncReadDir = os.ReadDir

func errSyncDenied() error {
	return errors.New(i18n.T("没有权限读取同步文件夹，同步已暂停。"))
}

// syncFolderDenied reports whether dir may not be read, reading it unless it
// was found so before.
func (s *Service) syncFolderDenied(dir string) bool {
	if s.syncDeniedAt(dir) {
		return true
	}
	if _, err := syncReadDir(dir); !errors.Is(err, fs.ErrPermission) {
		return false
	}
	s.cs.mu.Lock()
	s.cs.denied = syncPathKey(dir)
	s.cs.mu.Unlock()
	s.noteStopped(dir)
	s.alog.Warnf("sync folder %s may not be read: sync paused", dir)
	s.lookAtPermission(perm.SyncFolder)
	s.skipped(string(perm.SyncFolder))
	s.em.emit(TopicSettings)
	return true
}

func (s *Service) syncDeniedAt(dir string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return s.cs.denied != "" && s.cs.denied == syncPathKey(dir)
}

// forgetSyncDenied has the folder read again: the user did something about it.
func (s *Service) forgetSyncDenied() {
	s.cs.mu.Lock()
	was := s.cs.denied
	s.cs.denied = ""
	s.cs.mu.Unlock()
	if was != "" {
		s.lookAtPermission(perm.SyncFolder)
		s.em.emit(TopicSettings)
	}
}

// noteStopped records that the folder dir could not be synced. Which one iCloud
// sync uses depends on what can be seen (detectICloudDir), so there it is
// recorded of all of them: once allowed, it may be another.
func (s *Service) noteStopped(dir string) {
	dirs := []string{dir}
	if s.syncSettings().Mode == model.SyncICloud {
		home := s.syncHome()
		dirs = append(dirs, filepath.Join(syncfile.ICloudDrive(home), syncfile.ICloudSubdir), syncfile.ICloudContainerDir(home))
	}
	s.changeSyncState(func() bool {
		changed := false
		for _, d := range dirs {
			key := syncPathKey(filepath.Join(d, syncfile.FileName))
			changed = changed || !s.cs.stopped[key]
			s.cs.stopped[key] = true
		}
		return changed
	})
}

// stoppedAt reports whether the folder of the sync file at path could not be
// read, and it is not known yet what came of both sides meanwhile.
func (s *Service) stoppedAt(path string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.stopped[syncPathKey(path)]
}

// noteResumed records that it is known now, as noteAgreed does.
func (s *Service) noteResumed(path string) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		was := s.cs.stopped[key]
		delete(s.cs.stopped, key)
		return was
	})
}

// resumeSyncLocked takes sync up again with the file at path, whose folder
// could not be read for a while: only this side changed, it is written; only
// the file did, it is loaded when verified, else it waits for the user; both,
// or this side not known, the user is asked (ErrConfigSyncChoice). Without a
// conclusion, as after an error, the folder stays stopped. itself:
// prepared.itself. runMu held.
func (s *Service) resumeSyncLocked(dir, path string, snap syncfile.Snapshot, saves uint64, itself bool) error {
	_, err := s.syncBothLocked(dir, path, snap, saves, false, itself)
	if errors.Is(err, ErrConfigSyncChoice) || s.stoppedAt(path) {
		return err
	}
	s.syncErrorOver()
	return nil
}

// syncErrorOver clears an error of an earlier try, or the wait for iCloud.
func (s *Service) syncErrorOver() {
	s.cs.mu.Lock()
	s.cs.notified = "" // the same one later is told again
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		if st.State != model.SyncStatePending {
			st.State, st.Error, st.ErrorLine = model.SyncStateOK, "", 0
		}
	})
}

// resumeInBackground is resumeSyncLocked for syncStep, with data, what the file
// was just read as: what fails is said once and tried again later.
func (s *Service) resumeInBackground(dir, path string, snap syncfile.Snapshot, data []byte, saves uint64) {
	hash := syncfile.Hash(data)
	if err := s.ensureSealPrimed(path, data); err != nil {
		s.refuseExternal(path, data, hash, &retryError{err: err})
		return
	}
	err := s.resumeSyncLocked(dir, path, snap, saves, true)
	var unwritten *unwrittenError
	if err != nil && !errors.Is(err, ErrConfigSyncChoice) && !errors.As(err, &unwritten) { // that one is told, and tried again
		s.holdExternal(path, hash, data, true, 0)
		s.syncFailed(path, hash, err, 0)
	}
}

// retrySyncDenied reads the folder found denied once more, for a user who may
// have allowed it meanwhile; readable, the background goes on at once
// (resumeInBackground), except in manual mode. Only a folder refused before is
// read: of one not decided on yet, reading has macOS ask.
func (s *Service) retrySyncDenied() {
	s.cs.mu.Lock()
	denied := s.cs.denied != ""
	s.cs.mu.Unlock()
	if !denied {
		return
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	if s.syncSettings().Mode == model.SyncICloud {
		s.rereadICloud()
	}
	if dir := s.syncDir(s.syncSettings()); dir != "" && s.syncDeniedAt(dir) {
		if _, err := syncReadDir(dir); errors.Is(err, fs.ErrPermission) {
			return
		}
	}
	s.cs.mu.Lock()
	s.cs.stepNow = true
	s.cs.mu.Unlock()
	s.forgetSyncDenied() // readable again, or no longer the folder; wakes the loop
}

// syncFolderItem is perm.SyncFolder: the system says nothing of it, only
// reading the folder does. There is nothing to prompt with and no one page of
// the settings; picking the folder again allows it.
type syncFolderItem struct{ s *Service }

func (i syncFolderItem) Query(context.Context) perm.State {
	if dir := i.s.syncDir(i.s.syncSettings()); dir != "" && i.s.syncDeniedAt(dir) {
		return perm.Blocked
	}
	return perm.NotNeeded
}

func (i syncFolderItem) Request(ctx context.Context) (perm.State, error) { return i.Query(ctx), nil }

func (syncFolderItem) OpenSettings(context.Context) error { return nil }
