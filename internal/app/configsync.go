package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// Configuration sync (docs/config-sync.md). With Settings.Sync on, the
// configuration lives in Dir/lanflow.yaml too, a folder that iCloud
// Drive, OneDrive or another program syncs between machines:
//
//   - local changes (TopicSettings / TopicSubs / TopicRules) mark the file
//     dirty; the loop rewrites it once a second at most, and only when its
//     canonical text changed;
//   - the loop polls the folder; a change that has been stable for the
//     debounce time is read, and recognised by its hash when it is the
//     file this machine wrote or already processed;
//   - another change is decoded, planned, checked with `mihomo -t` and
//     loaded (configapply.go); a refused one leaves everything as it was,
//     and the status (and a notice) say why, with the line;
//   - a refused version stays in the folder untouched (held): this machine
//     stops writing the file until that version loads (a failure that
//     depends on this machine — a port in use, an older core — is tried
//     again with a growing pause), another device replaces it, or the user
//     decides (SetConfigSync with SyncUseLocal, ApplyConfigFile). Writing
//     over it would roll the other devices back to this machine's state.
//     A file in a newer format, or sealed in a way this build does not
//     know, is never written over at all (syncfile.Foreign);
//   - an iCloud placeholder (.lanflow.yaml.icloud) asks iCloud to download
//     the file (brctl download) and waits;
//   - conflict copies ("lanflow 2.yaml") are listed for the user to pick
//     from (ResolveConfigConflict); nothing is deleted automatically;
//   - the data bundle beside the file (data/, databundle.go) is synced by
//     its own step, dataSyncStep, independent of the file and of a held
//     version of it (see "data bundle" below).
//
// Lock order: runMu → opMu → settingsMu → mu; cs.mu is a leaf, never held
// across I/O. runMu → davMu → stateMu → cs.mu, and under davMu the locks of the
// secret's slot and of cs.seal. The data step never holds runMu (dbs.runMu → cs.runMu).

const (
	syncPoll          = time.Second
	syncDebounce      = 1500 * time.Millisecond // a change must be this old (and unchanged) before it is read
	syncDownloadRetry = 15 * time.Second        // between iCloud download requests
	syncStateFile     = "sync-state.json"       // last hash per file, so a restart knows what changed meanwhile
	syncBackupDir     = "sync-backups"          // files replaced by an explicit choice

	// A refused version whose failure depends on this machine is loaded
	// again after syncRetryMin, doubling up to syncRetryMax.
	syncRetryMin = time.Minute
	syncRetryMax = time.Hour
	// A version whose composed configuration did not pass the check is
	// loaded again this many times (1, 2 and 4 minutes later: enough for a
	// timeout or a core being replaced), then held like an invalid one.
	syncRetryLimited = 3

	// The file is read and hashed only when its snapshot (size, time)
	// changed since the last read. Two guards against a change the
	// snapshot does not show: a file modified less than syncFreshFile ago
	// is read every step (file systems with coarse timestamps), and every
	// file is read again after syncRecheck.
	syncFreshFile = 3 * time.Second
	syncRecheck   = time.Minute

	// The data bundle (data/): a local change of its items is written
	// this long after the last one; in manual mode the folder is looked
	// at every dataManualPoll (only to count what waits).
	dataLocalDelay = time.Second
	dataManualPoll = 5 * time.Second
)

// ErrSyncHeld is what an operation that must rewrite the sync file says
// while a version this machine refused is still in the folder.
var ErrSyncHeld = i18n.Error("同步文件夹里有一个本机未能加载的版本，本机不会覆盖它。请先解决加载失败的原因，或关闭配置同步后重新开启并选择「用本机配置覆盖文件」。")

// ErrSyncPendingChanged is what ConfirmSyncFile says when the change the
// user looked at is no longer the one waiting: the file changed since, or
// it was loaded or overwritten meanwhile.
var ErrSyncPendingChanged = i18n.Error("同步文件在你查看之后又有了变化，或已不再等待确认。请重新查看后再确认。")

// errSyncForeign is what choosing this machine's configuration says for a
// file this build must not rewrite (syncfile.Foreign).
var errSyncForeign = i18n.Error("同步文件由更新版本的 Lanflow 写入，或使用了本机不支持的加密方式，本机不能覆盖它。请先更新本机的 Lanflow；如确实要弃用这份文件，请先在同步文件夹中手动移走它。")

// heldFile is a version of the sync file this machine refused and that
// is still in the folder. While it is, nothing is written there.
type heldFile struct {
	path, hash string
	foreign    bool      // never to be written over (syncfile.Foreign)
	retryAt    time.Time // when to load it again; zero = the content itself is invalid
	tries      int
	pending    bool // not verified: waits for the user (ConfirmSyncFile), never retried
}

// ErrConfigSyncChoice is what SetConfigSync returns when the folder
// already has a lanflow.yaml that differs from this machine's
// configuration: the user picks model.SyncUseFile or model.SyncUseLocal.
var ErrConfigSyncChoice = i18n.Error("同步文件夹中已有不同的 lanflow.yaml：请选择使用文件中的配置，还是用本机配置覆盖文件。")

// configSyncState is the in-memory state of configuration sync.
type configSyncState struct {
	// secrets replaces Secrets for this service (tests); nil = Secrets.
	secrets SecretStore
	links   linkSecrets // links this run put into the keychain (configsecrets.go)
	// webdavPW is the WebDAV password (backup.go). It lives here, beside
	// secrets, because both go through secretStore.
	webdavPW secretSlot
	origin   webdavOriginState // the WebDAV server confirmed on this machine (backup.go)
	seal     sealState         // secrets sealed with the sync passphrase (configseal.go)

	// test hooks: home replaces the user's home directory, download the
	// iCloud download request, debounce the stable time (0 = syncDebounce).
	home     string
	download func(path string) error
	debounce time.Duration
	paused   atomic.Bool // the loop skips its steps (tests drive syncStep)

	runMu sync.Mutex // one sync step, enable or apply at a time

	// davMu makes one of each: storing the password of the file and noting
	// or clearing that it is due; and storing the one the user entered and
	// clearing it. It is held across the keychain, so nothing that the UI
	// reads takes it, and runMu is never taken under it.
	davMu    sync.Mutex
	davSaves atomic.Uint64 // passwords the user has saved in this run; changed under davMu

	stateMu sync.Mutex // changeSyncState; before mu

	mu          sync.Mutex
	loaded      bool                // persisted hashes read
	dirty       bool                // a local change waits to be written (set at start: compare once)
	edits       uint64              // counts markSyncDirty, for pendingLocal
	pendingSeen pendingSeen         // what pendingLocal found last
	hashes      map[string]string   // path → hash of the content last written or processed there
	seqs        map[string]int      // folder → highest write sequence number accepted there (verified or signed here)
	webdavDue   string              // syncPersist.WebDAVDue
	agreed      map[string]string   // syncPersist.Agreed
	asking      map[string]bool     // syncPersist.Asking
	stopped     map[string]bool     // syncPersist.Stopped
	missing     map[string]string   // syncPersist.Missing
	missingAll  bool                // syncPersist.MissingAll
	filling     map[string]bool     // syncPersist.Filling
	sealed      map[string]bool     // syncPersist.Sealed
	gone        map[string]goneFile // syncPersist.Gone
	salts       map[string]string   // syncPersist.Salts
	writing     map[string]string   // syncPersist.Writing
	unsaved     bool                // syncPersist is not written as it is here
	// followed is syncPathKey of the sync file that the background has been
	// looking after in this run: what changed here is in it by now, or is of
	// the last second. "" at the start, and in manual mode (missedHere).
	followed string
	canon    []byte // the canonical text last written or loaded, without its stamp (syncfile.Unstamped)
	// over is the hash of a file the user chose to overwrite (push): the
	// next write replaces it even when it holds the same configuration
	// (one unsigned, or signed wrongly), until a write succeeds.
	over      string
	low       string            // hash of the content whose write sequence number is too low (numberIsLow); "" = none
	snap      syncfile.Snapshot // the folder as last seen
	snapDir   string
	changedAt time.Time // when snap last changed
	held      heldFile  // a refused version still in the folder (path "" = none)
	unwritten unwritten // a write that failed and is tried again (path "" = none)
	// read: the snapshot whose content was last read and dealt with, so an
	// unchanged file is not read and hashed every second
	read          syncfile.Snapshot
	readDir       string
	readAt        time.Time // wall clock; zero = read the file at the next step
	askedAt       time.Time // last iCloud download request
	notified      string    // the error last shown as a notice
	locked        bool      // paused: secrets of this machine cannot be read (vaultlock.go)
	pendingNoted  string    // the hash of the unverified change last shown as a notice
	conflicts     string    // the conflict set last shown as a notice
	st            model.ConfigSyncStatus
	icloudDir     string    // iCloudDir's cached answer
	icloudHasFile bool      // whether icloudDir already holds lanflow.yaml (or placeholder)
	icloudAt      time.Time // when it was looked up
	icloudLooked  bool      // ever, in this run
	denied        string    // syncPathKey of the folder that may not be read (syncdenied.go)
	stepNow       bool      // the loop takes a step as soon as it is woken (retrySyncDenied)

	data dataLoop // continuous sync of the data bundle (dataSyncStep)
}

// ---- folders ----

func (s *Service) syncHome() string {
	if s.cs.home != "" {
		return s.cs.home
	}
	h, _ := os.UserHomeDir()
	return h
}

// hasICloudSyncFile reports whether dir contains lanflow.yaml or its iCloud
// placeholder.
func hasICloudSyncFile(dir string) bool {
	if dir == "" {
		return false
	}
	snap := syncfile.Look(dir)
	return snap.Exists || snap.Placeholder
}

// detectICloudDirFromHome is used when tests override s.cs.home so macOS
// CloudDocs, ubiquity container, and Windows iCloud Drive layouts can all be
// exercised on any host OS.
func detectICloudDirFromHome(home string) string {
	drive := syncfile.ICloudDrive(home)
	cloudDocsDir := filepath.Join(drive, syncfile.ICloudSubdir)
	containerDir := syncfile.ICloudContainerDir(home)
	winDrive := syncfile.ICloudDriveWindows(home)
	winDir := filepath.Join(winDrive, syncfile.ICloudSubdir)

	if hasICloudSyncFile(cloudDocsDir) {
		return cloudDocsDir
	}
	if hasICloudSyncFile(containerDir) {
		return containerDir
	}
	if hasICloudSyncFile(winDir) {
		return winDir
	}
	if fi, err := os.Stat(drive); err == nil && fi.IsDir() {
		return cloudDocsDir
	}
	if fi, err := os.Stat(containerDir); err == nil && fi.IsDir() {
		return containerDir
	}
	if fi, err := os.Stat(winDrive); err == nil && fi.IsDir() {
		return winDir
	}
	return ""
}

func (s *Service) invalidateICloudCache() {
	s.cs.mu.Lock()
	s.cs.icloudAt = time.Time{}
	s.cs.mu.Unlock()
}

// iCloudInfo returns the iCloud sync folder ("" when unavailable) and whether
// lanflow.yaml (or its placeholder) already exists there. Cached for 5s.
func (s *Service) iCloudInfo() (string, bool) {
	now := time.Now()
	s.cs.mu.Lock()
	// Found not readable, it is not read again by itself (rereadICloud).
	denied := s.cs.denied != "" && s.cs.icloudDir != "" && syncPathKey(s.cs.icloudDir) == s.cs.denied
	if denied || !s.cs.icloudAt.IsZero() && now.Sub(s.cs.icloudAt) < 5*time.Second {
		d, has := s.cs.icloudDir, s.cs.icloudHasFile
		s.cs.mu.Unlock()
		return d, has
	}
	s.cs.mu.Unlock()
	return s.readICloud()
}

// rereadICloud looks for iCloud Drive again, for a user who is there, when its
// folder was found not readable and so is otherwise left alone.
func (s *Service) rereadICloud() {
	s.cs.mu.Lock()
	denied := s.cs.denied != ""
	s.cs.mu.Unlock()
	if denied {
		s.readICloud()
	}
}

// readICloud is iCloudInfo read anew.
func (s *Service) readICloud() (string, bool) {
	now := time.Now()
	var dir string
	if s.cs.home != "" {
		dir = detectICloudDirFromHome(s.cs.home)
	} else {
		dir = detectICloudDir(s.syncHome())
	}
	has := hasICloudSyncFile(dir)

	s.cs.mu.Lock()
	s.cs.icloudDir, s.cs.icloudHasFile, s.cs.icloudAt, s.cs.icloudLooked = dir, has, now, true
	s.cs.mu.Unlock()
	return dir, has
}

// LookForICloud implements API.LookForICloud.
func (s *Service) LookForICloud() {
	s.cs.mu.Lock()
	dir, has, looked := s.cs.icloudDir, s.cs.icloudHasFile, s.cs.icloudLooked
	s.cs.mu.Unlock()
	now, nowHas := s.readICloud() // asked for: the user may just have turned it on
	if !looked || now != dir || nowHas != has {
		s.em.emit(TopicSettings) // ConfigSyncStatus is another
	}
}

// iCloudDir is the folder of the iCloud mode, "" when iCloud Drive is
// not available here. The answer is cached for a few seconds: views read
// it on every frame.
func (s *Service) iCloudDir() string {
	dir, _ := s.iCloudInfo()
	return dir
}

// syncDir is the folder set syncs to, "" when off or unavailable.
func (s *Service) syncDir(set model.ConfigSyncSettings) string {
	switch set.Mode {
	case model.SyncICloud:
		return s.iCloudDir()
	case model.SyncFolder:
		return set.Dir
	}
	return ""
}

// ---- persisted hashes ----

type syncPersist struct {
	Hashes map[string]string `json:"hashes"`
	// Seqs is the highest write sequence number of lanflow.yaml accepted
	// per sync folder (syncPathKey): a verified file with a lower one is a
	// replayed old version (specs/sync-integrity §2).
	Seqs map[string]int `json:"seqs,omitempty"`
	// WebDAVDue is the sync folder whose lanflow.yaml has a WebDAV password
	// that this machine could not store so far (sealState.webdavDue, which has
	// it).
	WebDAVDue string `json:"webdavDue,omitempty"`
	// Agreed is, by path of lanflow.yaml, the digest of this machine's
	// configuration (localDigest) when it and the file were last the same
	// one: written, loaded or found so. It tells after a restart whether
	// this side changed since. Of a version that encodes it differently
	// there is none.
	Agreed map[string]string `json:"agreed,omitempty"`
	// Asking are the paths about which the user was asked which side wins
	// and has not chosen: nothing of theirs is loaded or written meanwhile.
	Asking map[string]bool `json:"asking,omitempty"`
	// Stopped are the paths whose folder could not be read for a while, until
	// it is known what came of both sides meanwhile (syncdenied.go).
	Stopped map[string]bool `json:"stopped,omitempty"`
	// Missing are the credentials of manual nodes that this machine lacks,
	// which is not that the user left them empty (missingnodes.go):
	// manualNodes.<id>.<field> → what the file has for it, a reference and no
	// secret. "" is one the user emptied before MissingAll.
	Missing map[string]string `json:"missing,omitempty"`
	// MissingAll: Missing has all of them. Not so in the state of an older
	// version, until the file is seen.
	MissingAll bool `json:"missingAll,omitempty"`
	// Filling are the paths whose passphrase was entered here, until what the
	// file has under it is on this machine (takeSecrets).
	Filling map[string]bool `json:"filling,omitempty"`
	// Sealed says by path whether its file has had a passphrase, seen here in
	// whatever version, until the user loads one without or turns it off
	// here. Not there: not known (unsealedSince).
	Sealed map[string]bool `json:"sealed,omitempty"`
	// Gone are the paths whose file was not there and was written anew from
	// here: the one before may come back, or what another device made of it
	// (fileReturned).
	Gone map[string]goneFile `json:"gone,omitempty"`
	// Salts is, by path, the salt of the passphrase of the content in Hashes
	// ("": none).
	Salts map[string]string `json:"salts,omitempty"`
	// Writing is, by path, the hash of the content that this machine is about to write,
	// or loadingFile, until it is known what the two have (noteAgreed). Lanflow ended in
	// between where there is one after a restart: a file with it is this machine's, and
	// Agreed says nothing of what another device has made of it.
	Writing map[string]string `json:"writing,omitempty"`
}

// goneFile is what was known of a sync file that is gone.
type goneFile struct {
	// When it was gone the first time: Agreed ("", or of another encoding, never
	// matches: noteAgreed), the salt of its passphrase ("": none), and its write
	// sequence number.
	Agreed string `json:"agreed"`
	Salt   string `json:"salt,omitempty"`
	Seq    int    `json:"seq,omitempty"`
	// Hash is of the content when it was gone the last time.
	Hash string `json:"hash,omitempty"`
	// Changed: this machine was changed since the first time, back again or not.
	Changed bool `json:"changed,omitempty"`
	// Seal is the encryption block that the file was last written with since, or is to be
	// written with once that is possible (SetSyncPassphrase).
	Seal *syncfile.Encryption `json:"seal,omitempty"`
	// First is the write sequence number of the first content written since that had a
	// change of this machine (Changed, or another passphrase): 0 for none, unnumbered
	// where it has no number. What another device makes of that has a higher one.
	First int `json:"first,omitempty"`
}

func (s *Service) syncStatePath() string { return filepath.Join(s.opt.DataDir, syncStateFile) }

func syncPathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// loadSyncHashes reads the hashes once; cs.mu held.
func (s *Service) loadSyncHashesLocked() {
	if s.cs.loaded {
		return
	}
	s.cs.loaded = true
	s.cs.hashes = map[string]string{}
	s.cs.seqs = map[string]int{}
	s.cs.agreed = map[string]string{}
	s.cs.asking = map[string]bool{}
	s.cs.stopped = map[string]bool{}
	s.cs.missing = map[string]string{}
	s.cs.filling = map[string]bool{}
	s.cs.sealed = map[string]bool{}
	s.cs.gone = map[string]goneFile{}
	s.cs.salts = map[string]string{}
	s.cs.writing = map[string]string{}
	data, err := os.ReadFile(s.syncStatePath())
	if err != nil {
		return
	}
	var p syncPersist
	if json.Unmarshal(data, &p) == nil {
		for k, v := range p.Hashes {
			s.cs.hashes[syncPathKey(k)] = v
		}
		for k, v := range p.Seqs {
			s.cs.seqs[syncPathKey(k)] = v
		}
		s.cs.webdavDue = p.WebDAVDue
		// One of another version's encoding says nothing here: it differs from
		// any digest of now, changed or not.
		says := func(digest string) bool {
			return digest == "" || strings.HasPrefix(digest, syncfile.EncodingID()+":")
		}
		for k, v := range p.Agreed {
			if says(v) {
				s.cs.agreed[syncPathKey(k)] = v
			}
		}
		for k, v := range p.Asking {
			s.cs.asking[syncPathKey(k)] = v
		}
		for k, v := range p.Stopped {
			s.cs.stopped[syncPathKey(k)] = v
		}
		maps.Copy(s.cs.missing, p.Missing)
		s.cs.missingAll = p.MissingAll
		for k, v := range p.Filling {
			s.cs.filling[syncPathKey(k)] = v
		}
		for k, v := range p.Sealed {
			s.cs.sealed[syncPathKey(k)] = v
		}
		for k, v := range p.Gone {
			s.cs.gone[syncPathKey(k)] = v
		}
		for k, v := range p.Salts {
			s.cs.salts[syncPathKey(k)] = v
		}
		for k, v := range p.Writing {
			s.cs.writing[syncPathKey(k)] = v
		}
	}
}

