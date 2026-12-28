package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/sysdns"
)

// dnsMarkerFile exists while Lanflow has pointed the system DNS at the
// TUN-captured resolver; it holds what to put back.
const dnsMarkerFile = "sysdns-set"

type dnsMarker struct {
	Servers []string     `json:"servers"`
	Saved   sysdns.Saved `json:"saved"`
}

func (s *Service) dnsMarkerPath() string { return filepath.Join(s.opt.DataDir, dnsMarkerFile) }

func (s *Service) readDNSMarker() (dnsMarker, bool) {
	data, err := os.ReadFile(s.dnsMarkerPath())
	if err != nil {
		return dnsMarker{}, false
	}
	var m dnsMarker
	if json.Unmarshal(data, &m) != nil {
		return dnsMarker{}, true // corrupt: nothing we can restore, but it is ours
	}
	return m, true
}

func (s *Service) lockDNS() func() {
	if s.nw == nil {
		return func() {}
	}
	s.nw.dnsMu.Lock()
	return s.nw.dnsMu.Unlock
}

// syncDNS makes the system DNS match the TUN state: while our TUN runs (and
// the setting is on) it points at sysdns.TUNServers, otherwise whatever was
// there before is put back. Idempotent and best effort: a failure is
// reported as a notice, it never blocks TUN itself.
func (s *Service) syncDNS() {
	defer s.lockDNS()()
	s.syncDNSLocked()
}

func (s *Service) syncDNSLocked() {
	if s.d.dns == nil || !s.d.dns.Supported() {
		return
	}
	s.mu.Lock()
	// aTrust's intranet resolvers are per-domain (scutil supplemental
	// resolvers on its own interface) and are not touched by setting the
	// network services' DNS, so this stays on while aTrust runs.
	want := s.state.runningTUN && s.state.settings.TUNSetDNS
	s.mu.Unlock()
	if !want {
		s.releaseDNSLocked()
		s.Settle(UntilDNSSet)
		return
	}
	if m, ok := s.readDNSMarker(); ok && slices.Equal(m.Servers, sysdns.TUNServers) {
		s.Settle(UntilDNSSet, UntilDNSRestored)
		return // already set by us
	}
	saved, err := s.d.dns.Snapshot()
	if err != nil {
		s.tellDNSNotSet(err)
		return
	}
	// Write the marker first: if we crash between the two steps the next
	// start still knows what to restore.
	data, _ := json.Marshal(dnsMarker{Servers: sysdns.TUNServers, Saved: saved})
	if err := writeFileAtomic(s.dnsMarkerPath(), data, 0o600); err != nil {
		return
	}
	if err := s.notingSysDNS(func() error { return s.d.dns.Set(saved, sysdns.TUNServers) }); err != nil {
		s.alog.Errorf("system DNS: set %v failed: %v", sysdns.TUNServers, err)
		_ = s.notingSysDNS(func() error { return s.d.dns.Restore(saved, sysdns.TUNServers) })
		_ = os.Remove(s.dnsMarkerPath())
		s.tellDNSNotSet(err)
		return
	}
	s.alog.Infof("system DNS: set to %v while TUN runs (saved %s)", sysdns.TUNServers, string(saved))
	s.Settle(UntilDNSSet, UntilDNSRestored)
}

// tellDNSNotSet says that TUN runs without its DNS servers.
func (s *Service) tellDNSNotSet(err error) {
	s.raiseTried(NewNotice(EvDNSNotSet, i18n.T("部分 DNS 查询可能绕过 Lanflow"), i18n.T("没能修改系统 DNS。")).Because(err))
}

