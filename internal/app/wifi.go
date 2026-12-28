package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/netinfo"
	"lanflow/internal/platform/perm"
)

// Switching the subscription by Wi-Fi (Settings.SSIDRules): when the
// network the machine is on changes (watch.go recheckWith), the rule for the
// SSID names the subscription to use; networks without a rule fall back
// to Settings.SSIDDefaultSub when set. An unknown SSID (wired, or the
// location permission missing) changes nothing. The rules only run when the
// SSID changes, so a subscription the user picks by hand stays until the next
// network: also past a moment without one, past the end of the run
// (wifi_seen.go), and past the first rules, which are for the next network as
// every other change of them is.
//
// The name of a Wi-Fi network counts as the user's location
// (specs/permission-on-use/spec.md §2.1, §3.6): it is read only while there
// are rules, or when the user is about to add one (CurrentWiFi), and never
// without the permission. Android would take it from the precise location all
// the time, so the rules, which come there from other devices, do nothing.

const wifiReadTimeout = 5 * time.Second

// wifiRules reports whether set switches by Wi-Fi at all.
func wifiRules(set model.Settings) bool { return len(set.SSIDRules) > 0 || set.SSIDDefaultSub != "" }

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

// readWiFi reads the name of the network, whatever it takes: the callers see
// to the permission.
func (s *Service) readWiFi() (string, error) {
	ctx, cancel := s.svcCtx(wifiReadTimeout)
	defer cancel()
	ssid, err := s.d.wifi(ctx)
	s.setWiFiNeedsVPN(errors.Is(err, netinfo.ErrNoVPN))
	return strings.TrimSpace(ssid), err
}

func (s *Service) setWiFiNeedsVPN(needs bool) {
	s.editNet(func(n *model.NetInfo) { n.WiFiNeedsVPN = needs })
}

// editNet has fn change the network information.
func (s *Service) editNet(fn func(*model.NetInfo)) {
	s.mu.Lock()
	was := s.state.net
	fn(&s.state.net)
	changed := !reflect.DeepEqual(was, s.state.net)
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicNet)
	}
}

// CurrentWiFi implements API.CurrentWiFi.
func (s *Service) CurrentWiFi() (string, error) {
	if onAndroid() {
		return "", errWiFiName
	}
	if err := s.needPermission(perm.Location); err != nil {
		if need, ok := AuthNeeded(err); ok {
			s.noteWanted(perm.Location, need.State)
		}
		return "", err
	}
	ssid, err := s.readWiFi()
	switch {
	case errors.Is(err, netinfo.ErrNoVPN):
		return "", errWiFiVPN
	case netinfo.NotNow(err):
		return "", nil
	case err != nil:
		s.alog.Warnf("wifi: read the name: %v", err)
		return "", errWiFiName
	}
	s.mu.RLock()
	rules := wifiRules(s.state.settings)
	s.mu.RUnlock()
	if rules {
		s.goBackground(s.wifiCheck)
	}
	return ssid, nil
}

var (
	errWiFiName = i18n.Error("读不到 Wi-Fi 名称")
	errWiFiVPN  = i18n.Error("先连接一次，才能读取 Wi-Fi 名称")
)

// wifiGiven is what follows the location permission (deps.permGiven): the
// rules that waited for it apply. They may wait in turn for whoever changes
// the core, so nothing waits for them.
func (s *Service) wifiGiven(context.Context) error {
	s.goBackground(s.wifiCheck)
	return nil
}

// wifiRulesSaved looks at the network again when the rules of old and in
// differ: the first makes the name be read, the last ends that. It takes the
// first ones, also those that come from another device, for the next network:
// the user is on this one with the subscription they chose. Without the
// permission nothing is noted, and they apply once it is given (wifiGiven);
// until then the settings say that they do not (PermissionStatus.Needed), and
// the next look at the network leaves 待授权.
func (s *Service) wifiRulesSaved(old, in model.Settings) {
	if old.SSIDDefaultSub == in.SSIDDefaultSub && reflect.DeepEqual(old.SSIDRules, in.SSIDRules) {
		return
	}
	if wifiRules(in) != wifiRules(old) {
		s.keepWiFiSeen() // no longer, or that they are new (storeSettings)
	}
	s.goBackground(func() {
		if wifiRules(in) && s.needPermission(perm.Location) != nil {
			s.endWiFiFirst()
		} else {
			s.wifiCheck()
		}
		s.em.emit(TopicPerms)
	})
}

// firstWiFi has the rules, which are new, begin with the network after the
// one that is read next. Off again, they begin with that one: they waited for a
// permission, or there is no network now.
func (st *feat2State) firstWiFi(on bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if on {
		st.wifiInit, st.lastSSID, st.wifiFormer = false, "", nil
	}
	st.wifiFirst = on
}