// changeSyncState has fn change the persisted state, under cs.mu, and writes
// it when fn says that it did. The error is that it is not written.
func (s *Service) changeSyncState(fn func() bool) error {
	s.cs.stateMu.Lock() // the file gets the changes in their order
	defer s.cs.stateMu.Unlock()
	s.cs.mu.Lock()
	s.loadSyncHashesLocked()
	changed := fn()
	data, _ := json.Marshal(syncPersist{Hashes: s.cs.hashes, Seqs: s.cs.seqs, WebDAVDue: s.cs.webdavDue,
		Agreed: s.cs.agreed, Asking: s.cs.asking, Stopped: s.cs.stopped, Missing: s.cs.missing, MissingAll: s.cs.missingAll,
		Filling: s.cs.filling, Sealed: s.cs.sealed, Gone: s.cs.gone, Salts: s.cs.salts, Writing: s.cs.writing})
	s.cs.mu.Unlock()
	if !changed {
		return nil
	}
	err := writeFileAtomic(s.syncStatePath(), data, 0o600)
	if err != nil {
		s.alog.Warnf("config sync: save state: %v", err)
	}
	s.cs.mu.Lock()
	s.cs.unsaved = err != nil
	s.cs.mu.Unlock()
	return err
}

// fileOrigin says how a content of the sync file became this machine's.
type fileOrigin int

const (
	fileLoaded  fileOrigin = iota // loaded onto this machine
	fileFound                     // the same as this machine's, as far as that can be read
	fileWritten                   // written from this machine's
)

// settleFile records doc, the content hash of the sync file at path, as this
// machine's; key is this machine's for doc, saves davSaves before it was read.
// agreed is the digest of this machine's configuration as it was loaded,
// compared or written: taken before the keychain is asked, which may wait for
// the user, so what is changed here meanwhile counts as changed.
// Nothing else may record one: from here on the content is not loaded again
// and this machine writes over it, so takePassword must have dealt with its
// WebDAV password first. Otherwise this machine's older one would replace it.
//
// After notTaken (only for a found one) nothing is recorded: it is not known to
// be the same. After keptOwn this machine has a password to write.
//
// A written content is not offered: its password is this machine's own, the
// one that is due, or the one that was in the file before, and that was dealt
// with. writeSyncFile replaces only contents of this machine, and
// takePassword is asked before the user has another replaced.
//
// One that has lost its passphrase is not found to be the same (unsealedSince).
func (s *Service) settleFile(path, hash string, doc syncfile.Doc, key []byte, how fileOrigin, saves uint64, agreed string) passwordTaken {
	if how == fileFound && s.unsealedSince(path, hash, doc) {
		return notTaken
	}
	taken := tookFiles
	if how != fileWritten {
		from := passwordLoaded
		if how == fileFound {
			from = passwordFound
		}
		taken, _ = s.takePassword(passwordOffer{from: from, path: path, hash: hash, doc: doc, key: key, saves: saves})
	}
	if taken != notTaken {
		low := ""
		s.noteSealed(path, doc.Encryption != nil, how == fileLoaded)
		if how == fileWritten {
			s.noteGoneSeal(path, doc)
		} else if hash != s.knownHash(path) {
			low = s.numberIsLow(path, hash, doc, key, how)
			s.forgetGone(path)
		} else if how == fileLoaded { // else nothing came from it
			s.changeSyncState(func() bool { // noteAgreed saves it
				s.fillGone(syncPathKey(path), s.cs.agreed[syncPathKey(path)], agreed)
				return false
			})
		}
		if hash != s.knownHash(path) {
			s.cs.mu.Lock()
			s.cs.low = low
			s.cs.mu.Unlock()
		}
		s.rememberHash(path, hash)
		s.rememberSalt(path, saltOf(doc))
		if how != fileLoaded { // that is read for it (primeSeal)
			s.sealIsOf(hash)
		}
		s.noteVerifiedSeq(filepath.Dir(path), doc, key)
		s.noteAgreed(path, agreed, saves)
		if how == fileLoaded {
			s.noteFilling(path, false)
		}
	}
	return taken
}

// localDigest is digestOf what this machine has now.
func (s *Service) localDigest() string { return s.digestOf(s.snapshotLocal()) }

// digestOf is the digest of st, as far as sync carries it and apart from how
// the file writes it: a sealed value is another each time it is sealed, so the
// plain ones are digested, with secret.key, for whoever reads sync-state.json
// not to try passwords against it. "" when that cannot be read: then nothing
// is known. The WebDAV password is not in it (enterPassword).
func (s *Service) digestOf(st localState) string {
	key, err := loadOrCreateInstallKey(s.opt.DataDir)
	if err != nil {
		s.alog.Warnf("config sync: %s: %v", installKeyFile, err)
		return ""
	}
	defer clear(key)
	// Loading a file leaves the subscriptions in this machine's order.
	st.subs = slices.Clone(st.subs)
	slices.SortStableFunc(st.subs, func(a, b model.Subscription) int { return strings.Compare(a.ID, b.ID) })
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("lanflow sync agreed v1\n"))
	mac.Write(syncfile.Encode(buildDoc(st, linksPlain)))
	return syncfile.EncodingID() + ":" + hex.EncodeToString(mac.Sum(nil))
}

// noteAgreed records that this machine's configuration (digest) and the file
// at path are one: nothing is left to ask about or to take up. Not with a
// WebDAV password entered after saves: that one is not in the file.
func (s *Service) noteAgreed(path, digest string, saves uint64) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		if s.cs.davSaves.Load() != saves {
			digest = "" // enterPassword forgets it too, before or after this
		}
		changed := s.cs.agreed[key] != digest || s.cs.asking[key] || s.cs.stopped[key] || s.cs.writing[key] != ""
		s.cs.agreed[key] = digest
		if was, gone := s.cs.gone[key]; gone && !was.Changed && was.Agreed != digest {
			was.Changed, changed = true, true
			s.cs.gone[key] = was
		}
		delete(s.cs.asking, key)
		delete(s.cs.stopped, key)
		delete(s.cs.writing, key)
		return changed
	})
}

// forgetAgreed: this machine has changed in what the digest does not show. The
// "" that stays says so (pendingLocal).
func (s *Service) forgetAgreed() {
	s.changeSyncState(func() bool {
		changed := false
		for key, digest := range s.cs.agreed {
			changed = changed || digest != ""
			s.cs.agreed[key] = ""
		}
		return s.goneChanged() || changed
	})
}

// noteGoneChanged: this machine has changed since the files that are gone were.
func (s *Service) noteGoneChanged() { s.changeSyncState(s.goneChanged) }

// goneChanged is noteGoneChanged, for changeSyncState.
func (s *Service) goneChanged() (changed bool) {
	for key, was := range s.cs.gone {
		changed = changed || !was.Changed
		was.Changed = true
		s.cs.gone[key] = was
	}
	return changed
}

func (s *Service) agreedDigest(path string) string {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.agreed[syncPathKey(path)]
}

// askedAbout reports whether the user is still to say which side of path wins.
func (s *Service) askedAbout(path string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.asking[syncPathKey(path)]
}

// askAbout has data, the content of the file at path, wait for the user as an
// unverified change does: it is neither loaded nor written over, also after a
// restart or in a newer version, until one side is chosen. It returns false
// when there is nothing to choose between (settleSame). runMu held.
func (s *Service) askAbout(path string, data []byte, saves uint64) bool {
	s.noteAsking(path, true)
	s.loadExternal(path, data, syncfile.Hash(data), saves, true)
	return s.askedAbout(path)
}

// settleSame reports whether doc, the content hash of the sync file at path
// (plain: unsealed with key), is the configuration of this machine, as when both
// sides were changed alike: then it is recorded so, and nobody is asked. Not one
// that would have to be verified and is not, nor one whose WebDAV password is
// another. runMu held.
func (s *Service) settleSame(path, hash string, doc, plain syncfile.Doc, key docKey, saves uint64) bool {
	if s.goneUnderAnother(path, doc) {
		return false
	}
	switch s.verifySyncDoc(filepath.Dir(path), doc, key.key) {
	case "", model.SyncUnverifiedUnsigned: // settleFile tells whether it had a passphrase
		return s.settleEqual(path, hash, doc, plain, key, saves)
	}
	return false
}

// settleEqual is settleSame for a doc that need not be verified.
func (s *Service) settleEqual(path, hash string, doc, plain syncfile.Doc, key docKey, saves uint64) bool {
	if doc.Encryption != nil {
		_, pw := unsealDocWithKey(doc, key.key)
		if own, err := s.loadPassword(); key.key == nil || err != nil || own != pw {
			return false
		}
	}
	p, err := s.planDoc(plain)
	if err != nil {
		return false
	}
	agreed := s.digestOf(p.cur)
	if agreed == "" || s.digestOf(p.inFile(plain)) != agreed {
		return false
	}
	missing := s.missingNodeRefs()
	for at := range p.unresolvedRefs {
		if missing[at] == "" {
			return false // the user has emptied it here
		}
	}
	if s.settleFile(path, hash, doc, key.key, fileFound, saves, agreed) == notTaken {
		return false
	}
	s.noteUnresolved(p)
	s.primeSeal(hash, doc, key, true)
	s.cs.mu.Lock()
	s.cs.canon, s.cs.over = syncfile.Unstamped(doc), ""
	s.cs.dirty = true // it may still not be as this machine writes it
	s.cs.mu.Unlock()
	s.written()
	return true
}

// noteAsking records whether path is asked about, and returns what it was.
func (s *Service) noteAsking(path string, asking bool) (was bool) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		was = s.cs.asking[key]
		if asking {
			s.cs.asking[key] = true
		} else {
			delete(s.cs.asking, key)
		}
		return was != asking
	})
	return was
}

// filling reports whether the passphrase of path was entered here, and what the
// file has under it is not all on this machine yet.
func (s *Service) filling(path string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.filling[syncPathKey(path)]
}

// noteFilling records whether that is so, and returns what it was.
func (s *Service) noteFilling(path string, filling bool) (was bool) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		was = s.cs.filling[key]
		if filling {
			s.cs.filling[key] = true
		} else {
			delete(s.cs.filling, key)
		}
		return was != filling
	})
	return was
}

// noteSealed records whether the file at path has a passphrase. One without does
// not take back that it had one, unless the user let it in.
func (s *Service) noteSealed(path string, sealed, letIn bool) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		was, known := s.cs.sealed[key]
		if known && (was == sealed || !sealed && !letIn) {
			return false
		}
		s.cs.sealed[key] = sealed
		return true
	})
}

// sawSeal is noteSealed for doc, the content hash of the file at path, whoever
// wrote it. From when the file had no passphrase nothing is this machine's any
// more: put back, it would have lost it.
func (s *Service) sawSeal(path, hash string, doc syncfile.Doc) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		sealed, known := s.cs.sealed[key]
		own := hash == s.cs.hashes[key]
		switch {
		case own && !known:
			s.cs.sealed[key] = doc.Encryption != nil
		case own || sealed || doc.Encryption == nil:
			return false
		default:
			s.cs.sealed[key] = true
			if known {
				delete(s.cs.hashes, key)
			}
		}
		return true
	})
}

// unsealedSince reports whether doc, the content hash of the file at path, has
// no passphrase though the file has had one, or may have: that is the user's to
// let in, also where all else is the same, or this machine would go on without.
// It is asked wherever a content is taken for the same (settleFile), and before
// one says whether the file is sealed (ensureSealPrimed).
func (s *Service) unsealedSince(path, hash string, doc syncfile.Doc) bool {
	if doc.Encryption != nil {
		return false
	}
	key := syncPathKey(path)
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	sealed, known := s.cs.sealed[key]
	own := s.cs.hashes[key]
	return hash != own && (sealed || !known && own != "")
}

// sealedOnce reports whether the file at path has had a passphrase, as far as is
// known here.
func (s *Service) sealedOnce(path string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.sealed[syncPathKey(path)]
}

// ---- a file that is gone, and comes back ----

// noteWriting records that doc, the content hash, is about to be written to the sync
// file at path; digest is of what this machine has in it. Where the file is not there
// (missing), it records what that was (syncPersist.Gone): whether the user has deleted
// it, or its folder is another one for a while, as when a drive is missing, nobody can
// tell. Not one that this machine never had. undo is for when it is not written after
// all; what else happened by then stays.
func (s *Service) noteWriting(path, hash string, doc syncfile.Doc, digest string, missing bool) (undo func()) {
	key, salt := syncPathKey(path), s.saltHere(path, goneFile{})
	var was goneFile
	var already bool
	writing := ""
	s.changeSyncState(func() bool {
		writing, s.cs.writing[key] = s.cs.writing[key], hash
		agreed, known := s.cs.agreed[key]
		before := s.cs.hashes[key]
		if was, already = s.cs.gone[key]; !already && (!missing || !known && before == "") {
			return true
		}
		now := was
		if !already {
			if own, known := s.cs.salts[key]; known {
				salt = own // since then it may be another here
			}
			now = goneFile{Agreed: agreed, Salt: salt, Seq: s.cs.seqs[syncPathKey(filepath.Dir(path))]}
		}
		if missing {
			now.Hash = before
		}
		if now.First == 0 && (now.Changed || now.Agreed != digest || now.Salt != saltOf(doc)) {
			if now.First = unnumbered; doc.Encryption != nil && doc.Encryption.Seq > 0 {
				now.First = doc.Encryption.Seq
			}
		}
		s.cs.gone[key] = now
		return true
	})
	return func() {
		s.changeSyncState(func() bool {
			s.setWriting(key, writing)
			now, gone := s.cs.gone[key]
			if now.Hash, now.First = was.Hash, was.First; already && gone {
				s.cs.gone[key] = now
			} else {
				delete(s.cs.gone, key)
			}
			return true
		})
	}
}

// goneSealed reports whether the file at path was gone, and was last written anew with
// a passphrase.
func (s *Service) goneSealed(path string) bool {
	was, gone := s.goneAt(path)
	return gone && was.Seal != nil
}

func (s *Service) goneAt(path string) (was goneFile, gone bool) {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	was, gone = s.cs.gone[syncPathKey(path)]
	return was, gone
}

// forgetGone: the two sides are one again.
func (s *Service) forgetGone(path string) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		_, gone := s.cs.gone[key]
		delete(s.cs.gone, key)
		return gone
	})
}

// numberIsLow returns hash where doc, the sync file at path with that content, which
// was gone and is what this machine has now (how), has a write sequence number below
// those that this machine gave itself meanwhile. What another device makes of it
// would look old then, so it is to be written once more (renumber). "" where not.
func (s *Service) numberIsLow(path, hash string, doc syncfile.Doc, key []byte, how fileOrigin) string {
	dir := filepath.Dir(path)
	if _, gone := s.goneAt(path); !gone || !s.lowNumber(dir, doc, key) ||
		how == fileLoaded && s.verifySyncDoc(dir, doc, key) != "" { // the user let an old one in
		return ""
	}
	return hash
}

// lowNumber reports whether doc is signed under key, with a number below the highest
// accepted in the folder dir.
func (s *Service) lowNumber(dir string, doc syncfile.Doc, key []byte) bool {
	return doc.Encryption != nil && key != nil && doc.Encryption.Seq < s.acceptedSeq(dir) && syncfile.VerifyDoc(doc, key) == nil
}

// isLow reports whether the sync file at path, as this machine knows it, is to be
// written once more for its number (numberIsLow).
func (s *Service) isLow(path string) bool {
	known := s.knownHash(path)
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return s.cs.low != "" && s.cs.low == known
}

// renumber writes the sync file in the folder dir once more where that is due
// (isLow), under a number above all that this machine has used: at most once for
// each time that the file was gone, so two devices do not go on doing it to each
// other. Only the very same configuration: nobody has asked for a change to be
// written. By hand, it is for the user to have done something. runMu held.
func (s *Service) renumber(dir string) {
	path := filepath.Join(dir, syncfile.FileName)
	if dir == "" || !s.isLow(path) {
		return
	}
	if agreed := s.agreedDigest(path); agreed != "" && agreed == s.localDigest() {
		_ = s.writeSyncFile(dir) // notWritten says it
	}
}

// noteGoneSeal: doc was written, with this passphrase, in place of one that was
// gone, or is to be (SetSyncPassphrase). It may be another than that had (fileReturned).
func (s *Service) noteGoneSeal(path string, doc syncfile.Doc) {
	key, once := syncPathKey(path), s.sealedOnce(path)
	s.changeSyncState(func() bool {
		was, gone := s.cs.gone[key]
		if !gone || doc.Encryption == nil && once {
			return false // nobody has turned it off: this run began without the file
		}
		now := was
		if now.Seal = nil; doc.Encryption != nil {
			e := *doc.Encryption
			e.Seq, e.MAC = 0, ""
			now.Seal = &e
		}
		s.cs.gone[key] = now
		return saltOf(syncfile.Doc{Encryption: was.Seal}) != saltOf(doc)
	})
}

// forgetGoneSeal: the sync file in the folder dir is no longer synced. Turned on again
// without a file, sync begins without a passphrase, also after a restart. All else stays:
// the file may still come back.
func (s *Service) forgetGoneSeal(dir string) {
	if dir == "" {
		return
	}
	key := syncPathKey(filepath.Join(dir, syncfile.FileName))
	s.changeSyncState(func() bool {
		was, gone := s.cs.gone[key]
		if !gone || was.Seal == nil {
			return false
		}
		was.Seal = nil
		s.cs.gone[key] = was
		return true
	})
}

// saltOf is the salt of doc's passphrase, "" without one.
func saltOf(doc syncfile.Doc) string {
	if doc.Encryption == nil {
		return ""
	}
	return doc.Encryption.Salt
}