// reconcileDNS checks active network services after a wake or network change
// while TUN is running with TUNSetDNS enabled. Unlike syncDNS, it does not
// short-circuit when the marker already exists: any newly active service
// (such as plugging in Ethernet or switching interfaces) has its original DNS
// merged into the marker first, and sysdns.TUNServers is applied only to
// active services whose DNS does not already match. Returns (true, nil) when
// at least one service was updated.
func (s *Service) reconcileDNS() (bool, error) {
	if s.d.dns == nil || !s.d.dns.Supported() {
		return false, nil
	}
	defer s.lockDNS()()

	s.mu.Lock()
	want := s.state.st.Core == model.CoreRunning && s.state.runningTUN && s.state.settings.TUNSetDNS
	s.mu.Unlock()
	if !want {
		return false, nil
	}

	m, hasMarker := s.readDNSMarker()
	if !hasMarker || !slices.Equal(m.Servers, sysdns.TUNServers) {
		s.syncDNSLocked()
		_, nowHas := s.readDNSMarker()
		return nowHas, nil
	}

	curSaved, err := s.d.dns.Snapshot()
	if err != nil {
		s.alog.Warnf("system DNS: reconcile snapshot failed: %v", err)
		return false, err
	}
	var curMap map[string][]string
	if err := json.Unmarshal(curSaved, &curMap); err != nil {
		// Non-map snapshot format (e.g. single-slice test fakes): skip
		// per-service reconciliation.
		return false, nil
	}
	if len(curMap) == 0 {
		return false, nil
	}

	var savedMap map[string][]string
	if len(m.Saved) > 0 {
		if err := json.Unmarshal(m.Saved, &savedMap); err != nil {
			savedMap = map[string][]string{}
		}
	}
	if savedMap == nil {
		savedMap = map[string][]string{}
	}

	toApply := map[string][]string{}
	markerDirty := false
	for svc, curServers := range curMap {
		if slices.Equal(curServers, sysdns.TUNServers) {
			continue // already pointed at our TUN DNS servers
		}
		if _, exists := savedMap[svc]; !exists {
			// Preserve the newly active service's original DNS before mutating it.
			if curServers != nil {
				savedMap[svc] = append([]string(nil), curServers...)
			} else {
				savedMap[svc] = nil
			}
			markerDirty = true
		}
		toApply[svc] = curServers
	}
	if len(toApply) == 0 {
		return false, nil
	}

	if markerDirty {
		mergedSaved, err := json.Marshal(savedMap)
		if err != nil {
			return false, err
		}
		data, err := json.Marshal(dnsMarker{Servers: sysdns.TUNServers, Saved: mergedSaved})
		if err != nil {
			return false, err
		}
		if err := writeFileAtomic(s.dnsMarkerPath(), data, 0o600); err != nil {
			s.alog.Warnf("system DNS: update marker failed: %v", err)
			return false, err
		}
	}

	applySaved, err := json.Marshal(toApply)
	if err != nil {
		return false, err
	}
	if err := s.notingSysDNS(func() error { return s.d.dns.Set(applySaved, sysdns.TUNServers) }); err != nil {
		s.alog.Errorf("system DNS: reconcile set %v failed: %v", sysdns.TUNServers, err)
		return false, err
	}

	applied := make([]string, 0, len(toApply))
	for svc := range toApply {
		applied = append(applied, svc)
	}
	slices.Sort(applied)
	s.alog.Infof("system DNS: reconciled %v to %v while TUN runs", applied, sysdns.TUNServers)
	return true, nil
}

// releaseDNS puts the system DNS back if Lanflow changed it (services the
// user changed meanwhile are left alone) and forgets the marker.
func (s *Service) releaseDNS() {
	defer s.lockDNS()()
	s.releaseDNSLocked()
}

func (s *Service) releaseDNSLocked() {
	m, ok := s.readDNSMarker()
	if !ok {
		s.Settle(UntilDNSRestored)
		return
	}
	if s.d.dns != nil && s.d.dns.Supported() && len(m.Saved) > 0 {
		if err := s.notingSysDNS(func() error { return s.d.dns.Restore(m.Saved, m.Servers) }); err != nil {
			n := NewNotice(EvDNSNotRestored, i18n.T("系统 DNS 没有恢复"), i18n.T("可能打不开网页。"))
			n.Raw = i18n.Tf("%s。可在「系统设置 › 网络 › 详细信息 › DNS」中手动删除 %s。", err.Error(), strings.Join(m.Servers, i18n.T("、")))
			s.raiseTried(n)
			return // keep the marker: retried on the next stop or launch
		}
	}
	_ = os.Remove(s.dnsMarkerPath())
	s.alog.Infof("system DNS: restored %s", string(m.Saved))
	s.Settle(UntilDNSRestored)
}
