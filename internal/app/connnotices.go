package app

import (
	"errors"
	"strings"
	"sync"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// What the user is told of the connection (the key conn of the table): that
// it is being restored, was restored, keeps failing, or is gone. The texts
// say what holds now; why the core went away is in Raw, its log on 日志.

// connCuts are the interruptions of the last unstableWithin.
type connCuts struct {
	mu   sync.Mutex
	at   []time.Time
	last time.Time // of this run or, resumed, of the one before
	calm *time.Timer
}

// With unstableAfter interruptions within unstableWithin the user is told
// that the connection keeps failing, until as long passed without one.
const (
	unstableAfter  = 3
	unstableWithin = time.Hour
)

// noteInterruption records that the core went away or stopped answering
// while it was wanted.
func (s *Service) noteInterruption() {
	now := s.d.now()
	c := &s.cuts
	c.mu.Lock()
	defer c.mu.Unlock()
	var at []time.Time
	for _, t := range c.at {
		if now.Sub(t) < unstableWithin {
			at = append(at, t)
		}
	}
	c.at, c.last = append(at, now), now
}

// expectCalm withdraws 连接反复中断 unstableWithin after last, unless there is
// another interruption meanwhile.
func (s *Service) expectCalm(last time.Time) {
	c := &s.cuts
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last.Before(last) {
		c.last = last
	}
	if c.calm != nil {
		c.calm.Stop()
	}
	c.calm = s.afterFunc(max(c.last.Add(unstableWithin).Sub(s.d.now()), 0), s.settleCalm)
}

func (s *Service) settleCalm() {
	c := &s.cuts
	c.mu.Lock()
	last := c.last
	c.mu.Unlock()
	if s.d.now().Sub(last) < unstableWithin {
		s.expectCalm(last)
		return
	}
	s.Settle(UntilCalm)
}

// tellRestarting says that Lanflow is bringing the core back; the start that
// follows settles it, whatever comes of it.
func (s *Service) tellRestarting() {
	s.Raise(NewNotice(EvConnRestarting, i18n.T("正在重新连接"), ""))
}

// tellRecovered says that the connection is back without the user, or that
// it keeps needing that.
func (s *Service) tellRecovered() {
	c := &s.cuts
	c.mu.Lock()
	n, last := len(c.at), c.last
	c.mu.Unlock()
	if n < unstableAfter {
		s.Raise(NewNotice(EvConnRecovered, i18n.T("连接中断过，已自动恢复"), ""))
		return
	}
	// How many times is no news (ForCase): the one that was ignored stays so.
	s.Raise(NewNotice(EvConnUnstable, i18n.T("连接反复中断"), i18n.Tn(n, "1 小时内中断了 %d 次，已自动恢复。", n)).ForCase("often"))
	s.expectCalm(last)
}

// tellConnDown says that the core is gone and stays gone: why is what was
// tried, g what became of the system proxy.
func (s *Service) tellConnDown(why string, cause error, g coreGone) {
	s.mu.Lock()
	if !s.state.weSetProxy {
		g.proxyErr = nil // the user turned it off meanwhile, or a start that failed did
	}
	s.mu.Unlock()
	s.Settle(UntilReconnected)
	var n Notice
	switch {
	case g.proxyErr != nil:
		n = NewNotice(EvConnStuck, i18n.T("连接已中断，现在上不了网"), i18n.T("系统代理没能关闭，仍指向已停止的内核。"))
	case onPhone():
		n = NewNotice(EvVPNDown, i18n.T("VPN 已断开"), i18n.T("意外停止，网络恢复直连。"))
	default:
		if g.ours {
			why = sentences(why, i18n.T("系统代理已关闭，网络恢复直连。"))
		}
		n = NewNotice(EvConnDown, i18n.T("连接已中断"), why)
	}
	n = n.unlessTold(cause)
	n.Raw = withoutCoreLog(cause)
	if g.proxyErr != nil && withoutCoreLog(g.proxyErr) != n.Raw { // first what the title is about
		n.Raw = i18n.Tf("关闭系统代理失败：%v。请在系统设置中手动关闭代理。", g.proxyErr) + "\n" + n.Raw
	}
	s.Raise(n)
}

// untold is cause without what the VPN itself has told of it (unlessTold):
// Lanflow has tried to start it again since, which is over, and what stands on
// the lock screen is of before that. A notification of the same key replaces it.
func untold(cause error) error {
	if told := (*core.ToldError)(nil); errors.As(cause, &told) {
		return told.Err
	}
	return cause
}

// tellVPNTaken says that another VPN app has the VPN.
func (s *Service) tellVPNTaken(cause error) {
	s.Raise(NewNotice(EvVPNTaken, i18n.T("VPN 已断开"), i18n.T("被其他 VPN 应用接管。")).unlessTold(cause))
}

// tellVPNEnded keeps that the VPN ended, for a reason that asks nothing of the
// user.
func (s *Service) tellVPNEnded(cause error) {
	detail := i18n.T("系统断开了 VPN。")
	if errors.Is(cause, core.ErrVPNKilled) {
		detail = i18n.T("VPN 进程意外结束。")
	}
	s.Raise(NewNotice(EvVPNEnded, i18n.T("VPN 已断开"), detail))
}

// unlessTold is n without a notification of the system when the VPN itself has
// shown one for cause, with the same key and text.
func (n Notice) unlessTold(cause error) Notice {
	if saidByVPN(cause) {
		n.System = false
	}
	return n
}

// saidByVPN reports whether the VPN itself has notified the user of cause.
func saidByVPN(cause error) bool {
	told := (*core.ToldError)(nil)
	return errors.As(cause, &told)
}

// tellHelperSilent says that the helper does not answer, and with it the
// core it runs; Lanflow goes on when it does (awaitHelperLocked).
func (s *Service) tellHelperSilent(cause error, g coreGone) {
	s.Settle(UntilReconnected)
	detail := i18n.T("权限组件没有应答，恢复后会自动重新连接。")
	if g.ours && g.proxyErr == nil {
		detail = sentences(detail, i18n.T("系统代理已关闭。"))
	}
	n := NewNotice(EvHelperSilent, i18n.T("TUN 模式已停止"), detail)
	n.Raw = withoutCoreLog(cause)
	s.Raise(n)
	if g.proxyErr != nil {
		s.tellConnDown("", g.proxyErr, g) // the user has something to do about that
	}
}

// settleRunning withdraws what a running core answers.
func (s *Service) settleRunning() {
	s.mu.Lock()
	tun := s.state.runningTUN
	s.mu.Unlock()
	s.Settle(UntilReconnected, UntilCoreRuns, UntilProxyFree, UntilHelperAnswers)
	s.followSettled(askKey{perm.Helper, perm.RemoveHelper}) // it runs without the helper
	if tun {
		s.Settle(UntilTUNSettled)
		s.followSettled(askKey{id: perm.Helper})
	}
	if onPhone() {
		s.goBackground(s.wifiCheck) // the first connection is what iOS wants first
	}
}

// settleBySettings withdraws what no longer matters under set; tunOff says
// that TUN was just turned off.
func (s *Service) settleBySettings(set model.Settings, tunOff bool) {
	var us []Until
	if tunOff {
		us = append(us, UntilHelperFits)
	}
	if !set.TUN {
		s.followSettled(askKey{id: perm.Helper})
		us = append(us, UntilTUNSettled, UntilDNSSet, UntilExitNodeClear)
	}
	if !set.TUNSetDNS {
		us = append(us, UntilDNSSet)
	}
	if !set.TailscaleBuiltin.Enabled {
		us = append(us, UntilLoggedIn, UntilApproved)
	}
	if !wifiRules(set) {
		us = append(us, UntilWiFiSettled)
	}
	if autoBackupInterval(set.WebDAV.AutoBackup) == 0 || strings.TrimSpace(set.WebDAV.URL) == "" {
		us = append(us, UntilBackedUp, UntilBackupAllowed)
	}
	if set.Sync.Mode == model.SyncOff {
		us = append(us, UntilSyncConfirmed, UntilSyncCopiesGone, UntilSyncLoaded, UntilDataConfirmed, UntilDataSynced)
	}
	if !set.CaptureEnabled {
		us = append(us, UntilDecrypting)
	}
	if !autoCoreCheck(set) || !set.CoreAutoInstall {
		us = append(us, UntilCoreUpdated)
	}
	s.Settle(us...)
}

// settleResumed withdraws the notices of the previous run whose end came
// while Lanflow was not running, or that ended with that run.
func (s *Service) settleResumed() {
	s.mu.Lock()
	set := copySettings(s.state.settings)
	asking := s.state.st.PendingRecovery
	s.mu.Unlock()
	s.fb.mu.Lock()
	crashed := s.fb.lastCrash != nil
	s.fb.mu.Unlock()
	s.settleBySettings(set, !set.TUN)
	if !asking {
		s.Settle(UntilRecovered)
	}
	if !crashed {
		s.Settle(UntilCrashSeen)
	}
	if _, left := s.readDNSMarker(); !left {
		s.Settle(UntilDNSRestored)
	}
	if !s.markerExists() {
		s.Settle(UntilProxyFree)
	}
	// Of a wait, a start or a reload that ended with the previous run.
	s.Settle(UntilReconnected, UntilPortFree)
	s.settleSubs()
}

// withoutCoreLog is the text of a core's exit without the lines of its log.
func withoutCoreLog(err error) string {
	if err == nil {
		return ""
	}
	reason, _, ok := cutRecentLog(err.Error())
	if !ok {
		reason, _, _ = strings.Cut(reason, "\n")
	}
	return reason
}

// sentences joins whole sentences: after a Latin full stop (English, Korean)
// goes a space, after 。 (Chinese, Japanese) none.
func sentences(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		if strings.HasSuffix(b.String(), ".") {
			b.WriteByte(' ')
		}
		b.WriteString(p)
	}
	return b.String()
}