// saltHere is the salt of the passphrase that this machine writes the file at path
// with, "" for none. was is what is recorded of one that was gone: it tells before
// any file was read in this run.
func (s *Service) saltHere(path string, was goneFile) string {
	known, once := s.knownHash(path), s.sealedOnce(path)
	ss := &s.cs.seal
	ss.mu.Lock()
	defer ss.mu.Unlock()
	switch {
	case ss.header != nil && (ss.of == "" || ss.of == known): // not one only seen, nor one just opened (UnlockSync)
		return ss.header.Salt
	case ss.header == nil && !once:
		return ""
	case was.Seal != nil:
		return was.Seal.Salt
	}
	return was.Salt
}

// goneUnderAnother reports whether the sync file at path was gone and written anew,
// and doc, what is there now, is under another passphrase than this machine has.
func (s *Service) goneUnderAnother(path string, doc syncfile.Doc) bool {
	was, gone := s.goneAt(path)
	return gone && saltOf(doc) != s.saltHere(path, was)
}

// fillGone: this machine took from the file what it lacked, so its digest is after
// and no longer before. That is no change by the user. cs.mu held.
func (s *Service) fillGone(key, before, after string) {
	if was, gone := s.cs.gone[key]; gone && before != "" && was.Agreed == before {
		was.Agreed = after
		s.cs.gone[key] = was
	}
}

// takeGoneSeal has this machine go on, after a restart, with the passphrase that
// it has written the file with since that was gone, and not with that of data, the
// file which is there now (nil: none). Under the same, what is sealed in that one
// counts: it may not all be here. Without its key only the file has what is sealed,
// so then not, unless there is none.
func (s *Service) takeGoneSeal(path string, data []byte) error {
	was, gone := s.goneAt(path)
	if !gone || was.Seal == nil || s.sealPrimed() {
		return nil
	}
	key, err := s.keyFor(syncfile.Doc{Encryption: was.Seal})
	if err != nil || key.key == nil && data != nil {
		return err
	}
	if data != nil {
		if doc, err := syncfile.Decode(data, defaultSettings()); err == nil && saltOf(doc) == was.Seal.Salt {
			hash := syncfile.Hash(data)
			s.primeSeal(hash, doc, key, s.fileAccepted(path, hash, doc, key.key))
			return nil
		}
	}
	s.useSeal(was.Seal, key, data == nil)
	return nil
}

// notYetUnder reports whether the user has set or changed the passphrase of the sync
// file at path, which was gone, and what is recorded as this machine's is not written
// with that yet.
func (s *Service) notYetUnder(path string) bool {
	was, gone := s.goneAt(path)
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return gone && was.Seal != nil && was.Seal.Salt != s.cs.salts[syncPathKey(path)]
}

// oldestSeq is the lowest number that a version of the sync file in the folder dir
// may have: the highest accepted here, but not one that this machine gave itself
// when it wrote the file anew, as long as nothing was changed since that was gone.
func (s *Service) oldestSeq(dir string) int {
	seq := s.acceptedSeq(dir)
	if was, gone := s.goneAt(filepath.Join(dir, syncfile.FileName)); gone && !was.Changed {
		seq = min(seq, was.Seq)
	}
	return seq
}

// fileReturned looks at data, the content hash of the sync file at path, before
// anything else does, where the file was gone and was written anew (noteWriting). It is
// not what this machine wrote, so it may lack what was changed here since. In this
// order:
//
//  1. It has what this machine has, under the same passphrase: they go on as one.
//  2. It is the one that was gone last, signed under the passphrase of now: every
//     write gives it another number, so nobody has touched it, and what this machine
//     has is written. So it is where another device has only written it once more
//     since it was gone the first time (onlyRewritten), and not changed back what
//     this one had written by then (First).
//  3. This machine was changed since the file was gone the first time, or that is not
//     known: the user is asked (ask).
//  4. Else it is a version as any (oldestSeq).
//
// The record goes once one of the two is on both sides (settleFile, writeChosen).
// After an error, of the keychain, none of this is known: the file is neither loaded
// nor written over (keyFor). runMu held.
func (s *Service) fileReturned(path, hash string, data []byte, saves uint64) (ask bool, err error) {
	was, gone := s.goneAt(path)
	if !gone || hash == s.knownHash(path) {
		return false, nil
	}
	if s.askedAbout(path) {
		return true, nil
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return false, nil // loading reports it
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return false, err
	}
	if hash == s.writingAt(path) { // written, and Lanflow ended before it had recorded that
		s.noteGoneSeal(path, doc)
		s.rememberHash(path, hash)
		s.rememberSalt(path, saltOf(doc))
		s.noteVerifiedSeq(filepath.Dir(path), doc, key.key)
		return false, nil
	}
	if err := s.takeGoneSeal(path, data); err != nil {
		return false, err
	}
	salt := s.saltHere(path, was)
	if saltOf(doc) == salt {
		plain, _ := unsealDocWithKey(doc, key.key)
		if s.settleEqual(path, hash, doc, plain, key, saves) {
			return false, nil
		}
	}
	at := syncPathKey(path)
	last := hash == was.Hash && saltOf(doc) == salt && key.key != nil && syncfile.VerifyDoc(doc, key.key) == nil ||
		s.writingAt(path) != loadingFile && (was.First == 0 || doc.Encryption != nil && doc.Encryption.Seq <= was.First) &&
			s.waitsForNothing(path, was.Agreed) && s.onlyRewritten(path, doc, key, salt, was.Agreed, was.Seq)
	digest, agreed := s.localDigest(), s.agreedDigest(path)
	if !last && !was.Changed && salt == was.Salt && digest != "" && digest == agreed { // and agreed is was.Agreed (noteAgreed)
		return false, nil
	}
	s.changeSyncState(func() bool {
		s.cs.agreed[at] = "" // this side has changed
		if last {
			s.cs.hashes[at] = hash
			delete(s.cs.gone, at)
			delete(s.cs.writing, at)
		} else {
			was.Changed = true
			s.cs.gone[at] = was
		}
		s.cs.followed, s.cs.canon, s.cs.dirty = "", nil, true
		return true
	})
	return !last, nil
}

// waitsForNothing reports whether this machine has all that it had in common with the
// sync file at path (agreed, its digest), and neither the user nor the background is
// still to make them one.
func (s *Service) waitsForNothing(path, agreed string) bool {
	if agreed == "" || s.askedAbout(path) || s.stoppedAt(path) || s.filling(path) {
		return false
	}
	for _, ref := range s.missingNodeRefs() {
		if ref != "" { // else the user has emptied it
			return false
		}
	}
	return true
}

// onlyRewritten reports whether doc, the sync file at path that key opens, is no
// change by the other side: signed under the passphrase that this machine has (salt),
// with a number not below seq, and with the configuration that the two had (agreed, its
// digest) and this machine's WebDAV password, which no digest has. What this machine
// has can go over it then. Not where that is not known.
func (s *Service) onlyRewritten(path string, doc syncfile.Doc, key docKey, salt, agreed string, seq int) bool {
	if key.key == nil || saltOf(doc) != salt || doc.Encryption.Seq < seq || syncfile.VerifyDoc(doc, key.key) != nil {
		return false
	}
	plain, pw := unsealDocWithKey(doc, key.key)
	own, err := s.loadPassword()
	if due, _ := s.webdavDue(); due || err != nil || own != pw || pw == "" && doc.WebDAVPassword != "" {
		return false
	}
	p, err := s.planDoc(plain)
	return err == nil && len(p.unresolvedRefs) == 0 && s.digestOf(p.inFile(plain)) == agreed
}

// takeRewritten has data, the content hash of the sync file at path, be this machine's
// file where the other side has only written it once more (onlyRewritten), and reports
// whether it is. It is not loaded: what was changed here is written over it. Not where
// the file was gone: that is for fileReturned. Nor where Lanflow ended while writing or
// loading: the other side may have changed that back. err is fileReturned's. runMu held.
func (s *Service) takeRewritten(path, hash string, data []byte) (taken bool, err error) {
	agreed := s.agreedDigest(path)
	if _, gone := s.goneAt(path); gone || hash == s.knownHash(path) || s.writingAt(path) != "" || !s.waitsForNothing(path, agreed) {
		return false, nil
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return false, nil
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return false, err
	}
	s.cs.mu.Lock()
	was := goneFile{Salt: s.cs.salts[syncPathKey(path)]}
	s.cs.mu.Unlock()
	if !s.onlyRewritten(path, doc, key, s.saltHere(path, was), agreed, s.acceptedSeq(filepath.Dir(path))) {
		return false, nil
	}
	s.rememberHash(path, hash)
	s.noteVerifiedSeq(filepath.Dir(path), doc, key.key)
	s.primeSeal(hash, doc, key, true)
	s.cs.mu.Lock()
	s.cs.canon = syncfile.Unstamped(doc)
	s.cs.dirty = true
	s.cs.mu.Unlock()
	s.alog.Infof("config sync: %s was only written once more (%s)", path, hash[:12])
	return true, nil
}

// sayAsked has the status say that path is asked about while there is no file
// to show: gone, it may come back, and is not written meanwhile either.
func (s *Service) sayAsked() {
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		if st.Pending == nil {
			st.State, st.Pending = model.SyncStatePending, &model.SyncPending{Reason: model.SyncPendingBoth, Detail: pendingDetail(model.SyncPendingBoth)}
		}
	})
}

// forgetAsking drops every question: sync is off.
func (s *Service) forgetAsking() {
	s.changeSyncState(func() bool {
		changed := len(s.cs.asking) > 0
		clear(s.cs.asking)
		return changed
	})
}

// rememberHash records the content last written or processed at path
// (settleFile).
func (s *Service) rememberHash(path, hash string) {
	s.changeSyncState(func() bool {
		s.cs.hashes[syncPathKey(path)] = hash
		return true
	})
}

// rememberSalt records the salt of that content's passphrase.
func (s *Service) rememberSalt(path, salt string) {
	key := syncPathKey(path)
	s.changeSyncState(func() bool {
		was, known := s.cs.salts[key]
		s.cs.salts[key] = salt
		return !known || was != salt
	})
}

const (
	loadingFile = "loading"
	unnumbered  = -1 // written without a passphrase, or without its key (goneFile.First)
)

// loadFile is loadDoc of plain, the sync file at path (syncPersist.Writing).
func (s *Service) loadFile(path string, plain syncfile.Doc, itself bool) (model.ConfigApplyResult, string, error) {
	key, was := syncPathKey(path), ""
	s.changeSyncState(func() bool { was, s.cs.writing[key] = s.cs.writing[key], loadingFile; return true })
	res, agreed, err := s.loadDoc(plain, itself)
	if err != nil {
		s.changeSyncState(func() bool { s.setWriting(key, was); return true })
	}
	return res, agreed, err
}

// setWriting: "" for none. cs.mu held.
func (s *Service) setWriting(key, hash string) {
	if s.cs.writing[key] = hash; hash == "" {
		delete(s.cs.writing, key)
	}
}

func (s *Service) writingAt(path string) string {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.writing[syncPathKey(path)]
}

// acceptedSeq is the highest write sequence number of the sync file
// accepted in the folder dir (0 = none).
func (s *Service) acceptedSeq(dir string) int {
	key := syncPathKey(dir)
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.seqs[key]
}

// rememberSeq raises the folder dir's accepted sequence number to seq.
func (s *Service) rememberSeq(dir string, seq int) {
	key := syncPathKey(dir)
	s.changeSyncState(func() bool {
		if seq <= s.cs.seqs[key] {
			return false
		}
		s.cs.seqs[key] = seq
		return true
	})
}

// verifySyncDoc decides whether doc, a content of the sync file in the
// folder dir that this machine neither wrote nor loaded, may be loaded
// without asking (specs/sync-integrity §2): "" when it is verified —
// sealed with key, this machine's for doc, its MAC right and its sequence
// number not below the highest accepted here (oldestSeq) —, else the
// model.SyncUnverified* reason.
func (s *Service) verifySyncDoc(dir string, doc syncfile.Doc, key []byte) string {
	if doc.Encryption == nil {
		return model.SyncUnverifiedUnsigned
	}
	if key == nil {
		return model.SyncUnverifiedLocked
	}
	switch err := syncfile.VerifyDoc(doc, key); {
	case errors.Is(err, syncfile.ErrFileNoMAC):
		return model.SyncUnverifiedNoMAC
	case err != nil:
		return model.SyncUnverifiedBadMAC
	}
	if doc.Encryption.Seq < s.oldestSeq(dir) {
		return model.SyncUnverifiedRollback
	}
	return ""
}

// noteVerifiedSeq records the sequence number of doc, a sync file loaded
// or found in the folder dir, when its MAC is right under key, this
// machine's for doc; an unsigned or unverified file changes nothing.
func (s *Service) noteVerifiedSeq(dir string, doc syncfile.Doc, key []byte) {
	if doc.Encryption == nil || doc.Encryption.Seq <= 0 {
		return
	}
	if key == nil || syncfile.VerifyDoc(doc, key) != nil {
		return
	}
	s.rememberSeq(dir, doc.Encryption.Seq)
}

// pendingDetail says, in one sentence, why a change is not verified.
func pendingDetail(reason string) string {
	switch reason {
	case model.SyncUnverifiedUnsigned:
		return i18n.T("同步文件没有设置同步口令，Lanflow 无法确认这次改动来自你自己的设备。")
	case model.SyncUnverifiedLocked:
		return i18n.T("本机没有能打开同步文件的同步口令（尚未解锁，或口令已在其他设备上修改），无法验证这次改动。")
	case model.SyncUnverifiedNoMAC:
		return i18n.T("同步文件缺少校验码：可能由旧版本的 Lanflow 或尚未解锁的设备写入，也可能校验码被人删除了。")
	case model.SyncUnverifiedBadMAC:
		return i18n.T("同步文件的校验码不符，文件可能在同步文件夹中被改动过。")
	case model.SyncUnverifiedRollback:
		return i18n.T("同步文件比本机已加载过的版本更旧，可能有人放回了旧的文件。")
	case model.SyncPendingBoth:
		return i18n.T("本机和同步文件都改过，还没加载。")
	}
	return ""
}

// changedHereToo is what else to say of a change that is not verified while
// this machine has changes that the file lacks (pendingLocal).
func changedHereToo() string { return i18n.T("本机也改过，加载会替换本机的改动。") }

func (s *Service) knownHash(path string) string {
	key := syncPathKey(path)
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	s.loadSyncHashesLocked()
	return s.cs.hashes[key]
}

// ---- loop ----

// configSyncLoop runs the sync steps until shutdown. When sync is turned off
// or in manual mode, the 1s poll timer stays stopped until settings change,
// avoiding idle CPU wakeups.
func (s *Service) configSyncLoop() {
	if set := s.syncSettings(); set.Mode == model.SyncFolder && set.Dir != "" {
		_ = restoreSyncDirBookmark(s.opt.DataDir, set.Dir)
	}
	wake := make(chan struct{}, 1)
	signalWake := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	off := s.em.add(func(t Topic) {
		switch t {
		case TopicSettings, TopicSubs, TopicRules:
			s.markSyncDirty()
			if t == TopicSettings {
				signalWake()
			}
			if t == TopicSubs {
				s.markDataDirty()
			}
		}
	})
	defer off()
	s.cs.mu.Lock()
	s.cs.dirty = true // compare the file with this machine once at start
	s.cs.mu.Unlock()

	// The poll: every syncPoll in automatic mode; every dataManualPoll in
	// manual mode, where only the data bundle is looked at (to count what
	// waits); stopped when sync is off.
	var ticker *time.Ticker
	var tickCh <-chan time.Time
	var every time.Duration
	stopTick := func() {
		if ticker != nil {
			ticker.Stop()
			ticker = nil
			tickCh = nil
		}
		every = 0
	}
	defer stopTick()
	ensureTick := func(d time.Duration) {
		if d == every {
			return
		}
		stopTick()
		if d > 0 {
			ticker = time.NewTicker(d)
			tickCh = ticker.C
			every = d
		}
	}
	pollEvery := func() time.Duration {
		switch {
		case s.syncAutoActive():
			return syncPoll
		case s.syncActive():
			return dataManualPoll
		}
		return 0
	}
	ensureTick(pollEvery())
	if !s.syncAutoActive() && s.syncActive() && !s.cs.paused.Load() {
		s.syncStep() // a question left open is shown again at the first tick
	}

	for {
		select {
		case <-s.rootCtx.Done():
			return
		case <-wake:
			was := every
			ensureTick(pollEvery())
			auto := s.syncAutoActive()
			s.cs.mu.Lock()
			now := s.cs.stepNow
			s.cs.stepNow = false
			s.cs.mu.Unlock()
			switch {
			case !s.syncActive():
				s.setSyncStatus(func(st *model.ConfigSyncStatus) { *st = model.ConfigSyncStatus{} })
				s.resetDataSync()
			case s.cs.paused.Load():
			case auto && (now || was != syncPoll):
				s.syncStep()
				s.dataSyncStep(true)
			case was == 0:
				s.dataSyncStep(false)
			}
		case <-tickCh:
			if !s.cs.paused.Load() {
				ensureTick(pollEvery())
				if !s.syncActive() {
					s.setSyncStatus(func(st *model.ConfigSyncStatus) { *st = model.ConfigSyncStatus{} })
					s.resetDataSync()
					continue
				}
				auto := s.syncAutoActive()
				s.syncStep()
				s.dataSyncStep(auto) // after syncStep: never under cs.runMu
			}
		}
	}
}

func (s *Service) syncSettings() model.ConfigSyncSettings {
	s.mu.Lock()
	set := s.state.settings.Sync
	s.mu.Unlock()
	return set
}

func (s *Service) syncActive() bool {
	set := s.syncSettings()
	return set.Mode == model.SyncICloud || (set.Mode == model.SyncFolder && strings.TrimSpace(set.Dir) != "")
}

func (s *Service) syncAutoActive() bool {
	set := s.syncSettings()
	return !set.Manual && (set.Mode == model.SyncICloud || (set.Mode == model.SyncFolder && strings.TrimSpace(set.Dir) != ""))
}

