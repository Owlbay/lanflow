package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// What happens while the local vault key (configsecrets.go) cannot be read,
// or is not the one the data was sealed with: the user refused the
// keychain, Linux has no keyring, the entry is gone.
//
//   - The sealed values stay on the disk as they are. In memory they are
//     empty: for links, node credentials and aggregate sources package
//     profile sees to that (profile/locked.go), for the proxy
//     authentication lockedAuth below.
//   - The core still demands a proxy authentication, one nobody knows
//     (lockedAuth.guard), so that 允许局域网 does not open the proxy, and
//     no older configuration without one runs (lacksLockedAuth).
//   - Configuration sync, backups and exports pause (configLocked): this
//     machine's configuration is incomplete, and lanflow.yaml carries the
//     authentication, which the other devices would lose as well.
//
// It ends when Lanflow starts with the key, or when the user enters the
// values again.

// errVaultLocked is what an operation that needs the unreadable values says.
var errVaultLocked = i18n.Error("本机的加密密钥读不到，暂时不能使用这些加密内容。请完全退出 Lanflow 再重新打开，并允许它读取密钥。")

// errAggregateLocked is errVaultLocked for the sources of an aggregate
// subscription, which cannot be entered again in their place.
var errAggregateLocked = i18n.Error("这个聚合订阅的来源暂时读不到。请完全退出 Lanflow 再重新打开，并允许它读取密钥；如果仍然读不到，请删除后重新创建。")

// errVaultKeyMissing: the disk has sealed values and the keychain no key.
var errVaultKeyMissing = errors.New("local vault key is missing while sealed data exists; not creating a new one")

// errVaultKeyDamaged: what the keychain has is no key.
var errVaultKeyDamaged = errors.New("local vault key has invalid length")

// lockedAuth is the part of Advanced.Authentication that could not be
// opened when the settings were read. It does not change afterwards.
type lockedAuth struct {
	sealed []profile.Stored // as on the disk
	opened []string         // the entries that could be read
	guard  string           // "user:password" with a random password
}

// lockedAuthUser begins the guard.
const lockedAuthUser = "lanflow-locked:"

func newLockedAuth(sealed []profile.Stored, opened []string) lockedAuth {
	if len(sealed) == 0 {
		return lockedAuth{}
	}
	var b [24]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand)
	return lockedAuth{sealed: sealed, opened: slices.Clone(opened), guard: lockedAuthUser + hex.EncodeToString(b[:])}
}

// kept returns the sealed entries that belong beside auth, the current
// Advanced.Authentication: all of them until the user enters another list.
// An empty one is no such list, whoever set it.
func (l lockedAuth) kept(auth []string) []profile.Stored {
	if len(auth) == 0 || slices.Equal(auth, l.opened) {
		return l.sealed
	}
	return nil
}

// effective returns the authentication for the core: auth, or the guard
// when all there is cannot be read.
func (l lockedAuth) effective(auth []string) []string {
	if len(auth) == 0 && len(l.sealed) > 0 {
		return []string{l.guard}
	}
	return auth
}

// lockedStore is what *profile.Store says about its unreadable values.
type lockedStore interface {
	LinkLocked(id string) bool
	ManualNodeLocked(n model.ManualNode) bool
	AggregateLocked(id string) bool
	Locked() profile.Locked
	StoredSecrets() ([]string, error)
}

// sealedOnDisk reports whether the data directory holds values sealed with
// a local vault key; st was opened without one. A settings file that
// cannot be read counts as such: a new key is not worth the risk.
func sealedOnDisk(dir string, st profileStore) bool {
	if ls, ok := st.(lockedStore); ok && ls.Locked() != (profile.Locked{}) {
		return true
	}
	data, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		return !os.IsNotExist(err)
	}
	return bytes.Contains(data, []byte(`"`+profile.SealedPrefix))
}

func (s *Service) linkLocked(id string) bool {
	ls, ok := s.d.store.(lockedStore)
	return ok && ls.LinkLocked(id)
}

func (s *Service) aggregateLocked(id string) bool {
	ls, ok := s.d.store.(lockedStore)
	return ok && ls.AggregateLocked(id)
}

