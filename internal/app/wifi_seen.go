package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// The network the Wi-Fi rules last ran for outlives the run (wifiSeenFile):
// iOS ends Lanflow while it is suspended, and coming back on the same network
// is no other network. The file has a salted digest and not the name, stays on
// this machine (nothing that is synced, exported or backed up reads it, and on
// a phone it is kept out of the system's backup, Options.NoBackupDir), and is
// there only while there are rules and the permission. Without one, or with one
// that cannot be read, the rules run for the first network that is read.

const wifiSeenFile = "wifi-seen.json"

// wifiSeen is the file.
type wifiSeen struct {
	// First: the rules are new and have not seen a network (feat2State.wifiFirst).
	First  bool   `json:"first,omitempty"`
	Salt   []byte `json:"salt,omitempty"`
	Digest []byte `json:"digest,omitempty"` // of the name, "" for no Wi-Fi
}

func seenWiFi(ssid string) wifiSeen {
	w := wifiSeen{Salt: make([]byte, 16)}
	rand.Read(w.Salt) // never fails
	w.Digest = w.digest(ssid)
	return w
}

func (w wifiSeen) digest(ssid string) []byte {
	h := hmac.New(sha256.New, w.Salt)
	h.Write([]byte(ssid))
	return h.Sum(nil)
}

func (w wifiSeen) is(ssid string) bool { return hmac.Equal(w.Digest, w.digest(ssid)) }

// wifiOnDisk is what the file says, the zero value that there is none.
type wifiOnDisk struct {
	first   bool
	known   bool // the network ssid
	ssid    string
	former  bool // that of the previous run
	damaged bool
}

func (s *Service) wifiSeenPath() string { return filepath.Join(s.historyDir(), wifiSeenFile) }

// readWiFiSeen loads what the previous run left, when the service is made.
func (s *Service) readWiFiSeen() {
	st := feat2(s)
	data, err := os.ReadFile(s.wifiSeenPath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var w wifiSeen
	if err == nil {
		err = json.Unmarshal(data, &w)
	}
	switch {
	case err == nil && w.First:
		st.wifiFirst, st.wifiFormer, st.wifiFile = true, &w, wifiOnDisk{first: true}
	case err == nil && len(w.Salt) > 0 && len(w.Digest) == sha256.Size:
		st.wifiFormer, st.wifiFile = &w, wifiOnDisk{former: true}
	default:
		st.wifiFile = wifiOnDisk{damaged: true}
		s.alog.Warnf("wifi: the network of the previous run cannot be read: %v", err)
	}
}

// wifiFirstFormer reports whether the rules were new to the previous run. The
// first network of this one is noted then, whatever comes before it: Lanflow
// often starts before the machine has a network.
func (s *Service) wifiFirstFormer() bool {
	st := feat2(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.wifiFirst && st.wifiFormer != nil
}

// keepWiFiSeen brings the file in line with the state. It is called after each
// change of that, and whoever comes last writes the latest.
func (s *Service) keepWiFiSeen() {
	st := feat2(s)
	st.wifiFileMu.Lock()
	defer st.wifiFileMu.Unlock()
	s.mu.RLock()
	rules := wifiRules(s.state.settings) && !onAndroid()
	s.mu.RUnlock()
	var want wifiOnDisk
	st.mu.Lock()
	switch {
	case !rules || st.wifiBarred:
	case st.wifiFirst:
		want.first = true
	case st.wifiInit:
		want.known, want.ssid = true, st.lastSSID
	case st.wifiFormer != nil:
		want.former = true
	}
	st.mu.Unlock()
	if want == st.wifiFile {
		return
	}
	if err := s.writeWiFiSeen(want); err != nil {
		s.alog.Warnf("wifi: keep the network for the next run: %v", err)
		return
	}
	st.wifiFile = want
}

func (s *Service) writeWiFiSeen(want wifiOnDisk) error {
	path := s.wifiSeenPath()
	if want == (wifiOnDisk{}) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	w := wifiSeen{First: true}
	if !want.first {
		w = seenWiFi(want.ssid)
	}
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	if dir := s.opt.NoBackupDir; dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := excludeFromBackup(dir); err != nil {
			return err // rather none than one in the backup
		}
	}
	return writeFileAtomic(path, data, 0o600)
}

// locationStands is told when the location permission stands another way than
// before (permissionStands). Taken away, it takes the network that was noted
// with it: the rules wait for it then.
func (s *Service) locationStands() {
	var state perm.State
	s.editNet(func(n *model.NetInfo) {
		s.perms.mu.Lock() // the latest, whoever comes first
		state = s.perms.states[perm.Location].state
		s.perms.mu.Unlock()
		n.WiFiNeedsPermission = !state.Given()
	})
	if !state.Given() && state != perm.Unknown {
		s.barWiFi()
	}
}

func (s *Service) barWiFi() {
	st := feat2(s)
	st.mu.Lock()
	st.wifiFirst, st.wifiFormer, st.wifiBarred = false, nil, true
	st.mu.Unlock()
	s.keepWiFiSeen()
}