// syncStep looks at the folder once: loads an external change, asks
// iCloud for a missing file, writes a local change. In manual mode it only
// keeps a question that waits for the user in the status (askAbout), and takes
// what the passphrase entered here opens (fillAgain).
func (s *Service) syncStep() {
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	set := s.syncSettings()
	dir := s.syncDir(set)
	if dir == "" {
		s.unfollowFile() // iCloud Drive is away: what changes here meanwhile is not written
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { *st = model.ConfigSyncStatus{} })
		return
	}
	path := filepath.Join(dir, syncfile.FileName)
	asked := s.askedAbout(path)
	byHand := set.Manual && !asked
	if byHand && !s.filling(path) {
		s.pauseSync(dir, s.needKey()) // nothing else is done by itself here
		return
	}
	if s.syncPaused(dir) != nil {
		return // vaultlock.go
	}
	if s.syncFolderDenied(dir) {
		return // syncdenied.go
	}
	s.cs.mu.Lock()
	moved := s.cs.snapDir != "" && syncPathKey(s.cs.snapDir) != syncPathKey(dir)
	s.cs.mu.Unlock()
	if moved {
		s.resetSeal() // another folder: its file says whether it is sealed
	}
	now := s.d.now()
	snap := syncfile.Look(dir)

	s.cs.mu.Lock()
	if syncPathKey(s.cs.snapDir) != syncPathKey(dir) || !snap.Same(s.cs.snap) {
		s.cs.snap, s.cs.snapDir, s.cs.changedAt = snap, dir, now
	}
	debounce := s.cs.debounce
	if debounce == 0 {
		debounce = syncDebounce
	}
	stable := now.Sub(s.cs.changedAt) >= debounce
	dirty := s.cs.dirty
	s.cs.mu.Unlock()
	if !set.Manual {
		s.noteConflicts(snap.Conflicts)
	}

	switch {
	case snap.Placeholder && byHand:
		return
	case snap.Placeholder:
		s.unfollowFile() // what changes here until it is downloaded is not written
		s.askDownload(path)
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.State = model.SyncStateWaiting })
		return
	case !stable:
		return // still changing (another program writing it): look again later
	case byHand:
		s.fillByHand(dir, path, now)
		return
	case !asked && s.writeWaits(path, snap, now):
		return // notWritten
	case snap.Exists:
		own := s.checkSyncFile(dir, path, snap, now)
		if !set.Manual {
			s.renumber(dir)
		}
		if !own {
			return // loaded, refused, or held: nothing to write now
		}
		s.cs.mu.Lock()
		dirty = dirty || s.cs.dirty // it is back: written over at once
		s.cs.mu.Unlock()
	case asked:
		s.sayAsked()
		return
	default:
		dirty = true // no file (deleted, or never written): write this machine's
		s.releaseHeld()
	}
	if dirty {
		_ = s.writeSyncFile(dir) // notWritten says it
	}
}

// checkSyncFile looks at the sync file's content when it may have changed
// and reports whether the file is this machine's own (written or loaded
// here), so a local change may be written over it. An unknown content is
// loaded; one this machine refused is left alone until its retry is due. A
// file the user is asked about is nobody's own until one side is chosen, and
// one in a folder that could not be read is first compared with both sides.
func (s *Service) checkSyncFile(dir, path string, snap syncfile.Snapshot, now time.Time) bool {
	wall := time.Now() // file times are wall-clock times
	s.cs.mu.Lock()
	unchanged := !s.cs.readAt.IsZero() && syncPathKey(s.cs.readDir) == syncPathKey(dir) && snap.Same(s.cs.read) && wall.Sub(s.cs.readAt) < syncRecheck
	held := s.cs.held
	s.cs.mu.Unlock()
	if !s.sealPrimed() {
		unchanged = false // the file's encryption block must be read before anything is written
	}
	sameHeld := held.path != "" && syncPathKey(held.path) == syncPathKey(path)
	waiting := sameHeld && (held.retryAt.IsZero() || now.Before(held.retryAt))
	asked, stopped, filling := s.askedAbout(path), s.stoppedAt(path), s.filling(path)
	if unchanged && waiting {
		return false
	}
	if unchanged && !sameHeld && !asked && !stopped && !filling {
		return true
	}
	saves := s.cs.davSaves.Load()
	data, err := readSyncFile(path)
	if err != nil {
		s.unfollowFile() // what changes here until it can be read is not written
		if s.choiceUnwritten(path) {
			return false
		}
		s.syncFailed(path, "", fmt.Errorf(i18n.T("读取同步文件失败：%v"), err), 0)
		return false
	}
	s.cs.mu.Lock()
	s.cs.read, s.cs.readDir, s.cs.readAt = snap, dir, wall
	if age := wall.Sub(snap.ModTime); age < syncFreshFile {
		s.cs.readAt = time.Time{} // too fresh to trust its time: read again
	}
	s.cs.mu.Unlock()
	h := syncfile.Hash(data)
	if !sameHeld || held.hash != h || !waiting || held.retryAt.IsZero() {
		_, err := s.fileReturned(path, h, data, saves)
		if err == nil {
			_, err = s.takeRewritten(path, h, data)
		}
		if err != nil {
			s.noteStopped(dir) // it waits for the keychain
			s.refuseExternal(path, data, h, &retryError{err: err})
			return false
		}
	}
	followed := s.followFile(path)
	switch {
	case !asked && !stopped && h == s.knownHash(path) && (s.sealPrimed() && !filling || !sameHeld || held.hash != h || !waiting):
		// this machine's own file: learn whether it is sealed before
		// writing over it (the first step after a start)
		if err := s.ensureSealPrimed(path, data); err != nil {
			s.noteStopped(dir) // it waits for the keychain
			s.refuseExternal(path, data, h, &retryError{err: err})
			return false
		}
		if filling {
			s.fillAgain(dir, path, data, saves, true)
			return false
		}
		s.releaseHeld()
		s.Settle(UntilSyncConfirmed) // also one the previous run told of
		s.cs.mu.Lock()
		dirty := s.cs.dirty
		s.cs.mu.Unlock()
		if !dirty { // else writing it says how things are
			s.settleRefused()
			s.syncErrorOver()
		}
		return true
	case sameHeld && held.hash == h && waiting:
		return false // the version refused before; still not its turn
	case stopped && !asked:
		s.resumeInBackground(dir, path, snap, data, saves)
		return false
	case filling && !asked:
		s.fillAgain(dir, path, data, saves, true)
		if h != s.knownHash(path) && !s.filling(path) {
			s.cs.mu.Lock()
			s.cs.readAt = time.Time{} // the rest of it is still to be loaded
			s.cs.mu.Unlock()
		}
		return false
	case !asked && h != s.knownHash(path) && s.missedHere(path, followed, sameHeld && held.hash != h):
		s.askAbout(path, data, saves)
		return false
	}
	s.loadExternal(path, data, h, saves, true)
	return false
}

// followFile notes that the background looks after path from now on, and returns
// whether it did already. In manual mode it only looks while the user is asked,
// and writes nothing.
func (s *Service) followFile(path string) bool {
	key, manual := syncPathKey(path), s.syncSettings().Manual
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	was := s.cs.followed == key
	if s.cs.followed = key; manual {
		s.cs.followed = ""
	}
	return was
}

// unfollowFile has the next change of the file compared with this machine first
// (missedHere).
func (s *Service) unfollowFile() {
	s.cs.mu.Lock()
	s.cs.followed = ""
	s.cs.mu.Unlock()
}

// missedHere reports whether this machine has changes that waited for longer
// than a step, so that a new version of the file at path may not go over them
// unasked: they waited behind an older version (held), which nobody loaded, or
// the background was not there to write them (not followed), as before a
// restart, or while the file was away. What was changed in the last second is
// not one: there the file wins. But a WebDAV password that was entered is (enterPassword).
func (s *Service) missedHere(path string, followed, held bool) bool {
	s.cs.mu.Lock()
	s.loadSyncHashesLocked()
	agreed, known := s.cs.agreed[syncPathKey(path)]
	s.cs.mu.Unlock()
	if followed && !held && !(known && agreed == "") {
		return false
	}
	if !known && !held {
		return false // the state of an older version: as that did
	}
	return agreed == "" || s.localDigest() != agreed
}

// holdExternal records that the content hash at path was refused and
// stays in the folder: nothing is written there while it does. A
// retryable failure is scheduled to be loaded again.
func (s *Service) holdExternal(path, hash string, data []byte, retry bool, limit int) {
	now := s.d.now()
	s.cs.mu.Lock()
	h := heldFile{path: path, hash: hash, foreign: syncfile.Foreign(data)}
	if retry {
		if s.cs.held.path == path && s.cs.held.hash == hash {
			h.tries = s.cs.held.tries
		}
		if limit > 0 && h.tries >= limit {
			retry = false // tried often enough: it waits for the user now
		}
	}
	if retry {
		wait := syncRetryMax
		if h.tries < 6 {
			wait = min(syncRetryMin<<h.tries, syncRetryMax)
		}
		h.tries++
		h.retryAt = now.Add(wait)
	}
	s.cs.held = h
	s.cs.mu.Unlock()
}

// releaseHeld forgets the refused version: it loaded, was replaced, or
// the user decided. An unverified change waiting for the user is no
// longer pending either.
func (s *Service) releaseHeld() {
	s.cs.mu.Lock()
	pending := s.cs.held.pending || s.cs.st.Pending != nil
	refused := s.cs.held.path != ""
	s.cs.held = heldFile{}
	s.cs.mu.Unlock()
	if refused {
		s.settleRefused()
	}
	if pending {
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			st.Pending = nil
			if st.State == model.SyncStatePending {
				st.State = model.SyncStateOK
			}
		})
	}
}

// syncHeld returns the refused version in the way of writing path.
func (s *Service) syncHeld(path string) (heldFile, bool) {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return s.cs.held, s.cs.held.path == path
}

// heldNote is the line the status adds to a refusal: what this machine
// does with its own changes meanwhile.
func heldNote(h heldFile) string {
	switch {
	case h.foreign:
		return i18n.T("本机不会改写这份文件；在它被加载之前，本机的配置改动也不会写入同步文件夹。请先更新本机的 Lanflow。")
	case !h.retryAt.IsZero():
		return i18n.T("稍后会自动重试加载。在此之前本机不会覆盖这份文件，本机的配置改动也不会写入同步文件夹；如要以本机配置为准，请关闭配置同步后重新开启并选择「用本机配置覆盖文件」。")
	}
	return i18n.T("本机不会覆盖这份文件，本机的配置改动也暂不写入同步文件夹；请修正文件，或关闭配置同步后重新开启并选择「用本机配置覆盖文件」。")
}

// loadExternal processes a content of the file this machine has not
// seen: loads it, or records why not. A loaded content's hash is
// remembered, so it is not loaded again. A refused one is held instead
// (holdExternal): it is not this machine's file, so it is never written
// over, and it is tried again after a restart — or sooner, when the
// failure was this machine's and not the content's. saves is davSaves from before
// it was read; itself: prepared.itself.
func (s *Service) loadExternal(path string, data []byte, hash string, saves uint64, itself bool) {
	s.alog.Infof("config sync: %s changed (%s)", path, hash[:12])
	doc, warns, err := syncfile.DecodeWarn(data, defaultSettings())
	if err != nil {
		line := 0
		var se *syncfile.Error
		if errors.As(err, &se) {
			line = se.Line
		}
		s.holdExternal(path, hash, data, false, 0)
		s.syncRefused(path, err, line)
		return
	}
	for _, w := range warns {
		s.alog.Warnf("config sync: %s: %v", path, w)
	}
	key, err := s.keyFor(doc)
	if err != nil {
		s.noteStopped(filepath.Dir(path)) // it waits for the keychain
		s.refuseExternal(path, data, hash, &retryError{err: err})
		return
	}
	s.sawSeal(path, hash, doc)
	plain, _ := unsealDocWithKey(doc, key.key)
	current := syncPathKey(s.syncDir(s.syncSettings())) == syncPathKey(filepath.Dir(path))
	if s.askedAbout(path) {
		if current && s.settleSame(path, hash, doc, plain, key, saves) {
			return
		}
		reason := s.verifySyncDoc(filepath.Dir(path), doc, key.key)
		if reason == "" {
			reason = model.SyncPendingBoth
		}
		s.pendExternal(path, data, hash, plain, reason)
		return
	}
	// Turned off, or on to another folder, while this one was read, which takes
	// no lock. After askedAbout: that ends the question too.
	if !current {
		return
	}
	if hash != s.knownHash(path) {
		// Another device's change (or anyone's who can write the folder):
		// loaded only when verified (specs/sync-integrity §2).
		if reason := s.verifySyncDoc(filepath.Dir(path), doc, key.key); reason != "" {
			if !s.settleSame(path, hash, doc, plain, key, saves) {
				s.pendExternal(path, data, hash, plain, reason)
			}
			return
		}
	}
	res, agreed, err := s.loadFile(path, plain, itself)
	if err != nil {
		s.refuseExternal(path, data, hash, err)
		return
	}
	s.syncLoaded(path, hash, doc, key, res, saves, agreed)
	if res.Applied {
		s.alog.Infof("config sync: loaded %s: %s", path, res.Summary)
		s.Raise(NewNotice(EvSyncLoaded, i18n.T("配置已从其他设备同步"), res.Summary))
	}
}

// refuseExternal holds a content of the sync file that applyDoc refused
// and says why, with the line when the error points at one.
func (s *Service) refuseExternal(path string, data []byte, hash string, err error) {
	line := 0
	var de *docError
	if errors.As(err, &de) {
		line = syncfile.LineOf(data, de.path)
	}
	retry, limit := retryable(err)
	var fill *fillError
	if errors.As(err, &fill) || hash == s.knownHash(path) && s.filling(path) {
		retry, limit = true, 0 // only what the passphrase opens is to come
	}
	s.holdExternal(path, hash, data, retry, limit)
	s.syncRefused(path, err, line)
}

// syncLoaded records doc, the content hash of the sync file at path, as
// loaded onto this machine (res, agreed: loadDoc) with key: it is this
// machine's file now. Any held or pending version is released.
func (s *Service) syncLoaded(path, hash string, doc syncfile.Doc, key docKey, res model.ConfigApplyResult, saves uint64, agreed string) {
	s.settleFile(path, hash, doc, key.key, fileLoaded, saves, agreed)
	s.releaseHeld()
	s.primeSeal(hash, doc, key, true)
	now := s.d.now()
	missing := s.missingSecrets(doc)
	s.cs.mu.Lock()
	s.cs.canon = syncfile.Unstamped(doc)
	// a canonical rewrite is due when the file is not (comments, plain
	// links, settings out of range): the writer compares texts
	s.cs.dirty = true
	s.cs.unwritten = unwritten{}
	s.cs.notified = ""
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		st.State, st.Error, st.ErrorLine, st.Pending = model.SyncStateOK, "", 0, nil
		st.MissingSecrets, st.MissingNodeSecrets, st.WebDAVPasswordMissing = missing.subs, missing.nodes, missing.webdav
		if res.Applied {
			st.LastAppliedAt, st.Summary = now, res.Summary
		}
	})
}

// pendExternal holds an unverified content of the sync file (reason, a
// model.SyncUnverified*) for the user: it is not loaded, and, as for a
// refused one, this machine neither writes over the file nor writes its
// own changes until the user confirms it (ConfirmSyncFile), overwrites it
// (SyncConfigNow push) or another version replaces it. A content that
// would be refused anyway is refused as before. Where the user had it written
// over and that failed, the status goes on saying why, and they are not told
// again.
func (s *Service) pendExternal(path string, data []byte, hash string, plain syncfile.Doc, reason string) {
	dry, err := s.applyDoc(plain, true)
	if err != nil {
		s.refuseExternal(path, data, hash, err)
		return
	}
	s.holdExternal(path, hash, data, false, 0)
	s.noteResumed(path) // it is known what came of the file: it waits
	p := &model.SyncPending{Hash: hash, Reason: reason, Detail: pendingDetail(reason), Summary: dry.Summary,
		Changed: append([]string(nil), dry.Changed...)}
	failed := s.choiceUnwritten(path)
	s.cs.mu.Lock()
	s.cs.held.pending = true
	_, stands := s.standing(EvSyncPending) // withdrawn, as by turning sync off: said again
	again := stands && s.cs.pendingNoted == hash
	s.cs.pendingNoted = hash
	if !failed {
		s.cs.notified = ""
	}
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		if st.Pending = p; !failed {
			st.State, st.Error, st.ErrorLine = model.SyncStatePending, "", 0
		}
	})
	s.alog.Warnf("config sync: %s changed (%s) but is not verified (%s); waiting for the user", path, hash[:12], reason)
	if !again && !failed {
		why, detail := i18n.T("另一台设备的改动没有通过验证，还没加载。"), p.Detail
		if reason == model.SyncPendingBoth {
			why = detail
		} else if s.pendingLocal(path) {
			why, detail = why+"\n"+changedHereToo(), detail+"\n"+changedHereToo()
		}
		n := NewNotice(EvSyncPending, i18n.T("同步需要你确认"), why)
		n = n.ForCase(hash)
		n.Raw = detail + "\n" + i18n.T("改动没有加载。请在「设置 › 同步 › 配置同步」中查看改动，确认后加载，或用本机配置覆盖文件；在此之前本机不会覆盖这份文件，本机的配置改动也暂不写入。")
		s.Raise(n)
	}
}

// choiceUnwritten reports whether the user had the file at path written over and
// that failed. Until one side is chosen and done, the status goes on saying why
// it did, and offers both.
func (s *Service) choiceUnwritten(path string) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return s.cs.unwritten.chosen && s.cs.unwritten.path == path && s.cs.st.WriteFailed
}

// syncRefused is syncFailed for a version of the file that was refused
// and is now held: the status also says what happens to local changes.
func (s *Service) syncRefused(path string, err error, line int) {
	h, _ := s.syncHeld(path)
	if s.choiceUnwritten(path) {
		s.cs.mu.Lock()
		s.cs.held.pending = true
		s.cs.mu.Unlock()
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			st.Pending = &model.SyncPending{Hash: h.hash, Reason: model.SyncPendingBoth, Detail: err.Error()}
		})
		s.alog.Warnf("config sync: %s refused: %v", path, err)
		return
	}
	// a change that was waiting for the user is replaced by this one
	s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.Pending = nil })
	s.Settle(UntilSyncConfirmed) // also one the previous run told of
	s.syncFailed(path, h.hash, fmt.Errorf("%w\n%s", err, heldNote(h)), line)
}

// syncFailed records a refused change (or an I/O failure) for the status
// and shows it once as a notice.
func (s *Service) syncFailed(path, hash string, err error, line int) {
	if s.syncError(err, line, false) {
		s.alog.Warnf("config sync: %s refused: %v", path, err)
		detail := s.afterChange(err, i18n.T("仍在使用本机的配置。"))
		s.Raise(NewNotice(EvSyncRefused, i18n.T("同步的配置没有加载"), detail).Because(err).ForCase(hash))
	}
}

// syncError puts err in the status and reports whether it is to be told: not
// the same again. write: it is this machine's configuration that was not
// written, not the file's that was not loaded.
func (s *Service) syncError(err error, line int, write bool) bool {
	msg := err.Error()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		st.State, st.Error, st.ErrorLine, st.WriteFailed, st.Paused = model.SyncStateError, msg, line, write, false
	})
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	again := s.cs.notified == msg
	s.cs.notified = msg
	return !again
}