// endWiFiFirst has rules that are new begin with the network that is read next.
func (s *Service) endWiFiFirst() {
	feat2(s).firstWiFi(false)
	s.keepWiFiSeen()
}

// wifiUntold reports whether the last look could not tell the network.
func (s *Service) wifiUntold() bool {
	st := feat2(s)
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.wifiUntold
}

// wifiCheck reads the name of the network and applies the rules when it is
// another one than at the last run. It runs off the UI thread and may switch
// the subscription, which takes the operation lock.
func (s *Service) wifiCheck() {
	if onAndroid() || onPhone() && s.background.Load() {
		return // iOS suspends Lanflow: SetBackground looks when it is back
	}
	st := feat2(s)
	st.wifiMu.Lock()
	defer st.wifiMu.Unlock()
	if s.d.wifiNeedsVPN != nil {
		ctx, cancel := s.svcCtx(wifiReadTimeout)
		s.setWiFiNeedsVPN(s.d.wifiNeedsVPN(ctx))
		cancel()
	}
	forget := func() { s.editNet(func(n *model.NetInfo) { n.SSID = "" }) }
	s.mu.RLock()
	rules := wifiRules(s.state.settings)
	needsVPN := s.state.net.WiFiNeedsVPN
	s.mu.RUnlock()
	if !rules {
		forget()
		s.keepWiFiSeen()
		if !s.permissionSeen(perm.Location) {
			s.lookAtPermission(perm.Location) // the page says what it is for where it takes one
		}
		s.settleSkipped(string(perm.Location)) // nothing misses it any more
		return
	}
	if needsVPN {
		s.endWiFiFirst()
		return
	}
	if err := s.Authorize(OnSchedule, perm.Location, Work{Name: "wifi"}); err != nil {
		if need, ok := AuthNeeded(err); ok && need.State != perm.Unknown { // else the system does not tell for now
			s.barWiFi()
		}
		forget()
		s.alog.Debugf("wifi: subscription rules skipped: %v", err)
		return
	}
	st.mu.Lock()
	st.wifiBarred = false
	st.mu.Unlock()
	s.locationStands() // it may have been taken away since
	s.keepWiFiSeen()
	ssid, err := s.readWiFi()
	st.mu.Lock()
	st.wifiUntold = errors.Is(err, netinfo.ErrNotYet)
	st.mu.Unlock()
	if netinfo.NotNow(err) { // lastSSID stays: it may be the same one when it is back
		forget()
		s.alog.Debugf("wifi: %v; subscription rules skipped", err)
		if errors.Is(err, netinfo.ErrNoNetwork) && !s.wifiFirstFormer() {
			s.endWiFiFirst()
		}
		return
	}
	if err != nil {
		forget()
		s.alog.Warnf("wifi: read the name: %v; subscription rules skipped", err)
		return
	}
	s.editNet(func(n *model.NetInfo) { n.SSID = ssid })
	s.applyWiFi(ssid)
}

// applyWiFi applies the rules to ssid, unless they were already.
func (s *Service) applyWiFi(ssid string) {
	s.mu.RLock()
	set := s.state.settings
	cur := s.state.st.CurrentSubscription
	s.mu.RUnlock()

	st := feat2(s)
	st.mu.Lock()
	changed := ssid != st.lastSSID
	switch {
	case st.wifiFirst:
		changed = false
	case !st.wifiInit:
		changed = st.wifiFormer == nil || !st.wifiFormer.is(ssid)
	}
	st.wifiFirst, st.wifiFormer, st.wifiInit, st.lastSSID = false, nil, true, ssid
	st.mu.Unlock()
	defer func() {
		if s.rootCtx.Err() == nil { // else the switch may have been cut short: it is for the next run
			s.keepWiFiSeen()
		}
	}()
	if !changed {
		return
	}
	s.Settle(UntilWiFiSettled) // another network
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
	if _, err := s.useSubscription(target, forRule); err != nil {
		n := NewNotice(EvWiFiFailed, i18n.Tf("没能切换到「%s」", sub.Name), "").About(target)
		if now, ok := s.d.store.Current(); ok {
			n.Detail = i18n.Tf("仍在使用「%s」。", now.Name)
		}
		n.Detail = s.afterChange(err, n.Detail)
		s.Raise(n.Because(err))
		return
	}
	s.Raise(NewNotice(EvWiFiSwitched, i18n.Tf("已切换到「%s」", sub.Name), i18n.Tf("连上了 Wi-Fi「%s」。", ssid)).About(target))
}
