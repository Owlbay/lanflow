package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
)

// The privileged helper as a permission (specs/permission-on-use §2.1):
// installing it, also over one that does not fit, is perm.Helper, removing it
// perm.RemoveHelper. Both restart or end the helper, and with it a core it
// runs; that core is brought back here rather than taken for a crash.

// errHelperSilent is of a helper that is there and does not answer: nothing
// for the user to install.
var errHelperSilent = i18n.Error("权限组件已安装，但暂时无法连接。请稍后再试一次")

// addHelper puts the helper among the permissions, unless a phone has the
// system's VPN in its place, or a test something else.
func (s *Service) addHelper() {
	if onPhone() || s.d.perms[perm.Helper] != nil {
		return
	}
	s.d.perms[perm.Helper] = helperItem{s}
	s.d.permGiven[perm.Helper] = s.helperGiven
	s.d.permOps[perm.RemoveHelper] = permOp{needed: s.helperThere, run: s.removeHelper, after: s.helperRemoved}
	s.d.permOps[perm.RegisterCore] = permOp{needed: s.coreWaits, run: s.registerCore, after: s.useRegisteredCore, notOfPerm: true}
}

// helperItem is perm.Helper: given is a helper that TUN can use now.
type helperItem struct{ s *Service }

func (i helperItem) Query(context.Context) perm.State {
	s := i.s
	if s.refreshHelper() {
		return perm.Allowed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.helperSlow {
		return perm.Unknown
	}
	return perm.NotAsked
}

func (i helperItem) Request(ctx context.Context) (st perm.State, err error) {
	s := i.s
	defer func() { s.logHelperOp("install helper", err) }()
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	if bin == "" {
		return "", errors.New(i18n.T("未找到 Mihomo 内核，无法安装权限组件。请先在设置 › 内核中选择内核文件。"))
	}
	done := s.changingHelper()
	s.mu.Lock()
	s.state.oldHelperCore = s.state.tunRunner
	s.mu.Unlock()
	err = s.d.helper.Install(ctx, helper.InstallOptions{HelperBin: s.opt.helperBinary(), CoreBin: bin, DataDir: s.opt.DataDir})
	if undecided(err) && s.helperComesTo(func(ctx context.Context) bool {
		return s.d.helper.Check(ctx) == nil && s.d.helper.CheckCore(ctx, bin) == nil
	}) {
		err = nil
	}
	fits := s.refreshHelper()
	s.perms.mu.Lock()
	given := fits && s.perms.states[perm.Helper].missing
	s.perms.mu.Unlock()
	if given {
		s.mu.Lock()
		s.state.helperInstalled = true
		s.mu.Unlock()
		s.helperChanging.Store(false) // helperGiven goes on
	} else {
		done()
	}
	switch {
	case errors.Is(err, helper.ErrCanceled), errors.Is(err, context.Canceled):
		return "", err // nothing failed
	case err != nil:
		return "", fmt.Errorf(i18n.T("安装没有完成：%v"), err)
	case !fits:
		return "", errHelperSilent
	}
	return perm.Allowed, nil
}

func (helperItem) OpenSettings(ctx context.Context) error {
	return perm.Items{}.OpenSettings(ctx, perm.Helper) // the system has no page of it
}

// logHelperOp is logOp for an operation that may have been taken back.
func (s *Service) logHelperOp(what string, err error) {
	if errors.Is(err, context.Canceled) {
		err = ErrAuthCanceled
	}
	s.logOp(what, err)
}

// helperChangeEnds is how long the helper may take to be gone or replaced,
// once the user has agreed: 30 s for the old one to end (service, stopService)
// and 10 s for the new one to answer, plus a margin.
const helperChangeEnds = 45 * time.Second

// undecided reports whether err, of installing or removing the helper, is that
// it was called off when it could not be told whether the user had agreed.
func undecided(err error) bool {
	return errors.Is(err, helper.ErrCanceled) && errors.Is(err, context.Canceled)
}

// helperComesTo looks at the helper until it is changed the way done tells,
// or can be expected not to be any more. Not for the service to end: its next
// start finds the helper as it is.
func (s *Service) helperComesTo(done func(ctx context.Context) bool) bool {
	limit := s.helperChangeEnds
	if limit <= 0 {
		limit = helperChangeEnds
	}
	for end := time.Now().Add(limit); s.rootCtx.Err() == nil && time.Now().Before(end); {
		ctx, cancel := s.svcCtx(5 * time.Second)
		ok := done(ctx)
		cancel()
		if ok {
			return s.rootCtx.Err() == nil // else it was asked with a ctx that has ended
		}
		select {
		case <-s.rootCtx.Done():
		case <-time.After(min(300*time.Millisecond, limit/10)):
		}
	}
	return false
}

// helperOffWait is how long a click on TUN waits for the installation or the
// removal that was called off right before: it takes some 2 s until that is
// known to be so (helper, afterKill).
const helperOffWait = 5 * time.Second

func (s *Service) awaitHelperCalledOff() {
	if _, off := s.calledOff(perm.Helper); !off {
		return
	}
	for end := time.Now().Add(helperOffWait); s.helperChanging.Load() && s.rootCtx.Err() == nil && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}

// needHelper is an error while TUN cannot run for lack of the helper: an
// AuthError when the user can do something about it. While it is installed or
// removed nobody can tell.
func (s *Service) needHelper() error {
	if s.helperChanging.Load() {
		return ErrTUNChanging
	}
	err := s.needPermission(perm.Helper)
	if err == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.helperSlow {
		return errHelperSilent
	}
	return err
}

// helperThere reports whether a helper is installed, of whatever version.
func (s *Service) helperThere(ctx context.Context) bool {
	err := s.d.helper.Check(ctx)
	return !errors.Is(err, helper.ErrNotRunning) || isSlow(err)
}

func (s *Service) removeHelper(ctx context.Context) (err error) {
	defer func() { s.logHelperOp("uninstall helper", err) }()
	done := s.changingHelper()
	err = s.d.helper.Uninstall(ctx)
	if err == nil || undecided(err) && s.helperComesTo(func(ctx context.Context) bool { return !s.helperThere(ctx) }) {
		return nil // helperRemoved goes on
	}
	s.refreshHelper()
	done()
	if errors.Is(err, helper.ErrCanceled) || errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf(i18n.T("卸载权限组件失败：%v"), err)
}

// helperRemoved turns TUN off, and has the core the helper ran run on as an
// ordinary process, with the system proxy as it was.
func (s *Service) helperRemoved(context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.helperChanging.Store(false)
	defer s.byUser()()
	s.mu.Lock()
	s.state.oldHelperCore = false
	tun, ran := s.state.settings.TUN, s.helperRunsCoreLocked()
	s.mu.Unlock()
	if tun && s.beginTUNChange(false) {
		defer s.endTUNChange()
	}
	s.refreshHelper()
	var err error
	if tun {
		err = s.updateSettings(func(set *model.Settings) { set.TUN = false })
		s.em.emit(TopicSettings)
	}
	if ran {
		err = errors.Join(err, s.restartOffHelperLocked())
	}
	return err
}

// helperGiven switches TUN on again where it is set to be and was not for lack
// of the helper, and brings back a core that went with the helper before. The
// helper may have come without the user (awaitHelperBack).
func (s *Service) helperGiven(context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.bringsCoreBack() {
		return nil
	}
	s.mu.Lock()
	s.state.oldHelperCore = false
	installed := s.state.helperInstalled
	s.state.helperInstalled = false
	if installed {
		s.forgetRestartsLocked()
	}
	ours := s.state.weSetProxy
	lost := s.helperRunsCoreLocked()
	off := s.state.settings.TUN && s.state.st.Core == model.CoreRunning && !s.state.runningTUN
	s.mu.Unlock()
	lost = lost && !s.helperHasCore()
	if !lost && !off {
		return nil
	}
	defer s.byUser()()
	if s.beginTUNChange(true) {
		defer s.endTUNChange()
	} else if !lost {
		return nil // it is being switched, which is up to that
	}
	if !lost && !installed {
		// Back by itself. That the core ran without TUN meanwhile does not
		// say that the helper stays.
		if _, ok := s.countRestart(time.Time{}, s.d.now()); !ok {
			return nil // EvTUNFailed stands, for the user to try again
		}
	}
	var err error
	if lost {
		err = s.restartOffHelperLocked()
	} else if err = s.checkOtherTUN(); err == nil {
		err = s.applyTUNLocked()
	}
	if err != nil {
		s.mu.Lock()
		down := s.state.st.Core == model.CoreError
		s.mu.Unlock()
		if down {
			s.tellConnDown("", err, coreGone{ours: ours})
		}
		return heldOr(err, fmt.Errorf(i18n.T("切换 TUN 模式失败：%v"), err))
	}
	return nil
}

// helperRunsCoreLocked reports whether, for all that is known, the helper runs
// the core; mu must be held.
func (s *Service) helperRunsCoreLocked() bool {
	return s.state.tunRunner && (s.state.st.Core == model.CoreRunning || s.state.runningTUN)
}

// helperHasCore asks the helper whether it does.
func (s *Service) helperHasCore() bool {
	if !s.d.mgr.Running() {
		return false
	}
	if s.d.stray == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	found, tun := s.d.stray.Find(ctx, s.workDir)
	return found && tun
}

// restartOffHelperLocked is restartLocked for a core that ended with the
// helper that ran it. opMu must be held.
func (s *Service) restartOffHelperLocked() error {
	s.helperWent()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := s.d.mgr.Stop(ctx); err != nil {
		// Nobody is there to be told: this only has the manager forget it.
		s.alog.Infof("the helper is gone, and its core with it: %v", err)
	}
	return s.restartLocked()
}

// stopCoreProcess is mgr.Stop, but that a core goes with the helper that is
// being replaced or removed is no failure to stop it.
func (s *Service) stopCoreProcess(ctx context.Context) error {
	err := s.d.mgr.Stop(ctx)
	if err == nil || !s.goesWithHelper() {
		return err
	}
	s.alog.Infof("the core to stop went with the helper: %v", err)
	s.helperWent()
	return nil
}

// changingHelper is called before the helper is installed or removed, and what
// it returns once that ended without helperGiven or helperRemoved to follow.
// Meanwhile a core that goes with the helper is no crash (goesWithHelper); if
// it did, and nobody has brought it back, it is one then.
func (s *Service) changingHelper() (done func()) {
	s.helperMissed.Store(false)
	s.helperChanging.Store(true)
	return func() {
		s.mu.Lock()
		s.state.oldHelperCore = false
		s.mu.Unlock()
		s.helperChanging.Store(false)
		s.goBackground(func() {
			if s.d.mgr.Running() {
				if s.helperMissed.Load() && s.tunMissing() {
					s.startedWithoutHelper()
				}
				return
			}
			cause := core.ErrStateUnknown
			ctx, cancel := s.svcCtx(5 * time.Second)
			if !s.helperThere(ctx) {
				cause = helper.ErrNotRunning // and no use waiting for it
				s.helperWent()
			}
			cancel()
			s.handleCrash(cause) // unless the core is meant to be stopped
		})
	}
}

// goesWithHelper reports whether the core, which is gone, was run by the
// helper that is being replaced or removed: whoever does that brings it back.
// The new helper may answer before helperGiven has had its turn. While the old
// one does, it is a crash like any other: the user may be at the prompt yet.
func (s *Service) goesWithHelper() bool {
	s.mu.Lock()
	ran, old, bin := s.state.tunRunner, s.state.oldHelperCore, s.state.coreBin
	s.mu.Unlock()
	if r := s.registeredCore(); r != nil && r.installed {
		bin = r.bin // which the helper is installed for
	}
	if !ran || !old && !s.helperChanging.Load() {
		return false
	}
	ctx, cancel := s.svcCtx(5 * time.Second)
	defer cancel()
	if !s.helperThere(ctx) {
		return true
	}
	return old && s.d.helper.Check(ctx) == nil && s.d.helper.CheckCore(ctx, bin) == nil
}

// helperLost reports whether the core was run by a helper that does not run
// any more, whatever became of it.
func (s *Service) helperLost() bool {
	s.mu.Lock()
	ran := s.state.tunRunner
	s.mu.Unlock()
	if !ran || onPhone() {
		return false
	}
	ctx, cancel := s.svcCtx(5 * time.Second)
	defer cancel()
	return !s.helperThere(ctx)
}

func (s *Service) wantsTUN() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.settings.TUN
}