// unwritten is a write of the sync file that failed.
type unwritten struct {
	path    string
	chosen  bool              // the user chose it over the file, and is asked again
	snap    syncfile.Snapshot // the folder then
	tries   int
	retryAt time.Time // zero = at the next step
}

// unwrittenError is what notWritten was told of, and returns.
type unwrittenError struct{ err error }

func (e *unwrittenError) Error() string { return e.err.Error() }
func (e *unwrittenError) Unwrap() error { return e.err }

// notWritten is how writing this machine's configuration to path ends with err:
// what changed here is still to be written, and by then the file may have
// changed too, so both are compared first (noteStopped). The background tries
// again later and later (writeWaits); the user, whenever they ask. What it
// returns is told when it raised the notice now.
func (s *Service) notWritten(path string, err error) error {
	dir, chosen := filepath.Dir(path), s.askedAbout(path)
	s.noteStopped(dir)
	snap, now := syncfile.Look(dir), s.d.now()
	s.cs.mu.Lock()
	s.cs.dirty = true
	u := unwritten{path: path, chosen: chosen, snap: snap}
	if s.cs.unwritten.path == path {
		u.tries = s.cs.unwritten.tries
	}
	wait := syncRetryMax
	if u.tries < 6 {
		wait = min(syncRetryMin<<u.tries, syncRetryMax)
	}
	u.tries++
	u.retryAt = now.Add(wait)
	s.cs.unwritten = u
	s.cs.mu.Unlock()
	if s.syncError(err, 0, true) {
		s.alog.Warnf("config sync: %s not written: %v", path, err)
		n := NewNotice(EvSyncRefused, i18n.T("配置没有同步"), "").Because(err)
		s.Raise(n)
		return asToldBy(n, &unwrittenError{err})
	}
	return &unwrittenError{err}
}

// writeWaits reports whether path is left alone for now, as writing it has
// failed: not once the folder is another than then.
func (s *Service) writeWaits(path string, snap syncfile.Snapshot, now time.Time) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	u := s.cs.unwritten
	return u.path == path && now.Before(u.retryAt) && snap.Same(u.snap)
}

// written is that the sync file has what this machine has: what came before is
// over.
func (s *Service) written() {
	s.cs.mu.Lock()
	s.cs.unwritten = unwritten{}
	s.cs.mu.Unlock()
	s.releaseHeld()
	s.settleRefused()
	s.syncErrorOver()
}

// writeError is err, of writing path, without the name of the temporary file,
// which is another each time: the same reason is told once.
func writeError(path string, err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		err = &fs.PathError{Op: pe.Op, Path: path, Err: pe.Err}
	case errors.As(err, &le):
		err = &fs.PathError{Op: le.Op, Path: path, Err: le.Err}
	}
	return fmt.Errorf(i18n.T("写入同步文件失败：%v"), err)
}

// settleRefused withdraws the notice of syncFailed: the file that was refused
// is gone, or can be read and written again.
func (s *Service) settleRefused() {
	s.cs.mu.Lock()
	s.cs.notified = ""
	s.cs.mu.Unlock()
	s.Settle(UntilSyncLoaded)
}

type missingInfo struct {
	subs   []string
	nodes  []string
	webdav bool
}

// missingSecrets lists what the file references that this machine's
// keychain lacks.
func (s *Service) missingSecrets(doc syncfile.Doc) missingInfo {
	var m missingInfo
	for _, sub := range s.d.store.List() {
		if sub.Source == urlSubscriptionK && sub.URL == "" {
			m.subs = append(m.subs, sub.Name)
		}
	}
	m.nodes = s.nodesLacking(s.d.store.ManualNodes())
	if doc.WebDAVPassword != "" && !s.WebDAVInfo().HasPassword && s.resolveRef(doc.WebDAVPassword, refWebDAV) == "" {
		m.webdav = true
	}
	return m
}

func (s *Service) markSyncDirty() {
	s.cs.mu.Lock()
	s.cs.dirty = true
	s.cs.edits++
	s.cs.mu.Unlock()
}

// takeDirty clears the mark of a local change and returns it. That comes before
// this machine's configuration is read (localSyncDoc, which may wait for the
// keychain): what is changed from then on is marked again.
func (s *Service) takeDirty() (was bool) {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	was, s.cs.dirty = s.cs.dirty, false
	return was
}

// markDirty has the next step compare and write, for what is no local change.
func (s *Service) markDirty() {
	s.cs.mu.Lock()
	s.cs.dirty = true
	s.cs.mu.Unlock()
}

// pendingSeen is an answer of pendingLocal, and what it was found of.
type pendingSeen struct {
	valid   bool
	edits   uint64
	agreed  string
	pending bool
}

// pendingLocal reports whether this machine has something that the file at path
// lacks, by comparing: no when the two were never one here, or it cannot be read
// now. Cheap while nothing changes, as the window asks on every frame.
func (s *Service) pendingLocal(path string) bool {
	if s.configLocked() != nil {
		return false
	}
	s.cs.mu.Lock()
	s.loadSyncHashesLocked()
	agreed, known := s.cs.agreed[syncPathKey(path)]
	edits, seen := s.cs.edits, s.cs.pendingSeen
	s.cs.mu.Unlock()
	switch {
	case !known:
		return false
	case seen.valid && seen.edits == edits && seen.agreed == agreed:
		return seen.pending
	}
	digest := s.localDigest()
	seen = pendingSeen{valid: true, edits: edits, agreed: agreed, pending: digest != "" && digest != agreed}
	s.cs.mu.Lock()
	s.cs.pendingSeen = seen
	s.cs.mu.Unlock()
	return seen.pending
}

// localSyncDoc builds the lanflow.yaml document of this machine's current
// configuration (storing any new link/node secrets in the keychain and
// applying the active seal state), not stamped yet: compare it with
// syncfile.Unstamped, stamp it (stampLocalDoc) only to write it. digest is
// digestOf the configuration it was built of. runMu held.
func (s *Service) localSyncDoc() (doc syncfile.Doc, digest string) {
	missing := s.missingNodeRefs() // before the nodes: one filled in meanwhile is not missing in either
	st := s.snapshotLocal()
	digest = s.digestOf(st)
	if err := s.storeLinkSecrets(st.subs); err != nil {
		s.alog.Warnf("config sync: keychain: %v (the file keeps keychain references; this machine keeps its links)", err)
	}
	if err := s.storeManualNodeSecrets(st.manualNodes); err != nil {
		s.alog.Warnf("config sync: keychain manual nodes: %v (the file keeps keychain references; this machine keeps its credentials)", err)
	}
	doc = buildDoc(st, linksKeychain)
	keepMissing(&doc, missing)
	if s.WebDAVInfo().HasPassword {
		doc.WebDAVPassword = syncfile.WebDAVPasswordRef
	}
	if s.sealOn() {
		s.sealDoc(&doc, st.subs, st.manualNodes, s.passwordToSeal(doc.WebDAVPassword != ""))
	}
	return doc, digest
}

// fileHolds reports whether old, the bytes of the sync file at path, already holds
// local (syncfile.Unstamped of this machine's document) as this machine
// would write it: the same configuration, stamped under this machine's
// key when it has one, so writing would change nothing. One that has lost its
// passphrase does not (unsealedSince). It also returns the file's document (nil
// when it does not decode).
func (s *Service) fileHolds(path string, old, local []byte) (bool, *syncfile.Doc) {
	doc, err := syncfile.Decode(old, defaultSettings())
	if err != nil {
		return false, nil
	}
	if !bytes.Equal(syncfile.Unstamped(doc), local) {
		return false, &doc
	}
	if doc.Encryption == nil {
		return !s.unsealedSince(path, syncfile.Hash(old), doc), &doc
	}
	key := s.sealKey()
	return key == nil || syncfile.VerifyDoc(doc, key) == nil, &doc
}

// fileIsOurs reports whether the sync file at path is what this machine would
// write now (fileHolds). runMu held.
func (s *Service) fileIsOurs(path string) (bool, error) {
	data, err := readSyncFile(path)
	if err != nil {
		return false, nil // reading it again reports that
	}
	if err := s.ensureSealPrimed(path, data); err != nil {
		return false, s.authNeeded(err)
	}
	doc, _ := s.localSyncDoc()
	holds, _ := s.fileHolds(path, data, syncfile.Unstamped(doc))
	return holds, nil
}

// stampLocalDoc stamps doc, about to be written to the folder dir over
// the file old (nil = none or unreadable), with the next write sequence
// number and its MAC when this machine has the file's key, and returns
// the number (0 = not stamped: no passphrase, or locked). The number is
// one past both the highest accepted here and the current file's, when
// that one verifies. runMu held.
func (s *Service) stampLocalDoc(dir string, doc *syncfile.Doc, old *syncfile.Doc) int {
	if doc.Encryption == nil {
		return 0
	}
	key := s.sealKey()
	if key == nil {
		return 0 // locked: written without a MAC (sealDoc cleared the stamp)
	}
	seq := s.acceptedSeq(dir)
	if old != nil && old.Encryption != nil && old.Encryption.Seq > seq && syncfile.VerifyDoc(*old, key) == nil {
		seq = old.Encryption.Seq
	}
	seq++
	if err := syncfile.StampDoc(doc, key, seq); err != nil {
		s.alog.Warnf("config sync: sign the sync file: %v", err)
		return 0
	}
	return seq
}

// writeSyncFile writes this machine's configuration when its canonical
// text (without the stamp) changed since the last write or load, but not over
// a file the user is still asked about. The error is why the file does not have
// it now; it is told already, and errSyncMoved is that another version came,
// which the next step looks at. runMu held.
func (s *Service) writeSyncFile(dir string) error {
	if s.askedAbout(filepath.Join(dir, syncfile.FileName)) {
		return nil
	}
	return s.writeChosen(dir)
}

// writeChosen is writeSyncFile when the user has just decided for what this
// machine has. The question is over once it is written, not before: a write
// that fails leaves both sides as they are. runMu held.
func (s *Service) writeChosen(dir string) error {
	defer s.dropAssumed() // it was not written
	if err := s.syncPaused(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, syncfile.FileName)
	if !s.sealPrimed() || s.sealOfAnother(path) {
		old, err := readSyncFile(path)
		switch {
		case err == nil:
			err = s.ensureSealPrimed(path, old)
		case errors.Is(err, fs.ErrNotExist):
			if err = s.takeGoneSeal(path, nil); err == nil && !s.sealAssumed() && !s.sealPrimed() {
				s.useSeal(nil, docKey{}, true)
			}
		default:
			err = nil // reading it again reports that
		}
		if err != nil {
			return s.notWritten(path, err)
		}
	}
	saves, low := s.cs.davSaves.Load(), s.isLow(path)
	s.takeDirty()
	doc, agreed := s.localSyncDoc()
	data := syncfile.Unstamped(doc)
	s.cs.mu.Lock()
	over := s.cs.over
	same := !low && over == "" && bytes.Equal(data, s.cs.canon) && s.cs.snap.Exists
	failed := s.cs.st.Error != "" || s.cs.unwritten.path != ""
	s.cs.mu.Unlock()
	if same {
		// What changed is not in the file's text, as a link that is only a
		// reference there: the file, still the same one, has all of it.
		if failed || s.agreedDigest(path) != agreed || s.stoppedAt(path) {
			if old, err := readSyncFile(path); err == nil && syncfile.Hash(old) == s.knownHash(path) {
				s.noteAgreed(path, agreed, saves)
				s.written()
			}
		}
		return nil
	}
	var oldDoc *syncfile.Doc
	old, err := readSyncFile(path)
	if err == nil && s.sealAssumed() { // it has come just now
		s.dropAssumed()
		s.markDirty()
		return s.writeChosen(dir)
	}
	if err == nil {
		holds, od := s.fileHolds(path, old, data)
		low = low && holds && s.lowNumber(dir, *od, s.sealKey())
		taken := notTaken
		if holds && !low {
			taken = s.settleFile(path, syncfile.Hash(old), *od, s.sealKey(), fileFound, saves, agreed)
		}
		if taken != notTaken {
			// already there (a restart, or another machine wrote the same)
			s.cs.mu.Lock()
			s.cs.canon, s.cs.over = data, ""
			s.cs.dirty = s.cs.dirty || taken == keptOwn // the next step writes the password
			s.cs.mu.Unlock()
			s.written()
			return nil
		}
		oldDoc = od
		ours := low || s.replaceable(old, od)
		if !ours {
			switch taken, err := s.takeRewritten(path, syncfile.Hash(old), old); {
			case err != nil:
				return s.notWritten(path, err)
			case taken:
				return s.writeChosen(dir)
			}
		}
		if !ours && syncfile.Hash(old) != s.knownHash(path) {
			// A version this machine neither wrote nor loaded: one it
			// refused, or one that arrived since the last look. It is
			// never replaced from here (another device's changes would be
			// rolled back everywhere); the next step compares it with what
			// is here (missedHere), and until it is dealt with the local
			// change waits.
			s.cs.mu.Lock()
			s.cs.dirty = true
			s.cs.readAt = time.Time{}
			s.cs.followed = ""
			s.cs.mu.Unlock()
			s.alog.Warnf("config sync: %s holds a version this machine did not load; not writing over it", path)
			return errSyncMoved
		}
		if !ours {
			// a version this machine loaded but did not write (a
			// hand-edited file, now rewritten canonically): keep it
			if err := s.backupSyncFile(path, old); err != nil {
				s.alog.Warnf("config sync: %v", err)
			}
		}
	}
	low = low && err == nil
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.notWritten(path, fmt.Errorf(i18n.T("无法创建同步文件夹：%v"), err))
	}
	seq := s.stampLocalDoc(dir, &doc, oldDoc)
	out := syncfile.Encode(doc)
	undo := s.noteWriting(path, syncfile.Hash(out), doc, agreed, errors.Is(err, fs.ErrNotExist))
	replaced := err == nil && syncfile.Hash(old) != s.knownHash(path)
	if err := writeFileAtomic(path, out, 0o600); err != nil {
		undo()
		if low { // only its number would have been another
			s.cs.mu.Lock()
			s.cs.low = ""
			s.cs.mu.Unlock()
			s.alog.Warnf("config sync: %s not written once more: %v", path, err)
			return s.writeChosen(dir)
		}
		return s.notWritten(path, writeError(path, err))
	}
	if replaced {
		s.forgetGone(path) // the user has chosen this machine's
	}
	s.settleFile(path, syncfile.Hash(out), doc, s.sealKey(), fileWritten, saves, agreed)
	s.invalidateICloudCache()
	now := s.d.now()
	snap := syncfile.Look(dir)
	s.cs.mu.Lock()
	s.cs.canon, s.cs.over = data, ""
	s.cs.snap, s.cs.snapDir, s.cs.changedAt = snap, dir, time.Time{}
	s.cs.readAt = time.Time{} // what was read before is another file, and may come back as it was
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.LastWrittenAt = now })
	s.written()
	s.alog.Infof("config sync: wrote %s (%d bytes, seq %d)", path, len(out), seq)
	return nil
}

// replaceable reports whether old, the content of the sync file (od, nil: it
// does not decode), is what the user has replaced, or the text that this machine
// wrote or loaded last.
func (s *Service) replaceable(old []byte, od *syncfile.Doc) bool {
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	return s.cs.over != "" && syncfile.Hash(old) == s.cs.over || bytes.Equal(old, s.cs.canon) ||
		od != nil && bytes.Equal(syncfile.Unstamped(*od), s.cs.canon)
}

// askDownload asks iCloud to download the file behind a placeholder,
// at most every syncDownloadRetry.
func (s *Service) askDownload(path string) {
	now := s.d.now()
	s.cs.mu.Lock()
	due := s.cs.askedAt.IsZero() || now.Sub(s.cs.askedAt) >= syncDownloadRetry
	if due {
		s.cs.askedAt = now
	}
	dl := s.cs.download
	s.cs.mu.Unlock()
	if !due {
		return
	}
	if dl == nil {
		dl = platformDownloadICloud
	}
	s.alog.Infof("config sync: %s is not downloaded yet; asking iCloud", path)
	if err := dl(path); err != nil {
		s.alog.Warnf("config sync: iCloud download %s: %v", path, err)
	}
}

// noteConflicts records the conflict copies and shows a notice when a
// new set appears.
func (s *Service) noteConflicts(names []string) {
	key := fmt.Sprint(names)
	_, stands := s.standing(EvSyncCopies)
	s.cs.mu.Lock()
	changed := s.cs.conflicts != key
	s.cs.conflicts = key
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.Conflicts = append([]string(nil), names...) })
	switch {
	case len(names) == 0:
		s.Settle(UntilSyncCopiesGone)
	case changed || !stands: // sync was off meanwhile
		n := NewNotice(EvSyncCopies, i18n.T("同步文件有冲突"), i18n.Tn(len(names), "有 %d 个副本，选一个保留。", len(names)))
		n = n.ForCase(names...)
		n.Raw = strings.Join(names, "\n")
		s.Raise(n)
	}
}

// setSyncStatus changes the cached status and emits TopicSettings when
// it changed.
func (s *Service) setSyncStatus(fn func(*model.ConfigSyncStatus)) {
	s.cs.mu.Lock()
	before := s.cs.st
	before.Conflicts = append([]string(nil), before.Conflicts...)
	before.MissingSecrets = append([]string(nil), before.MissingSecrets...)
	before.MissingNodeSecrets = append([]string(nil), before.MissingNodeSecrets...)
	fn(&s.cs.st)
	s.cs.st.WriteFailed = s.cs.st.WriteFailed && s.cs.st.Error != ""
	s.cs.st.Paused = s.cs.st.Paused && s.cs.st.Error != ""
	if !s.cs.st.Paused {
		s.cs.st.NewKeyBackups = 0
	}
	changed := !reflect.DeepEqual(normalStatus(before), normalStatus(s.cs.st))
	ok, pending := s.cs.st.State == model.SyncStateOK, s.cs.st.Pending != nil
	s.cs.mu.Unlock()
	if !pending && (ok || before.Pending != nil) {
		s.Settle(UntilSyncConfirmed)
	}
	if !pending && ok {
		s.Settle(UntilSyncLoaded)
	}
	if changed {
		s.em.emit(TopicSettings)
	}
}

// normalStatus is st with empty lists as nil, so comparing two statuses
// compares what they say.
func normalStatus(st model.ConfigSyncStatus) model.ConfigSyncStatus {
	if len(st.Conflicts) == 0 {
		st.Conflicts = nil
	}
	if len(st.MissingSecrets) == 0 {
		st.MissingSecrets = nil
	}
	if len(st.MissingNodeSecrets) == 0 {
		st.MissingNodeSecrets = nil
	}
	return st
}

// ---- API ----

