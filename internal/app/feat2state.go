package app

import (
	"sync"
	"time"
)

// feat2State is the in-memory state of the Wi-Fi rules and the WebDAV
// backup (the Service's f2 field). Its mutex may be taken with Service.mu
// held, never the other way round, and, but for wifiMu, is never held across
// I/O.
type feat2State struct {
	mu sync.Mutex

	// Wi-Fi rules (wifi.go)
	lastSSID string // the SSID the rules last ran for
	wifiInit bool
	// wifiFirst: the rules are new, and the network they find is noted only.
	wifiFirst bool
	// What the next run finds (wifi_seen.go). wifiFormer is the network of the
	// previous run (or that it had seen none), until this one has read a name;
	// wifiBarred that the permission is missing, so nothing is kept.
	wifiFormer *wifiSeen
	wifiBarred bool
	wifiFileMu sync.Mutex // held while the file is written (taken before Service.mu and mu)
	wifiFile   wifiOnDisk
	wifiUntold bool       // the last look could not tell the network (netinfo.ErrNotYet)
	wifiMu     sync.Mutex // held while the network is looked at and the rules run (taken before mu)

	// WebDAV backup (backup.go)
	busy        bool
	lastError   string
	lastAttempt time.Time // last automatic backup attempt, successful or not

}

// feat2 returns the state of s. It used to live in a package-level map
// keyed by the service, which kept every Service (tests create many)
// alive forever; it is a plain field now.
func feat2(s *Service) *feat2State { return &s.f2 }

// feat2Tick is called by the system watcher every few seconds: it starts an
// automatic backup when one is due.
func (s *Service) feat2Tick() { s.webdavTick() }