// usableNodes returns the nodes for the core, without those that lack a
// credential, and the IDs of those a credential of which cannot be read:
// they stay, to refuse their connections (profile.Input.LockedNodes).
func (s *Service) usableNodes(nodes []model.ManualNode) (out []model.ManualNode, locked map[string]bool) {
	ls, ok := s.d.store.(lockedStore)
	if !ok {
		return readyManualNodes(nodes), nil
	}
	locked = map[string]bool{}
	for _, n := range nodes {
		if ls.ManualNodeLocked(n) {
			locked[n.ID] = true
		} else if profile.ManualNodeMissingSecret(n) {
			continue
		}
		out = append(out, n)
	}
	return out, locked
}

// errOpenProxy is why takeOver does not adopt a core (lacksLockedAuth).
var errOpenProxy = errors.New("its configuration has no proxy authentication, but the settings have one that cannot be read")

// lacksLockedAuth reports whether the runtime configuration at path must not
// run: the settings have an authentication that cannot be read, and it has
// none, so that it is from before the user set one, or from a version that
// lost it.
func (s *Service) lacksLockedAuth(path string) bool {
	s.mu.Lock()
	locked := len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	s.mu.Unlock()
	if !locked {
		return false
	}
	var cfg struct {
		Authentication []string `yaml:"authentication"`
	}
	data, err := os.ReadFile(path)
	return err != nil || yaml.Unmarshal(data, &cfg) != nil || len(cfg.Authentication) == 0
}

// configLocked returns errVaultLocked while something lanflow.yaml carries
// cannot be read. Nothing becomes unreadable during a run (s.locked).
func (s *Service) configLocked() error {
	if !s.locked {
		return nil
	}
	s.mu.Lock()
	auth := len(s.lockedAuth.kept(s.state.settings.Advanced.Authentication)) > 0
	s.mu.Unlock()
	if auth {
		return errVaultLocked
	}
	if ls, ok := s.d.store.(lockedStore); ok {
		if l := ls.Locked(); l.Links || l.Nodes {
			return errVaultLocked
		}
	}
	return nil
}

// syncPaused reports whether configuration sync has to wait for the key,
// and keeps the status in step. runMu held.
func (s *Service) syncPaused() bool {
	err := s.configLocked()
	s.cs.mu.Lock()
	was := s.cs.locked
	s.cs.locked = err != nil
	s.cs.mu.Unlock()
	switch {
	case err != nil:
		s.setSyncStatus(func(st *model.ConfigSyncStatus) {
			st.State, st.Error, st.ErrorLine = model.SyncStateError, i18n.T("配置同步已暂停：")+err.Error(), 0
		})
	case was:
		s.setSyncStatus(func(st *model.ConfigSyncStatus) { st.State, st.Error = model.SyncStateOK, "" })
	}
	return err != nil
}

// lockedNotice tells the user at the start what cannot be read and how to
// get it back; ok is false when everything can. refused: the keychain did
// not give the key, rather than have none or another one.
func lockedNotice(auth bool, l profile.Locked, refused bool) (n Notice, ok bool) {
	var what []string
	for _, p := range []struct {
		locked bool
		name   string
	}{
		{auth, i18n.T("代理认证|项")}, {l.Links, i18n.T("订阅链接|项")},
		{l.Nodes, i18n.T("手动节点|项")}, {l.Aggregates, i18n.T("聚合订阅的来源")},
	} {
		if p.locked {
			what = append(what, p.name)
		}
	}
	if len(what) == 0 {
		return n, false
	}
	detail := i18n.Tf("读不到本机的加密密钥，这些内容暂时不能用：%s。数据仍在本机。", strings.Join(what, i18n.T("、")))
	if auth {
		detail += i18n.T("恢复之前，使用这些代理账号的设备和应用连不上代理。")
	}
	if auth || l.Links || l.Nodes {
		detail += i18n.T("配置同步、备份和导出已暂停。")
	}
	detail += "\n"
	switch {
	case refused && runtime.GOOS == "darwin":
		detail += i18n.T("请完全退出 Lanflow 再重新打开，系统询问钥匙串时选「始终允许」。")
	case refused:
		detail += i18n.T("请解锁系统的密钥存储，然后完全退出 Lanflow 再重新打开。")
	default:
		detail += i18n.T("请完全退出 Lanflow 再重新打开；如果仍然这样，说明原来的密钥已丢失，需要重新填写这些内容。")
	}
	return NewNotice(EvVaultLocked, i18n.T("有加密内容读不到"), detail), true
}