// ConfigSyncStatus implements API.ConfigSyncStatus (cheap read).
func (s *Service) ConfigSyncStatus() model.ConfigSyncStatus {
	set := s.Settings().Sync
	s.cs.mu.Lock()
	st := s.cs.st
	st.Conflicts = append([]string(nil), st.Conflicts...)
	st.MissingSecrets = append([]string(nil), st.MissingSecrets...)
	st.MissingNodeSecrets = append([]string(nil), st.MissingNodeSecrets...)
	if st.Pending != nil {
		p := *st.Pending
		p.Changed = append([]string(nil), p.Changed...)
		st.Pending = &p
	}
	st.Data = s.cs.data.st
	s.cs.mu.Unlock()
	st.Mode = set.Mode
	st.AutoSync = !set.Manual
	// Only iCloud sync reads the folders of iCloud Drive for a status: they
	// are the system's to allow (LookForICloud).
	if set.Mode == model.SyncICloud {
		st.ICloudDir, st.ICloudHasFile = s.iCloudInfo()
	} else {
		s.cs.mu.Lock()
		st.ICloudDir, st.ICloudHasFile, st.ICloudUnknown = s.cs.icloudDir, s.cs.icloudHasFile, !s.cs.icloudLooked
		s.cs.mu.Unlock()
	}
	st.ICloudAvailable = st.ICloudDir != ""
	st.Dir = s.syncDir(set)
	if st.Dir == "" {
		return model.ConfigSyncStatus{
			State:           model.SyncStateOff,
			ICloudUnknown:   st.ICloudUnknown,
			ICloudAvailable: st.ICloudAvailable,
			ICloudDir:       st.ICloudDir,
			ICloudHasFile:   st.ICloudHasFile,
			Mode:            set.Mode,
			AutoSync:        st.AutoSync,
		}
	}
	st.Path = filepath.Join(st.Dir, syncfile.FileName)
	st.PendingLocal = !st.AutoSync && s.pendingLocal(st.Path)
	st.MissingNodeSecrets = nil
	if s.configLocked() == nil { // else none can be read
		st.MissingNodeSecrets = s.nodesLacking(s.ManualNodes())
	}
	if st.State == "" {
		st.State = model.SyncStateOK
	}
	s.sealStatus(&st)
	if st.Pending != nil && st.Pending.Reason != model.SyncPendingBoth && s.pendingLocal(st.Path) {
		st.Pending.Detail += "\n" + changedHereToo()
	}
	if !st.Paused && s.syncDeniedAt(st.Dir) { // the key comes first, then the folder
		st.State, st.Denied, st.Error, st.ErrorLine = model.SyncStateError, true, errSyncDenied().Error(), 0
	}
	return st
}

// SetConfigSync implements API.SetConfigSync: turns sync on (mode
// model.SyncICloud, or model.SyncFolder with dir) or off. When the folder
// has a lanflow.yaml that differs from this machine's configuration,
// choice says which wins (model.SyncUseFile / SyncUseLocal); without one
// it returns ErrConfigSyncChoice and changes nothing.
func (s *Service) SetConfigSync(mode, dir, choice string) (err error) {
	defer func() { s.logOp("set config sync "+mode, err) }()
	prevSync := s.Settings().Sync
	want := model.ConfigSyncSettings{Mode: mode, Manual: prevSync.Manual}
	switch mode {
	case model.SyncOff:
		saveSyncDirBookmark(s.opt.DataDir, "")
		err := s.updateSettings(func(set *model.Settings) { set.Sync = model.ConfigSyncSettings{} })
		s.resetSeal()
		s.forgetGoneSeal(s.syncDir(prevSync))
		s.releaseHeld()
		s.forgetAsking()
		s.cs.mu.Lock()
		s.cs.over = ""
		s.cs.unwritten = unwritten{}
		s.cs.mu.Unlock()
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { *st = model.ConfigSyncStatus{} })
		s.forgetSyncDenied()
		s.em.emit(TopicSettings)
		return err
	case model.SyncICloud:
		s.rereadICloud()
		if s.iCloudDir() == "" {
			return errors.New(i18n.T("没有找到 iCloud 云盘文件夹。请在系统设置中登录 iCloud 并打开 iCloud 云盘。"))
		}
	case model.SyncFolder:
		dir = filepath.Clean(dir)
		if dir == "" || !filepath.IsAbs(dir) {
			return errors.New(i18n.T("请选择同步文件夹。"))
		}
		want.Dir = dir
	default:
		return fmt.Errorf("unknown sync mode %q", mode)
	}
	if err := s.loadsLocked(); err != nil {
		return err
	}
	target := s.syncDir(want)
	if err := os.MkdirAll(target, 0o700); err != nil {
		return fmt.Errorf(i18n.T("无法创建同步文件夹：%v"), err)
	}
	if _, err := syncReadDir(target); errors.Is(err, fs.ErrPermission) {
		return errSyncDenied() // nothing changes: the folder before stays
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	defer func() {
		if err == nil {
			s.renumber(target)
		}
	}()
	nowSync := s.syncSettings()
	again := nowSync.Mode == mode && syncPathKey(s.syncDir(nowSync)) == syncPathKey(target) // the folder synced with now
	path := filepath.Join(target, syncfile.FileName)
	// Picked again because it could not be read (重新选择…): sync takes up
	// where it stopped.
	if again && choice == "" && s.stoppedAt(path) {
		if mode == model.SyncFolder {
			saveSyncDirBookmark(s.opt.DataDir, target)
		}
		s.forgetSyncDenied()
		saves, snap := s.cs.davSaves.Load(), syncfile.Look(target)
		s.noteConflicts(snap.Conflicts)
		if snap.Placeholder {
			s.askDownload(path)
			s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.State = model.SyncStateWaiting })
			return nil // the background goes on once it is here
		}
		if err := s.resumeSyncLocked(target, path, snap, saves, false); err != nil {
			return err
		}
		s.em.emit(TopicSettings)
		return nil
	}
	snap := syncfile.Look(target)
	if snap.Placeholder {
		s.askDownload(path)
		return errors.New(i18n.T("iCloud 正在下载同步文件夹中已有的 lanflow.yaml，请稍后再试。"))
	}
	saves := s.cs.davSaves.Load()
	// Picked again, with nothing to choose between: as sync itself compares, for
	// which a password this machine has yet to get is no difference.
	if again && choice == "" {
		// First where it comes from: comparing takes its passphrase for this machine's.
		if data, err := readSyncFile(path); err == nil {
			ask, err := s.fileReturned(path, syncfile.Hash(data), data, saves)
			if err != nil {
				return s.authNeeded(err)
			}
			if ask && s.askAbout(path, data, saves) {
				return ErrConfigSyncChoice
			}
		}
		ours, err := s.fileIsOurs(path)
		if err != nil {
			return err
		}
		if ours {
			if mode == model.SyncFolder {
				saveSyncDirBookmark(s.opt.DataDir, target)
			}
			_, err := s.syncBothLocked(target, path, snap, saves, false, false)
			s.em.emit(TopicSettings)
			return err
		}
	}
	local := s.snapshotLocal()
	localDoc := buildDoc(local, linksKeychain)
	agreed := "" // when the file is used: digestOf what this machine has then
	var fileData []byte
	var fileDoc syncfile.Doc
	var fileKey docKey // this machine's for fileDoc
	fileOK := false    // the file is there and decodes
	found := false     // and is what this machine has
	unsealed := false  // and has lost its passphrase
	another := false   // and is under another than this machine has written it with since it was gone
	if snap.Exists {
		fileData, err = readSyncFile(path)
		if err != nil {
			return fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
		}
		var derr error
		fileDoc, derr = syncfile.Decode(fileData, defaultSettings())
		if fileOK = derr == nil; fileOK {
			s.sawSeal(path, syncfile.Hash(fileData), fileDoc)
			unsealed = s.unsealedSince(path, syncfile.Hash(fileData), fileDoc)
			if another = again && s.goneUnderAnother(path, fileDoc); another {
				if err := s.takeGoneSeal(path, fileData); err != nil {
					return s.authNeeded(err)
				}
			}
		}
		same := fileOK && !unsealed && !another && bytes.Equal(syncfile.Encode(stripPassword(refsOnly(fileDoc))), syncfile.Encode(localDoc))
		if fileOK && (same || choice == model.SyncUseFile || choice == model.SyncUseLocal) {
			if fileKey, err = s.keyFor(fileDoc); err != nil {
				return s.authNeeded(err)
			}
			if same {
				accepted := choice == model.SyncUseFile || s.fileAccepted(path, syncfile.Hash(fileData), fileDoc, fileKey.key)
				differ, err := s.sealedDiffer(fileDoc, fileKey.key, local, accepted)
				if err != nil {
					return s.authNeeded(err)
				}
				same = !differ
			}
		}
		switch {
		case same:
			choice, found = model.SyncUseFile, true // nothing to merge
			agreed = s.digestOf(local)
		case choice == model.SyncUseFile && derr != nil:
			return fmt.Errorf(i18n.T("同步文件无效，无法使用：%v"), derr)
		case choice == model.SyncUseFile:
			plain, _ := unsealDocWithKey(fileDoc, fileKey.key)
			if _, agreed, err = s.applyDocIn(plain, false, target, false); err != nil {
				return fmt.Errorf(i18n.T("同步文件中的配置未能加载：%v"), err)
			}
		case choice == model.SyncUseLocal:
			if syncfile.Foreign(fileData) {
				return errSyncForeign // not even on request: see syncfile.Foreign
			}
			if _, pw := unsealDocWithKey(fileDoc, fileKey.key); pw != "" {
				// as for an upload; what it is counts once sync is on
				if _, err := s.readSecret(s.webdavSlot(), true); err != nil {
					return s.authNeeded(err)
				}
			}
			if err := s.backupSyncFile(path, fileData); err != nil {
				return err
			}
		default:
			if again && !s.askAbout(path, fileData, saves) {
				return nil
			}
			return ErrConfigSyncChoice
		}
	}
	// Until the file has this machine's configuration, also over a restart, it
	// is asked about and never loaded over what the user chose.
	overwrite := snap.Exists && choice == model.SyncUseLocal
	asked := overwrite && s.noteAsking(path, true)
	if err := s.updateSettings(func(set *model.Settings) { set.Sync = want }); err != nil {
		if overwrite && !asked && syncPathKey(s.syncDir(s.syncSettings())) != syncPathKey(target) {
			s.noteAsking(path, false) // else it is on all the same, until Lanflow quits
		}
		return err
	}
	if mode == model.SyncFolder {
		saveSyncDirBookmark(s.opt.DataDir, want.Dir)
	} else {
		saveSyncDirBookmark(s.opt.DataDir, "")
	}
	if !again {
		s.forgetGoneSeal(s.syncDir(nowSync))
	}
	s.releaseHeld() // the user decided which version wins
	if choice != model.SyncUseFile {
		_, _ = s.takePassword(passwordOffer{from: passwordOverruled, path: path, hash: syncfile.Hash(fileData), doc: fileDoc, key: fileKey.key})
	} else if snap.Exists {
		if found { // it says so of the credentials too: emptied there meanwhile, one is not missing here
			s.setMissingNodes(s.lackedOf(fileDoc))
			s.noteAgreed(path, agreed, saves) // what differs from before did not come from it
		}
		s.settleFile(path, syncfile.Hash(fileData), fileDoc, fileKey.key, fileLoaded, saves, agreed)
	}
	switch {
	case snap.Exists && choice == model.SyncUseFile:
		s.primeSeal(syncfile.Hash(fileData), fileDoc, fileKey, true) // the file's encryption (and this machine's key for it)
	case another && s.sealKey() != nil, unsealed && again && s.sealOn():
		// Written with the passphrase that this machine has: nor does the
		// choice turn it off where the file has lost it, as for an upload.
	case fileOK && fileDoc.Encryption != nil:
		// This machine's configuration wins, but the file stays sealed:
		// the choice is about the configuration, not about turning the
		// passphrase off for every device (SetSyncPassphrase does that).
		// Without the key this machine writes its links as keychain
		// references and passes the sealed values it cannot open through.
		s.primeSeal(syncfile.Hash(fileData), fileDoc, fileKey, s.fileAccepted(path, syncfile.Hash(fileData), fileDoc, fileKey.key))
	case again && !snap.Exists && (s.sealPrimed() || s.goneSealed(path)):
		// It is gone, and this machine goes on with the passphrase that it has, or else
		// with the one that it was last written with (writeChosen).
	case !snap.Exists:
		s.useSeal(nil, docKey{}, true)
	default:
		if fileOK {
			s.findMissingNodes(fileDoc)
		}
		s.resetSeal() // this machine's configuration wins: written with keychain references
		s.markSealedPrimed()
	}
	s.cs.mu.Lock()
	s.cs.snap, s.cs.snapDir, s.cs.changedAt = snap, target, time.Time{}
	s.cs.readAt = time.Time{} // look at the file's content again
	s.cs.dirty = true
	s.cs.unwritten = unwritten{}
	s.cs.notified = ""
	s.cs.over = ""
	if s.cs.followed = syncPathKey(path); want.Manual {
		s.cs.followed = "" // as in followFile
	}
	if snap.Exists && choice == model.SyncUseFile {
		s.cs.canon = syncfile.Unstamped(fileDoc)
	} else {
		s.cs.canon = fileData // backed up (or none): write this machine's configuration now
	}
	s.cs.mu.Unlock()
	if snap.Exists && choice == model.SyncUseFile {
		m := s.missingSecrets(fileDoc)
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			*st = model.ConfigSyncStatus{
				State:                 model.SyncStateOK,
				LastAppliedAt:         s.d.now(),
				MissingSecrets:        m.subs,
				MissingNodeSecrets:    m.nodes,
				WebDAVPasswordMissing: m.webdav,
			}
		})
	} else {
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { *st = model.ConfigSyncStatus{State: model.SyncStateOK} })
	}
	s.forgetSyncDenied()
	err = s.writeChosen(target)
	s.invalidateICloudCache()
	s.em.emit(TopicSettings)
	switch {
	case snap.Exists && choice == model.SyncUseFile:
		return nil // loaded; the file is only to be written as Lanflow does, later
	case errors.Is(err, errSyncMoved):
		if data, rerr := readSyncFile(path); rerr == nil && !s.askAbout(path, data, s.cs.davSaves.Load()) {
			return nil
		}
		return ErrConfigSyncChoice // not the file the user chose about
	}
	return err
}

// SetConfigSyncAuto implements API.SetConfigSyncAuto: toggles background
// automatic sync on (true) or off (false, manual push/pull only).
func (s *Service) SetConfigSyncAuto(auto bool) (err error) {
	defer func() { s.logOp(fmt.Sprintf("set config sync auto=%v", auto), err) }()
	if s.syncSettings().Manual {
		s.unfollowFile() // what was changed by then is compared first
	}
	err = s.updateSettings(func(set *model.Settings) {
		set.Sync.Manual = !auto
	})
	if err != nil {
		return err
	}
	if !auto {
		s.unfollowFile() // nothing is written by itself now
	}
	s.em.emit(TopicSettings)
	return nil
}

// SyncConfigNow implements API.SyncConfigNow: executes one manual sync right
// away (model.SyncDirPush, model.SyncDirPull, or model.SyncDirBoth).
func (s *Service) SyncConfigNow(direction string) (res model.ConfigSyncResult, err error) {
	defer func() { s.logOp("sync config now "+direction, err) }()
	switch direction {
	case model.SyncDirBoth, model.SyncDirPush, model.SyncDirPull:
	default:
		return res, fmt.Errorf("unknown sync direction %q", direction)
	}
	if s.Settings().Sync.Mode == model.SyncICloud {
		s.rereadICloud()
	}
	if err := s.loadsLocked(); err != nil {
		return res, err
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	dir := s.syncDir(s.Settings().Sync)
	if dir == "" {
		return res, errors.New(i18n.T("配置同步未开启。"))
	}
	s.forgetSyncDenied()
	if s.syncFolderDenied(dir) {
		return res, errSyncDenied()
	}

	path := filepath.Join(dir, syncfile.FileName)
	saves := s.cs.davSaves.Load()
	snap := syncfile.Look(dir)
	s.noteConflicts(snap.Conflicts)
	if snap.Placeholder {
		s.askDownload(path)
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.State = model.SyncStateWaiting })
		return res, errors.New(i18n.T("iCloud 正在下载同步文件，请稍后再试。"))
	}

	switch direction {
	case model.SyncDirPush:
		res, err = s.manualPushLocked(dir, path, snap, saves, "")
	case model.SyncDirPull:
		res, err = s.manualPullLocked(dir, path, snap, saves)
	default:
		res, err = s.syncBothLocked(dir, path, snap, saves, true, false)
	}
	if err == nil {
		s.renumber(dir)
	}
	return res, err
}