// tunMissing reports whether the core runs without the TUN that is set.
func (s *Service) tunMissing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.settings.TUN && s.state.st.Core == model.CoreRunning && !s.state.runningTUN
}

// startedWithoutHelper tells the user that the core runs without the TUN that
// is set, for lack of the helper, and has it switched on once that is back.
// While the helper is being changed that waits for the outcome
// (changingHelper).
func (s *Service) startedWithoutHelper() {
	s.helperMissed.Store(true)
	if s.helperChanging.Load() {
		return
	}
	s.helperMissed.Store(false)
	s.mu.Lock()
	stale, slow := s.state.helperStale, s.state.helperSlow
	s.mu.Unlock()
	if !stale { // which tellHelperStale tells
		err := helper.ErrNotRunning
		if slow {
			err = errHelperSilent
		}
		s.raiseTried(NewNotice(EvTUNFailed, i18n.T("TUN 模式未开启"), "").Because(err))
	}
	turn := s.helperAwaited.Add(1)
	s.goBackground(func() { s.awaitHelperBack(turn) })
}

// awaitHelperBack looks for the helper for helperRecoverWindow, and has
// helperGiven done when it is there. After that it is found when the user is
// back in the window (RecheckPermissions).
func (s *Service) awaitHelperBack(turn int64) {
	for end := time.Now().Add(helperRecoverWindow); time.Now().Before(end); {
		if st, f := s.look(perm.Helper); st.Given() {
			err := s.waitFollow(nil, f)
			if f == nil && s.tunMissing() {
				err = s.followAgain(askKey{id: perm.Helper})
			}
			if err != nil && s.tunMissing() {
				s.Raise(NewNotice(EvTUNFailed, i18n.T("TUN 模式未开启"), "").Because(err)) // another reason now
			}
			return
		}
		select {
		case <-s.rootCtx.Done():
			return
		case <-time.After(helperBackEvery):
		}
		if s.helperAwaited.Load() != turn || !s.tunMissing() {
			return
		}
	}
}
