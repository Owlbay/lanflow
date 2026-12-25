package app

import (
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Switching the subscription by Wi-Fi (Settings.SSIDRules): when the
// network the machine is on changes (watch.go recheck, or the watcher
// noticing a new SSID in the network information), the rule for the
// SSID names the subscription to use; networks without a rule fall back
// to Settings.SSIDDefaultSub when set. An unknown SSID (wired, or macOS
// hiding it without Location permission) changes nothing. The rules only
// run when the SSID changes, so a subscription the user picks by hand
// stays until the next network.

// wifiTarget picks the subscription for ssid: the matching rule's, else
// the default; "" when nothing applies.
func wifiTarget(set model.Settings, ssid string) string {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return ""
	}
	for _, r := range set.SSIDRules {
		if strings.EqualFold(strings.TrimSpace(r.SSID), ssid) && r.SubscriptionID != "" {
			return r.SubscriptionID
		}
	}
	return set.SSIDDefaultSub
}

// wifiCheck applies the rules when the SSID of NetInfo changed since the
// last run. It runs off the UI thread (watch.go) and may switch the
// subscription, which takes the operation lock.
func (s *Service) wifiCheck() {
	s.mu.Lock()
	ssid := strings.TrimSpace(s.state.net.SSID)
	set := s.state.settings
	cur := s.state.st.CurrentSubscription
	s.mu.Unlock()

	st := feat2(s)
	st.mu.Lock()
	changed := !st.wifiInit || ssid != st.lastSSID
	st.wifiInit, st.lastSSID = true, ssid
	st.mu.Unlock()
	if changed {
		s.Settle(UntilWiFiSettled) // another network
	}
	if !changed || (len(set.SSIDRules) == 0 && set.SSIDDefaultSub == "") {
		return
	}
	if ssid == "" {
		s.alog.Infof("wifi: network changed, SSID unknown; subscription rules skipped")
		return
	}
	target := wifiTarget(set, ssid)
	if target == "" || target == cur {
		return
	}
	sub, ok := s.d.store.Get(target)
	if !ok {
		s.alog.Warnf("wifi %q: rule points at a subscription that no longer exists (%s)", ssid, target)
		return
	}
	s.alog.Infof("wifi %q: switching to subscription %q", ssid, sub.Name)
	if _, err := s.useSubscription(target, forCaller); err != nil {
		n := NewNotice(EvWiFiFailed, i18n.Tf("没能切换到「%s」", sub.Name), "").About(target)
		if now, ok := s.d.store.Current(); ok {
			n.Detail = i18n.Tf("仍在使用「%s」。", now.Name)
		}
		s.Raise(n.Because(err))
		return
	}
	s.Raise(NewNotice(EvWiFiSwitched, i18n.Tf("已切换到「%s」", sub.Name), i18n.Tf("连上了 Wi-Fi「%s」。", ssid)).About(target))
}