// syncBothLocked makes the file and this machine one, in the direction of the
// side that changed; with both changed, or this side not known, the user is
// asked (ErrConfigSyncChoice), and a question asked before stands. pull: the
// user asked for the sync, so a change of the file's alone loads without being
// verified; else (resumeSyncLocked) it is treated as the background treats it.
// itself: prepared.itself. runMu held.
func (s *Service) syncBothLocked(dir, path string, snap syncfile.Snapshot, saves uint64, pull, itself bool) (res model.ConfigSyncResult, err error) {
	if !snap.Exists {
		return s.manualPushLocked(dir, path, snap, saves, "")
	}
	fileData, err := readSyncFile(path)
	if err != nil {
		return res, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	ask, err := s.fileReturned(path, syncfile.Hash(fileData), fileData, saves)
	if err != nil {
		return res, s.authNeeded(err)
	}
	if ask && s.askAbout(path, fileData, saves) {
		return res, ErrConfigSyncChoice
	}
	if _, err := s.takeRewritten(path, syncfile.Hash(fileData), fileData); err != nil {
		return res, s.authNeeded(err)
	}
	if err := s.ensureSealPrimed(path, fileData); err != nil {
		return res, s.authNeeded(err)
	}
	s.takeDirty()
	doc, compared := s.localSyncDoc()
	localData := syncfile.Unstamped(doc)
	fileHash := syncfile.Hash(fileData)
	if holds, fileDoc := s.fileHolds(path, fileData, localData); holds {
		taken := s.settleFile(path, fileHash, *fileDoc, s.sealKey(), fileFound, saves, compared)
		if taken == notTaken {
			s.markDirty()
			s.askAbout(path, fileData, saves)
			return res, ErrConfigSyncChoice // not the same, and it cannot be told which is newer
		}
		s.cs.mu.Lock()
		s.cs.canon, s.cs.over = localData, ""
		s.cs.dirty = s.cs.dirty || taken == keptOwn
		s.cs.snap, s.cs.snapDir = snap, dir
		s.cs.mu.Unlock()
		s.written()
		return model.ConfigSyncResult{Action: "unchanged", Summary: i18n.T("本地配置与同步文件已一致")}, nil
	}
	s.markDirty()
	known := s.knownHash(path)
	remoteChanged := known == "" || fileHash != known
	agreed := s.agreedDigest(path) // "" = not known: taken for changed
	localChanged := agreed == "" || s.localDigest() != agreed

	switch {
	case remoteChanged && localChanged, s.askedAbout(path):
		if s.askAbout(path, fileData, saves) {
			return res, ErrConfigSyncChoice
		}
		return model.ConfigSyncResult{Action: "unchanged", Summary: i18n.T("本地配置与同步文件已一致")}, nil
	case remoteChanged && pull:
		return s.manualPullLocked(dir, path, snap, saves)
	case remoteChanged:
		s.loadExternal(path, fileData, fileHash, saves, itself)
		return res, nil
	case !pull && !localChanged:
		s.noteResumed(path)
		res.Action = "unchanged"
		if !s.syncSettings().Manual {
			err = s.writeSyncFile(dir) // whatever else differs, as how the file is written
		}
	default:
		res, err = s.manualPushLocked(dir, path, snap, saves, fileHash)
	}
	if errors.Is(err, errSyncMoved) { // another version since: judge that one
		saves = s.cs.davSaves.Load()
		return s.syncBothLocked(dir, path, syncfile.Look(dir), saves, pull, itself)
	}
	return res, err
}

// ConfirmSyncFile implements API.ConfirmSyncFile: loads the sync file's
// pending change (ConfigSyncStatus.Pending, an external change that could
// not be verified) after the user has seen it, the way a verified change
// loads. hash must be Pending.Hash and still the file's content;
// otherwise it returns ErrSyncPendingChanged and loads nothing. A load
// that fails leaves the change pending and returns why.
func (s *Service) ConfirmSyncFile(hash string) (res model.ConfigApplyResult, err error) {
	defer func() { s.logOp("confirm sync file", err) }()
	dir := s.syncDir(s.Settings().Sync)
	if dir == "" {
		return res, errors.New(i18n.T("配置同步未开启。"))
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	path := filepath.Join(dir, syncfile.FileName)
	saves := s.cs.davSaves.Load()
	s.cs.mu.Lock()
	held, pending := s.cs.held, s.cs.st.Pending
	s.cs.mu.Unlock()
	if hash == "" || pending == nil || pending.Hash != hash || !held.pending || held.hash != hash || syncPathKey(held.path) != syncPathKey(path) {
		return res, ErrSyncPendingChanged
	}
	data, err := readSyncFile(path)
	if err != nil {
		return res, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	if syncfile.Hash(data) != hash {
		s.cs.mu.Lock()
		s.cs.readAt = time.Time{} // the next step looks at the new content
		s.cs.mu.Unlock()
		return res, ErrSyncPendingChanged
	}
	if err := s.loadsLocked(); err != nil {
		return res, err // the change stays pending
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return res, err
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return res, s.authNeeded(err)
	}
	plain, _ := unsealDocWithKey(doc, key.key)
	res, agreed, err := s.loadFile(path, plain, false)
	if err != nil {
		var de *docError
		if errors.As(err, &de) {
			if line := syncfile.LineOf(data, de.path); line > 0 {
				err = fmt.Errorf(i18n.T("第 %d 行：%w"), line, err)
			}
		}
		return res, err
	}
	s.syncLoaded(path, hash, doc, key, res, saves, agreed)
	s.alog.Infof("config sync: loaded %s after confirmation (%s): %s", path, pending.Reason, res.Summary)
	return res, nil
}

// errSyncMoved is what manualPushLocked says when the file is not the one to
// be written over any more.
var errSyncMoved = errors.New("the sync file changed")

// manualPushLocked writes this device's config to dir/lanflow.yaml, whatever
// is there, or, with over, only when that is still the content of this hash
// (else errSyncMoved). runMu held.
func (s *Service) manualPushLocked(dir, path string, snap syncfile.Snapshot, saves uint64, over string) (model.ConfigSyncResult, error) {
	res, err := s.pushOnce(dir, path, snap, saves, over)
	for range 2 { // the user has any version replaced, also one that came just now
		if over != "" || !errors.Is(err, errSyncMoved) {
			break
		}
		saves = s.cs.davSaves.Load()
		res, err = s.pushOnce(dir, path, syncfile.Look(dir), saves, "")
	}
	if over == "" && errors.Is(err, errSyncMoved) {
		err = ErrSyncPendingChanged
	}
	return res, err
}

func (s *Service) pushOnce(dir, path string, snap syncfile.Snapshot, saves uint64, over string) (model.ConfigSyncResult, error) {
	if snap.Exists {
		old, err := readSyncFile(path)
		if err != nil {
			return model.ConfigSyncResult{}, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
		}
		if over != "" && syncfile.Hash(old) != over {
			return model.ConfigSyncResult{}, errSyncMoved
		}
		if syncfile.Foreign(old) {
			return model.ConfigSyncResult{}, errSyncForeign
		}
		if err := s.ensureSealPrimed(path, old); err != nil {
			return model.ConfigSyncResult{}, s.authNeeded(err)
		}
		if !s.sealPrimed() {
			s.markSealedPrimed() // it does not decode
		}
		if doc, err := syncfile.Decode(old, defaultSettings()); err == nil && syncfile.Hash(old) != s.knownHash(path) {
			key, err := s.keyFor(doc)
			if err == nil {
				_, err = s.takePassword(passwordOffer{from: passwordReplaced, path: path, hash: syncfile.Hash(old), doc: doc, key: key.key})
			}
			if err != nil {
				return model.ConfigSyncResult{}, s.authNeeded(err)
			}
		}
		s.takeDirty()
		local, agreed := s.localSyncDoc()
		data := syncfile.Unstamped(local)
		holds, oldDoc := s.fileHolds(path, old, data)
		if holds && s.settleFile(path, syncfile.Hash(old), *oldDoc, s.sealKey(), fileFound, saves, agreed) == tookFiles {
			s.cs.mu.Lock()
			s.cs.canon, s.cs.over = data, ""
			s.cs.snap, s.cs.snapDir = snap, dir
			s.cs.mu.Unlock()
			s.written()
			s.em.emit(TopicSettings)
			return model.ConfigSyncResult{Action: "unchanged", Summary: i18n.T("同步文件已是最新，无需上传")}, nil
		}
		s.markDirty()
		if syncfile.Hash(old) != s.knownHash(path) {
			if err := s.backupSyncFile(path, old); err != nil {
				return model.ConfigSyncResult{}, err
			}
		}
		s.cs.mu.Lock()
		s.cs.canon = old // force writeSyncFile to replace old
		s.cs.over = syncfile.Hash(old)
		s.cs.mu.Unlock()
		if err := s.writeChosen(dir); err != nil {
			return model.ConfigSyncResult{}, err
		}
		return model.ConfigSyncResult{Action: "pushed", Summary: i18n.T("已将本机配置上传到同步文件")}, nil
	}
	s.cs.mu.Lock()
	s.cs.canon = nil
	s.cs.dirty = true
	s.cs.mu.Unlock()
	if err := s.writeChosen(dir); err != nil {
		return model.ConfigSyncResult{}, err
	}
	return model.ConfigSyncResult{Action: "pushed", Summary: i18n.T("已将本机配置上传到同步文件")}, nil
}

// manualPullLocked loads dir/lanflow.yaml onto this device; runMu held.
func (s *Service) manualPullLocked(dir, path string, snap syncfile.Snapshot, saves uint64) (model.ConfigSyncResult, error) {
	if !snap.Exists {
		return model.ConfigSyncResult{}, errors.New(i18n.T("同步文件夹中还没有 lanflow.yaml，请先上传配置。"))
	}
	data, err := readSyncFile(path)
	if err != nil {
		return model.ConfigSyncResult{}, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	doc, warns, err := syncfile.DecodeWarn(data, defaultSettings())
	if err != nil {
		return model.ConfigSyncResult{}, err
	}
	for _, w := range warns {
		s.alog.Warnf("config sync: %s: %v", path, w)
	}
	key, err := s.keyFor(doc)
	if err != nil {
		return model.ConfigSyncResult{}, s.authNeeded(err)
	}
	plain, _ := unsealDocWithKey(doc, key.key)
	was := s.takeDirty()
	res, agreed, err := s.loadFile(path, plain, false)
	if err != nil {
		if was {
			s.markDirty()
		}
		return model.ConfigSyncResult{}, err
	}
	hash := syncfile.Hash(data)
	kept := s.settleFile(path, hash, doc, key.key, fileLoaded, saves, agreed) == keptOwn
	s.releaseHeld()
	s.primeSeal(hash, doc, key, true)
	now := s.d.now()
	missing := s.missingSecrets(doc)
	s.cs.mu.Lock()
	s.cs.canon, s.cs.over = syncfile.Unstamped(doc), ""
	s.cs.dirty = s.cs.dirty || kept
	s.cs.unwritten = unwritten{}
	s.cs.notified = ""
	s.cs.snap, s.cs.snapDir = snap, dir
	s.cs.mu.Unlock()
	s.setSyncStatus(func(st *model.ConfigSyncStatus) {
		st.State, st.Error, st.ErrorLine, st.Pending = model.SyncStateOK, "", 0, nil
		st.MissingSecrets, st.MissingNodeSecrets, st.WebDAVPasswordMissing = missing.subs, missing.nodes, missing.webdav
		if res.Applied {
			st.LastAppliedAt, st.Summary = now, res.Summary
		}
	})
	if !res.Applied {
		return model.ConfigSyncResult{Action: "unchanged", Summary: i18n.T("本机配置与同步文件已一致")}, nil
	}
	return model.ConfigSyncResult{Action: "pulled", Summary: res.Summary}, nil
}

// ImportConfigFile implements API.ImportConfigFile: directly imports a
// lanflow.yaml file (path "" reads from iCloud Drive when available). If the
// file seals its secrets with a sync passphrase this device does not hold,
// passphrase unlocks them; an empty passphrase returns
// ErrSyncPassphraseRequired.
func (s *Service) ImportConfigFile(path, passphrase string) (res model.ConfigApplyResult, err error) {
	label := filepath.Base(path)
	if strings.TrimSpace(path) == "" {
		label = "iCloud"
	}
	defer func() { s.logOp("import config file "+label, err) }()

	path = strings.TrimSpace(path)
	if path == "" {
		dir := s.iCloudDir()
		if dir == "" {
			return res, errors.New(i18n.T("没有找到 iCloud 云盘文件夹。请在系统设置中登录 iCloud 并打开 iCloud 云盘。"))
		}
		path = filepath.Join(dir, syncfile.FileName)
		snap := syncfile.Look(dir)
		if snap.Placeholder {
			s.askDownload(path)
			return res, errors.New(i18n.T("iCloud 正在下载同步文件夹中已有的 lanflow.yaml，请稍后再试。"))
		}
		if !snap.Exists {
			return res, errors.New(i18n.T("iCloud 云盘中还没有 lanflow.yaml 配置文件。"))
		}
	}
	saves := s.cs.davSaves.Load()
	data, err := readSyncFile(path)
	if err != nil {
		return res, fmt.Errorf(i18n.T("读取同步文件失败：%v"), err)
	}
	doc, err := syncfile.Decode(data, defaultSettings())
	if err != nil {
		return res, err
	}
	if err := s.loadsLocked(); err != nil {
		return res, err
	}
	var key []byte
	if doc.Encryption != nil && len(syncfile.SealedValues(doc)) > 0 {
		own, kerr := s.keyFor(doc)
		key = own.key
		if key == nil {
			if passphrase == "" {
				if kerr != nil {
					return res, s.authNeeded(kerr)
				}
				return res, ErrSyncPassphraseRequired
			}
			key, err = doc.Encryption.Unlock(passphrase)
			if err != nil {
				return res, err
			}
			if kerr == nil {
				// Best-effort: cache derived key in keychain so later syncs or
				// imports with the same salt don't need to re-enter it.
				_ = s.saveStoredKey(doc.Encryption.Salt, key)
			}
		}
	}
	plain, _ := unsealDocWithKey(doc, key)
	res, err = s.applyDoc(plain, false)
	if err != nil {
		return res, err
	}
	offer := passwordOffer{from: passwordLoaded, hash: syncfile.Hash(data), doc: doc, key: key, saves: saves}
	if dir := s.syncDir(s.Settings().Sync); dir != "" && syncPathKey(path) == syncPathKey(filepath.Join(dir, syncfile.FileName)) {
		offer.path = path // else not due when it fails: the sync file does not have it
	}
	_, _ = s.takePassword(offer)
	return res, nil
}

// sealedDiffer reports whether a sealed value of doc that key opens is
// another one than local's: refsOnly does not show that, and writing the
// file would put this machine's in its place. A password that this machine
// lacks, or waits for another one instead, differs too unless the content is
// accepted (fileAccepted): it would be taken over with "the same". An error is
// that this machine's WebDAV password cannot be read.
func (s *Service) sealedDiffer(doc syncfile.Doc, key []byte, local localState, accepted bool) (bool, error) {
	plain, webdav := unsealDocWithKey(doc, key)
	differ := func(file, own string) bool { return file != "" && own != "" && file != own }
	links := map[string]string{}
	for _, sub := range local.subs {
		links[sub.ID] = sub.URL
	}
	for i, e := range doc.Subscriptions {
		if syncfile.IsSealed(e.URL) && differ(plain.Subscriptions[i].URL, links[e.ID]) {
			return true, nil
		}
	}
	nodes := map[string]model.ManualNode{}
	for _, n := range local.manualNodes {
		nodes[n.ID] = n
	}
	for i := range doc.ManualNodes {
		n, ok := nodes[doc.ManualNodes[i].ID]
		if !ok {
			continue
		}
		for _, f := range syncfile.ManualNodeSecretFields {
			sealed, opened, own := doc.ManualNodes[i].SecretFieldPtr(f), plain.ManualNodes[i].SecretFieldPtr(f), modelSecretPtr(&n, f)
			if sealed == nil || own == nil || !syncfile.IsSealed(*sealed) {
				continue
			}
			if _, ref := syncfile.KeychainKey(*opened); !ref && differ(*opened, *own) { // a reference: not opened
				return true, nil
			}
		}
	}
	if webdav == "" {
		return false, nil
	}
	own, err := s.readSecret(s.webdavSlot(), true)
	if due, _ := s.webdavDue(); err == nil && !accepted && (own == "" || due) {
		return true, nil
	}
	return differ(webdav, own), err
}

func stripPassword(d syncfile.Doc) syncfile.Doc { d.WebDAVPassword = ""; return d }

// refsOnly is d with sealed links written as keychain references, to
// compare a sealed file with this machine's configuration.
func refsOnly(d syncfile.Doc) syncfile.Doc {
	d.Encryption = nil
	d.Subscriptions = slices.Clone(d.Subscriptions)
	for i, sub := range d.Subscriptions {
		if syncfile.IsSealed(sub.URL) {
			d.Subscriptions[i].URL = syncfile.SubscriptionRef(sub.ID)
		}
	}
	d.ManualNodes = slices.Clone(d.ManualNodes) // none stays none, not "the file does not say"
	for i := range d.ManualNodes {
		n := &d.ManualNodes[i]
		for _, f := range syncfile.ManualNodeSecretFields {
			if fp := n.SecretFieldPtr(f); fp != nil && syncfile.IsSealed(*fp) {
				*fp = syncfile.ManualNodeSecretRef(n.ID, f)
			}
		}
	}
	return d
}

const syncBackupKeep = 20

// backupSyncFile keeps a copy of a file about to be replaced by the
// user's explicit choice in <DataDir>/sync-backups, pruning older copies beyond
// syncBackupKeep so the directory never grows without bound.
func (s *Service) backupSyncFile(name string, data []byte) error {
	dir := filepath.Join(s.opt.DataDir, syncBackupDir)
	dst := filepath.Join(dir, s.d.now().Format("20060102-150405.000")+"-"+filepath.Base(name))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf(i18n.T("备份原有同步文件失败：%v"), err)
	}
	if err := writeFileAtomic(dst, data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("备份原有同步文件失败：%v"), err)
	}
	pruneSyncBackups(dir, syncBackupKeep)
	return nil
}

func pruneSyncBackups(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	if len(files) <= keep {
		return
	}
	// Backup filenames start with YYYYMMDD-HHMMSS.mmm so lexicographical order
	// is chronological; drop the oldest excess entries.
	sort.Strings(files)
	for _, f := range files[:len(files)-keep] {
		_ = os.Remove(filepath.Join(dir, f))
	}
}

// ResolveConfigConflict implements API.ResolveConfigConflict: the user
// keeps the conflict copy name (keepCopy: it is loaded and becomes
// lanflow.yaml) or the current file. The copy not kept is moved to
// <DataDir>/sync-backups, not deleted.
func (s *Service) ResolveConfigConflict(name string, keepCopy bool) (err error) {
	defer func() { s.logOp("resolve config conflict "+name, err) }()
	dir := s.syncDir(s.Settings().Sync)
	if dir == "" {
		return errors.New(i18n.T("配置同步未开启。"))
	}
	if err := s.loadsLocked(); err != nil {
		return err
	}
	if !syncfile.IsConflictCopy(name) || filepath.Base(name) != name {
		return errors.New(i18n.T("不是同步文件的冲突副本。"))
	}
	s.cs.runMu.Lock()
	defer s.cs.runMu.Unlock()
	copyPath := filepath.Join(dir, name)
	saves := s.cs.davSaves.Load()
	data, err := readSyncFile(copyPath)
	if err != nil {
		return fmt.Errorf(i18n.T("读取冲突副本失败：%v"), err)
	}
	path := filepath.Join(dir, syncfile.FileName)
	if keepCopy {
		doc, err := syncfile.Decode(data, defaultSettings())
		if err != nil {
			return fmt.Errorf(i18n.T("冲突副本无效：%v"), err)
		}
		if cur, err := readSyncFile(path); err == nil && syncfile.Foreign(cur) {
			return errSyncForeign // lanflow.yaml itself must not be rewritten
		}
		key, err := s.keyFor(doc)
		if err != nil {
			return s.authNeeded(err)
		}
		plain, _ := unsealDocWithKey(doc, key.key)
		if _, err := s.applyDoc(plain, false); err != nil {
			return fmt.Errorf(i18n.T("冲突副本中的配置未能加载：%v"), err)
		}
		s.primeSeal("", doc, key, true) // to go into lanflow.yaml, whatever that has
		s.noteSealed(path, doc.Encryption != nil, true)
		_, _ = s.takePassword(passwordOffer{from: passwordLoaded, path: path, hash: syncfile.Hash(data), doc: doc, key: key.key, saves: saves})
		cur, err := readSyncFile(path)
		if err == nil {
			if err := s.backupSyncFile(path, cur); err != nil {
				return err
			}
		}
		s.releaseHeld() // the user decided: the copy replaces lanflow.yaml
		s.cs.mu.Lock()
		s.cs.canon = cur // backed up: rewrite lanflow.yaml from what was loaded
		s.cs.mu.Unlock()
		switch err := s.writeChosen(dir); {
		case errors.Is(err, errSyncMoved):
			return ErrSyncPendingChanged
		case err != nil:
			return err // the copy stays, to be chosen again
		}
	}
	if err := s.backupSyncFile(copyPath, data); err != nil {
		return err
	}
	if err := os.Remove(copyPath); err != nil {
		return fmt.Errorf(i18n.T("移走冲突副本失败：%v"), err)
	}
	if !keepCopy {
		_ = s.writeSyncFile(dir) // the copy is gone all the same; notWritten says the rest
	}
	s.noteConflicts(syncfile.Look(dir).Conflicts)
	return nil
}

// ---- data bundle ----
//
// The data bundle (data/ beside lanflow.yaml, databundle.go) is synced
// continuously once this machine has synced it (specs/data-bundle-sync,
// decision 16):
//
//   - the step looks only at data/manifest.json's size and time, and at
//     conflict copies ("data/manifest 2.json", "data 2/"); a change is
//     planned once it has been stable for the debounce time;
//   - a local change of the items (TopicSubs) is planned dataLocalDelay
//     after the last one, and everything again every syncRecheck (the
//     templates change without an event), or every syncDownloadRetry
//     while something cannot be read yet;
//   - automatic mode applies the plan's defaults: the items changed on one
//     side only are written, conflicts are left (skip) and counted, with a
//     notice and the banner. Manual mode only counts (Data.Pending,
//     Data.Conflicts) and never writes;
//   - nothing is applied without a confirmation before this machine
//     synced the bundle once (no data-sync-state.json: the user migrates,
//     or confirms the first plan), nor while the folder has conflict
//     copies of the bundle (another device's change may be missing);
//   - without data/manifest.json there is no bundle: nothing is planned
//     (moving data in is the user's explicit migration).
//
// It never takes cs.runMu and does not look at a held lanflow.yaml: the
// file and the bundle do not wait for each other.

// dataLoop is the state of the data bundle's step (under cs.mu).
type dataLoop struct {
	dir         string    // the sync folder of look
	look        dataLook  // data/ as last seen
	changedAt   time.Time // when look last changed
	planned     bool      // plannedLook was planned
	plannedLook dataLook
	localDirty  bool      // the items changed here since the last plan
	localAt     time.Time // the last local change
	recheckAt   time.Time // plan again then, even when nothing changed

	appliedFP string    // the plan last applied automatically, and when
	appliedAt time.Time // (the same plan is applied again after syncRecheck only)

	notedConfirm, notedErrs string // the notices last shown (dataNotice)

	st model.DataSyncStatus
}

// dataLook is what data/ looks like at one moment.
type dataLook struct {
	exists, placeholder bool // data/manifest.json is there (downloaded) / only its placeholder
	size                int64
	mod                 time.Time
	copies              []string // conflict copies of the bundle: "data/manifest 2.json", "data 2/"
}

func (a dataLook) same(b dataLook) bool {
	return a.exists == b.exists && a.placeholder == b.placeholder && a.size == b.size && a.mod.Equal(b.mod) &&
		strings.Join(a.copies, "\x00") == strings.Join(b.copies, "\x00")
}

// The conflict copies sync services leave of the manifest and of the data
// folder (the same services as syncfile.IsConflictCopy).
var (
	dataManifestCopy = regexp.MustCompile(`(?i)^manifest( \d+| ?\(.+\)|-[A-Za-z0-9][A-Za-z0-9-]*| - (copy|\x{526F}\x{672C})( \(\d+\))?|\.sync-conflict-.+)\.json$`)
	dataFolderCopy   = regexp.MustCompile(`(?i)^data( \d+| ?\(.+\)| - (copy|\x{526F}\x{672C})( \(\d+\))?|\.sync-conflict-.+)$`)
)

// lookData takes a snapshot of the sync folder dir's data bundle.
func lookData(dir string) dataLook {
	var l dataLook
	ddir := filepath.Join(dir, dataDirName)
	if fi, err := os.Stat(filepath.Join(ddir, dataManifestName)); err == nil && fi.Mode().IsRegular() {
		l.exists, l.size, l.mod = true, fi.Size(), fi.ModTime()
	} else if _, err := os.Stat(filepath.Join(ddir, syncfile.PlaceholderName(dataManifestName))); err == nil {
		l.placeholder = true
	}
	if entries, err := os.ReadDir(ddir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if target, ok := placeholderTarget(name); ok {
				name = target
			}
			if !e.IsDir() && dataManifestCopy.MatchString(name) {
				l.copies = append(l.copies, dataDirName+"/"+name)
			}
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && dataFolderCopy.MatchString(e.Name()) {
				l.copies = append(l.copies, e.Name()+"/")
			}
		}
	}
	sort.Strings(l.copies)
	return l
}

// markDataDirty records a local change of the data bundle's items.
func (s *Service) markDataDirty() {
	now := s.d.now()
	s.cs.mu.Lock()
	s.cs.data.localDirty, s.cs.data.localAt = true, now
	s.cs.mu.Unlock()
}

// resetDataSync forgets the data bundle's step (sync off).
func (s *Service) resetDataSync() {
	s.cs.mu.Lock()
	changed := s.cs.data.st != model.DataSyncStatus{}
	s.cs.data = dataLoop{}
	s.cs.mu.Unlock()
	if changed {
		s.em.emit(TopicSettings)
	}
}

// setDataStatus changes ConfigSyncStatus.Data, emitting TopicSettings
// when it changed.
func (s *Service) setDataStatus(dir string, st model.DataSyncStatus) {
	s.cs.mu.Lock()
	if syncPathKey(s.cs.data.dir) != syncPathKey(dir) {
		s.cs.mu.Unlock()
		return // the folder changed meanwhile
	}
	changed := s.cs.data.st != st
	s.cs.data.st = st
	s.cs.mu.Unlock()
	if changed {
		s.em.emit(TopicSettings)
	}
}

// dataNotice shows n once for key in *noted ("" resets it), and again once it
// was withdrawn, as by syncing by hand for a while.
func (s *Service) dataNotice(noted *string, key string, n Notice) {
	s.cs.mu.Lock()
	_, stands := s.standing(n.Event)
	again := stands && *noted == key
	*noted = key
	s.cs.mu.Unlock()
	if key != "" && !again {
		s.Raise(n)
	}
}

// hasDataBase reports whether this machine has synced the data bundle
// before (data-sync-state.json, the base of the comparison).
func (s *Service) hasDataBase() bool {
	_, err := os.Stat(s.dataStatePath())
	return err == nil
}

// dataPlanSum counts a plan's items.
type dataPlanSum struct {
	pending, conflicts int // waiting to be synced / changed on both sides
	actionable         int // a default that writes something
	downloads          int // a default that writes here
	incomplete         int // not downloaded yet
	conflictKeys       string
}

func sumDataPlan(items []syncfile.DataPlanItem) dataPlanSum {
	var n dataPlanSum
	var keys []string
	for _, it := range items {
		switch it.State {
		case syncfile.DataSame, syncfile.DataTooLarge:
			continue
		case syncfile.DataConflict, syncfile.DataKindMismatch:
			n.conflicts++
			keys = append(keys, it.Key())
			continue
		case syncfile.DataIncomplete:
			n.incomplete++
		}
		n.pending++
		if it.Default != syncfile.DataSkip {
			n.actionable++
			if it.Default == syncfile.DataUseRemote {
				n.downloads++
			}
		}
	}
	n.conflictKeys = strings.Join(keys, "\x00")
	return n
}

// dataSyncPlan is DataBundlePlan for the step: the plan of the sync
// folder's bundle, not kept (savePlan keeps it for an apply), and the
// folder's manifest.
func (s *Service) dataSyncPlan() (*dataPlanRec, syncfile.DataManifest, error) {
	s.dbs.runMu.Lock()
	defer s.dbs.runMu.Unlock()
	dir, target, err := s.dataSyncDir()
	if err != nil {
		return nil, syncfile.DataManifest{}, err
	}
	// The folder's manifest decides whether content is included; the
	// first one written here includes it (specs/sync-use-saved-content §1).
	snap, err := s.dataSnapshot(dir, false, true)
	if err != nil {
		return nil, syncfile.DataManifest{}, err
	}
	items := syncfile.PlanData(snap.localSide, snap.remoteSide, snap.base.Items)
	capDataTotal(items)
	rec := &dataPlanRec{target: target, fp: snap.fingerprint(), items: items, dir: dir, includeContent: snap.includeContent, unverified: snap.unverified}
	return rec, snap.manifest, nil
}

// dataSyncStep looks at the sync folder's data bundle once and, when it
// or this machine's items changed, plans it: applied in automatic mode
// (auto), counted in manual mode. Called by the loop after syncStep,
// never under cs.runMu.
func (s *Service) dataSyncStep(auto bool) { _ = s.dataSyncStepFor(auto, true) }

// dataSyncStepFor is dataSyncStep; itself: prepared.itself. When the user asks
// for it, what came before but did not load is loaded again too (catchUp), and
// the error is why it still does not run.
func (s *Service) dataSyncStepFor(auto, itself bool) (behind error) {
	dir := s.syncDir(s.syncSettings())
	if dir == "" {
		s.resetDataSync()
		return nil
	}
	if s.needKey() != nil {
		return nil // paused, as syncStep says; what changed is looked at once there is a key
	}
	if s.syncFolderDenied(dir) {
		return errSyncDenied()
	}
	now := s.d.now()
	look := lookData(dir)

	s.cs.mu.Lock()
	d := &s.cs.data
	if syncPathKey(d.dir) != syncPathKey(dir) {
		*d = dataLoop{dir: dir, look: look, changedAt: now}
	} else if !look.same(d.look) {
		d.look, d.changedAt = look, now
	}
	debounce, localDelay := s.cs.debounce, dataLocalDelay
	if debounce == 0 {
		debounce = syncDebounce
	} else {
		localDelay = debounce // tests
	}
	stable := now.Sub(d.changedAt) >= debounce
	due := !d.planned || !look.same(d.plannedLook) ||
		(d.localDirty && now.Sub(d.localAt) >= localDelay) ||
		(!d.recheckAt.IsZero() && !now.Before(d.recheckAt))
	if !stable || !due {
		s.cs.mu.Unlock()
		return nil // still changing, or nothing to do
	}
	d.planned, d.plannedLook, d.localDirty = true, look, false
	d.recheckAt = now.Add(syncRecheck)
	lastFP, lastAt := d.appliedFP, d.appliedAt
	s.cs.mu.Unlock()

	if !look.exists && !look.placeholder {
		// No bundle in the folder: moving data in is the user's migration.
		s.setDataStatus(dir, model.DataSyncStatus{})
		s.cs.mu.Lock()
		s.cs.data.notedConfirm, s.cs.data.notedErrs = "", ""
		s.cs.mu.Unlock()
		s.Settle(UntilDataConfirmed, UntilDataSynced)
		return nil
	}
	retrySoon := func() {
		s.cs.mu.Lock()
		if syncPathKey(s.cs.data.dir) == syncPathKey(dir) {
			s.cs.data.recheckAt = now.Add(syncDownloadRetry)
		}
		s.cs.mu.Unlock()
	}

	copiesNote := ""
	if len(look.copies) > 0 {
		copiesNote = i18n.Tf("同步文件夹里有数据包的冲突副本（%s），其他设备的改动可能没有写进数据包。在把冲突副本移出同步文件夹之前，订阅数据不会自动同步；请在「设置 › 同步 › 配置同步」中查看计划并确认。Lanflow 不会自动删除任何副本。", strings.Join(look.copies, i18n.T("、")))
	}
	rec, m, err := s.dataSyncPlan()
	if err != nil {
		retrySoon()
		if auto && copiesNote != "" {
			s.tellDataConfirm(copiesNote, "", "", dataPlanSum{})
		}
		s.setDataStatus(dir, model.DataSyncStatus{Error: err.Error()})
		return nil
	}
	if m.Disabled {
		// The passphrase was turned off: the bundle is no longer synced.
		s.setDataStatus(dir, model.DataSyncStatus{Generation: m.Generation})
		s.Settle(UntilDataConfirmed, UntilDataSynced)
		return nil
	}
	// A manifest that is not verified (no MAC, a wrong one, an older
	// generation) is planned but not applied automatically, as beside
	// conflict copies: the user sees the plan and confirms it.
	unverifiedNote := dataUnverifiedNote(rec.unverified)
	sum := sumDataPlan(rec.items)
	applyErr, failed := "", false
	hasBase := s.hasDataBase()
	// The first sync here is confirmed by the user, except when there is
	// nothing to write: then it only records the base.
	firstSame := !hasBase && sum.pending == 0 && sum.conflicts == 0
	repeat := rec.fp == lastFP && now.Sub(lastAt) < syncRecheck
	if auto && copiesNote == "" && unverifiedNote == "" && !repeat && ((hasBase && sum.actionable > 0) || firstSame) {
		s.savePlan(rec)
		res, err := s.applyDataPlan(rec.id, nil, itself)
		switch {
		case errors.Is(err, ErrDataPlanStale):
			// changed meanwhile: plan again at the next step
			s.cs.mu.Lock()
			if syncPathKey(s.cs.data.dir) == syncPathKey(dir) {
				s.cs.data.recheckAt = now
			}
			s.cs.mu.Unlock()
		case err != nil:
			applyErr, failed = err.Error(), true
			s.dataNotice(&s.cs.data.notedErrs, applyErr, NewNotice(EvSyncDataFailed, i18n.T("订阅数据没有同步"), "").Because(err))
		default:
			if len(res.Errors) > 0 {
				failed = true
				msg := strings.Join(res.Errors, "\n")
				s.dataNotice(&s.cs.data.notedErrs, msg, NewNotice(EvSyncDataFailed, i18n.T("部分订阅数据没有同步"), "").Because(errors.New(msg)))
			} else {
				s.settleDataFailed()
			}
			if sum.downloads > 0 && res.Applied > 0 {
				s.alog.Infof("data bundle: applied %d item(s) from the sync folder", res.Applied)
				s.Raise(NewNotice(EvSyncDataLoaded, i18n.T("订阅已从其他设备同步"), ""))
			}
			// The folder as this apply left it is not a change to plan;
			// what is left is counted from a new plan.
			after := lookData(dir)
			s.cs.mu.Lock()
			if syncPathKey(s.cs.data.dir) == syncPathKey(dir) {
				s.cs.data.look, s.cs.data.plannedLook, s.cs.data.changedAt = after, after, now
			}
			s.cs.mu.Unlock()
			if rec, m, err = s.dataSyncPlan(); err != nil {
				retrySoon()
				s.setDataStatus(dir, model.DataSyncStatus{Error: err.Error()})
				return nil
			}
			sum = sumDataPlan(rec.items)
			s.cs.mu.Lock()
			if syncPathKey(s.cs.data.dir) == syncPathKey(dir) {
				s.cs.data.appliedFP, s.cs.data.appliedAt = rec.fp, now
			}
			s.cs.mu.Unlock()
		}
	}
	if !itself && !failed {
		if behind = s.catchUp(); behind != nil && !errors.Is(behind, errCoreNotRunning) {
			s.dataNotice(&s.cs.data.notedErrs, behind.Error(), NewNotice(EvSyncDataFailed, i18n.T("部分订阅数据没有同步"), "").Because(behind))
		}
	}
	if sum.incomplete > 0 {
		retrySoon()
	}

	if auto {
		s.tellDataConfirm(copiesNote, unverifiedNote, dataSHA(m.Encode()), sum)
	} else {
		s.Settle(UntilDataConfirmed) // the user looks at the plan and applies it
	}
	if !failed && sum.actionable == 0 {
		s.settleDataFailed() // nothing is left to sync, whoever did it
	}
	st := model.DataSyncStatus{Enabled: true, Generation: m.Generation, Pending: sum.pending, Conflicts: sum.conflicts,
		Unverified: dataUnverifiedNote(rec.unverified)}
	switch {
	case applyErr != "":
		st.Error = applyErr
	case copiesNote != "":
		st.Error = copiesNote
	}
	s.setDataStatus(dir, st)
	return behind
}

// catchUp has the core load what a data bundle brought when it did not
// (dbs.unloaded), for the user.
func (s *Service) catchUp() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	switch {
	case !s.dbs.unloaded.Load():
		return nil
	case !s.running():
		return errCoreNotRunning
	}
	return s.reloadLocked()
}

// tellDataConfirm says, in one notice, what of the data bundle waits for the
// user: conflict copies (copies), a manifest that is not verified (unverified,
// manifest names it) and items changed on both sides. The same again is not
// repeated; with nothing left the notice is withdrawn.
func (s *Service) tellDataConfirm(copies, unverified, manifest string, sum dataPlanSum) {
	if unverified == "" {
		manifest = ""
	}
	key := strings.Join([]string{copies, unverified, manifest, sum.conflictKeys}, "\x00")
	if copies == "" && unverified == "" && sum.conflicts == 0 {
		key = ""
	}
	var detail []string
	var raw []string
	if sum.conflicts > 0 {
		detail = append(detail, i18n.Tn(sum.conflicts, "%d 项在两台设备上都改过。", sum.conflicts))
		raw = append(raw, i18n.Tn(sum.conflicts, "有 %d 项订阅数据在本机和其他设备上都改过，不会自动同步。请在「设置 › 同步 › 配置同步」中查看计划，逐项选择保留哪一份。", sum.conflicts))
	}
	if copies != "" {
		detail, raw = append(detail, i18n.T("数据包有冲突副本。")), append(raw, copies)
	}
	if unverified != "" {
		detail, raw = append(detail, i18n.T("数据包没有通过验证。")), append(raw, unverified)
	}
	n := NewNotice(EvSyncDataConfirm, i18n.T("订阅数据需要你确认"), sentences(detail...)).ForCase(key)
	n.Raw = strings.Join(raw, "\n")
	s.dataNotice(&s.cs.data.notedConfirm, key, n)
	if key == "" {
		s.Settle(UntilDataConfirmed)
	}
}

// settleDataFailed withdraws the notice that the data was not synced, unless
// the core goes on without some of it.
func (s *Service) settleDataFailed() {
	if s.dbs.unloaded.Load() {
		return
	}
	s.dataNotice(&s.cs.data.notedErrs, "", Notice{})
	s.Settle(UntilDataSynced)
}
