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

// Having TUN's helper accept another core (specs/permission-on-use §3.3). The
// helper runs only the cores the user has agreed to with their password, so
// with TUN on a switch is perm.RegisterCore: the user agrees first, while the
// core in use runs on, and the switch follows (permOp.after). Whatever comes
// before that ends with nothing changed. With TUN off a switch needs no helper
// and prompts for nothing: turning TUN on has the helper take the core.

// coreTarget is a core to switch to.
type coreTarget struct {
	bin     string // the binary
	path    string // Settings.CorePath for it, "" for the bundled core
	version string // "" for the bundled core
}

// name names t for the log and the progress record.
func (t coreTarget) name() string {
	if t.version == "" {
		return i18n.T("内置")
	}
	return t.version
}

// coreNamed is the installed core of version, "" for the bundled one.
func (s *Service) coreNamed(version string) (coreTarget, error) {
	version = normalizeVersion(version)
	if version == "" || s.isBundledVersion(version) {
		bin, _ := s.bundledCore()
		if bin == "" {
			return coreTarget{}, errors.New(coreMissingText("", core.ErrNotFound))
		}
		return coreTarget{bin: bin}, nil
	}
	if err := checkVersionName(version); err != nil {
		return coreTarget{}, err
	}
	if !s.isInstalled(version) {
		return coreTarget{}, fmt.Errorf(i18n.T("内核 %s 未安装。"), version)
	}
	bin := s.coreVersionPath(version)
	return coreTarget{bin: bin, path: bin, version: version}, nil
}

// coreSwitch is what the service knows of the switches that need the user;
// coresState.mu guards it.
type coreSwitch struct {
	// chosen is the core of the click that SwitchCoreFrom has the user asked
	// for. Without one the operation is about the core that waits
	// (model.InstalledCore.Waiting). What an agent called for is neither: the
	// user would agree to a core they have not chosen.
	chosen *coreTarget
	// registered is the core the helper has just accepted, until the switch
	// that follows.
	registered *registeredCore
	// waitsForUser is model.InstalledCore.NeedsUser of the core that waits.
	waitsForUser bool
}

// registeredCore is a core the user has agreed to.
type registeredCore struct {
	coreTarget
	// installed: the helper was installed anew for it, which ended the core
	// it ran. Set while that is under way too.
	installed bool
	agreed    bool // it is done, and the switch follows
}

func (s *Service) registeredCore() *registeredCore {
	s.cores.mu.Lock()
	defer s.cores.mu.Unlock()
	return s.cores.registered
}

func (s *Service) setRegisteredCore(r *registeredCore) {
	s.cores.mu.Lock()
	defer s.cores.mu.Unlock()
	s.cores.registered = r
}

// bringsCoreBack reports whether a switch follows the installation of the
// helper that is under way or has just ended, and brings the core back.
func (s *Service) bringsCoreBack() bool {
	r := s.registeredCore()
	return r != nil && r.installed
}

// coreToRegister is what perm.RegisterCore is about now.
func (s *Service) coreToRegister() (coreTarget, bool) {
	s.cores.mu.Lock()
	chosen := s.cores.chosen
	s.cores.mu.Unlock()
	if chosen != nil {
		return *chosen, true
	}
	v := s.waitingCore()
	if v == "" {
		return coreTarget{}, false
	}
	t, err := s.coreNamed(v)
	return t, err == nil
}

// coreLacksUser reports whether TUN goes on with t only once the user has the
// helper accept it. An error says that it cannot be told now.
func (s *Service) coreLacksUser(t coreTarget) (bool, error) {
	if onPhone() {
		return false, nil
	}
	s.mu.Lock()
	bin := s.state.coreBin
	// A TUN that is set and does not run for lack of the helper loses nothing:
	// installing the helper is up to the user, whatever the core.
	inUse := s.state.settings.TUN && (s.state.helperOK || s.state.helperSlow || s.state.runningTUN)
	s.mu.Unlock()
	if !inUse || bin == "" || bin == t.bin {
		return false, nil
	}
	if s.helperChanging.Load() {
		return true, ErrTUNChanging
	}
	ctx, cancel := s.svcCtx(permQueryTimeout)
	defer cancel()
	err := s.d.helper.Check(ctx)
	if err == nil {
		err = s.d.helper.CheckCore(ctx, t.bin)
	}
	if isSlow(err) {
		return true, errHelperSilent
	}
	return err != nil, nil
}

// needCore is an AuthError while the switch to t is up to the user, and
// changes nothing. What Lanflow does by itself never touches a TUN that is
// set, whatever the helper would take.
func (s *Service) needCore(t coreTarget, user bool) error {
	lacks, err := s.coreLacksUser(t)
	if !user && !lacks && !onPhone() {
		s.mu.Lock()
		lacks = s.state.settings.TUN && s.state.coreBin != "" && s.state.coreBin != t.bin
		s.mu.Unlock()
	}
	if !lacks {
		return nil
	}
	if err != nil && user {
		return err
	}
	return &AuthError{Permission: perm.Helper, State: s.lookAtPermission(perm.Helper), Op: perm.RegisterCore}
}

// ---- perm.RegisterCore ----

// coreWaits is permOp.needed. What cannot be told now is not over.
func (s *Service) coreWaits(ctx context.Context) bool {
	t, ok := s.coreToRegister()
	if !ok {
		return false
	}
	if !s.helperProbed(ctx) {
		return true // at the start nobody knows of the helper yet
	}
	s.lookAtWaitingCore()
	if r := s.registeredCore(); r != nil && r.agreed && r.bin == t.bin {
		return false // it is being switched to
	}
	lacks, _ := s.coreLacksUser(t)
	return lacks
}

// helperProbed is waitHelperProbe for as long as ctx lasts.
func (s *Service) helperProbed(ctx context.Context) bool {
	s.mu.Lock()
	done := s.helperProbeDone
	s.mu.Unlock()
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// awaitHelperRemoved waits for what the service does once the helper is
// removed, which turns TUN off.
func (s *Service) awaitHelperRemoved(ctx context.Context) error {
	s.perms.mu.Lock()
	f := s.perms.follows[askKey{perm.Helper, perm.RemoveHelper}]
	s.perms.mu.Unlock()
	if f == nil {
		return nil
	}
	select {
	case <-f.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// registerCore is permOp.run. The core in use runs on, unless the helper there
// is one that can only be installed anew.
func (s *Service) registerCore(ctx context.Context) (err error) {
	t, ok := s.coreToRegister()
	if !ok {
		return ErrAuthCanceled // removed meanwhile
	}
	defer func() { s.logHelperOp("register core "+t.name(), err) }()
	if _, err := s.tryCore(ctx, t.bin); err != nil { // before the user types a password for nothing
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	// It was put in the queue before the user removed the helper, say.
	if err := s.awaitHelperRemoved(ctx); err != nil {
		return err
	}
	if lacks, err := s.coreLacksUser(t); err != nil {
		return err
	} else if !lacks {
		return nil // SwitchCoreFrom switches
	}
	o := helper.InstallOptions{HelperBin: s.opt.helperBinary(), CoreBin: t.bin, DataDir: s.opt.DataDir}
	settled := func(err error) error {
		if undecided(err) && s.helperComesTo(func(ctx context.Context) bool {
			return s.d.helper.Check(ctx) == nil && s.d.helper.CheckCore(ctx, t.bin) == nil
		}) {
			return nil
		}
		return err
	}
	installed := false
	err = settled(s.d.helper.Register(ctx, o))
	if errors.Is(err, helper.ErrCannotRegister) {
		done := s.changingHelper()
		s.mu.Lock()
		s.state.oldHelperCore = s.state.tunRunner
		s.mu.Unlock()
		installed = true
		s.setRegisteredCore(&registeredCore{coreTarget: t, installed: true})
		if err = settled(s.d.helper.Install(ctx, o)); err != nil {
			s.setRegisteredCore(nil)
			s.refreshHelper()
			done()
		}
	}
	switch {
	case err == nil:
		s.setRegisteredCore(&registeredCore{coreTarget: t, installed: installed, agreed: true}) // useRegisteredCore goes on
		return nil
	case errors.Is(err, helper.ErrCanceled), errors.Is(err, context.Canceled):
		return err // nothing failed
	}
	return fmt.Errorf(i18n.T("权限组件未能登记新内核：%v。仍在使用原来的内核。"), err)
}

// useRegisteredCore is permOp.after: it switches to the core the helper has
// accepted, whatever was chosen since.
func (s *Service) useRegisteredCore(context.Context) error {
	r := s.registeredCore()
	if r == nil {
		return nil
	}
	return s.useCoreNow(r.coreTarget, true, func() error {
		s.opMu.Lock()
		defer s.opMu.Unlock()
		defer s.byUser()()
		lost := false
		if r.installed {
			s.mu.Lock()
			s.state.oldHelperCore = false
			lost = s.helperRunsCoreLocked()
			s.mu.Unlock()
			lost = lost && !s.helperHasCore()
			s.helperChanging.Store(false)
		}
		s.cores.mu.Lock()
		if s.cores.registered == r {
			s.cores.registered = nil
		}
		s.cores.mu.Unlock()
		return s.switchCoreLocked(r.coreTarget, lost)
	})
}

// SwitchCore implements API.SwitchCore.
func (s *Service) SwitchCore(version string) error {
	return s.SwitchCoreFrom(context.Background(), version)
}

// SwitchCoreFrom is SwitchCore for the window that is there until window ends.
func (s *Service) SwitchCoreFrom(window context.Context, version string) error {
	t, err := s.coreNamed(version)
	if err != nil {
		return err
	}
	s.cores.mu.Lock()
	s.cores.chosen = &t
	s.cores.mu.Unlock()
	defer func() {
		s.cores.mu.Lock()
		defer s.cores.mu.Unlock()
		if s.cores.chosen == &t {
			s.cores.chosen = nil
		}
	}()
	if err := s.Prompt(byWindow(window), perm.RegisterCore); err != nil {
		return err
	}
	return s.UseCore(version) // in use by now, unless the user did not have to be asked
}

// ---- the core that waits ----

// waitingCore is the version the automatic update left for the user to switch
// to, "" for none.
func (s *Service) waitingCore() string {
	s.cores.mu.Lock()
	defer s.cores.mu.Unlock()
	for _, c := range s.installedLocked() {
		if c.Waiting {
			return c.Version
		}
	}
	return ""
}

// setWaitingCore has version wait, alone; "" for none any more.
func (s *Service) setWaitingCore(version string) {
	s.markWaiting(func(c model.InstalledCore) bool { return c.Version == version })
}

// markWaiting has the cores wait that waits names. It is kept with the core,
// for the next run.
func (s *Service) markWaiting(waits func(c model.InstalledCore) bool) {
	changed := false
	for _, c := range s.scanInstalledCores() {
		if c.Waiting == waits(c) {
			continue
		}
		dir := s.coreVersionDir(c.Version)
		m, err := readCoreMeta(dir)
		if err != nil {
			m = coreMeta{Version: c.Version, Channel: c.Channel, InstalledAt: c.InstalledAt}
		}
		m.Waiting = !c.Waiting
		if err := writeCoreMeta(dir, m); err != nil {
			s.alog.Warnf("core %s: note that it waits: %v", c.Version, err)
			continue
		}
		changed = true
	}
	if changed {
		s.refreshCores()
	}
}

// settleWaitingCore has no core wait any more that is no update of the one in
// use, which the app may have brought, or of another channel than the user's.
func (s *Service) settleWaitingCore() {
	s.mu.Lock()
	channel, _ := validChannel(s.state.settings.CoreChannel)
	s.mu.Unlock()
	current := s.currentCoreVersion()
	s.markWaiting(func(c model.InstalledCore) bool {
		return c.Waiting && channelOf(c.Version) == channel && isNewer(channel, c.Version, current)
	})
	s.opNeeded(perm.RegisterCore)
}

// followCoreSettings is for the settings changed from old to what they are now:
// the core file the user has picked stays, and a core of another channel is no
// update any more.
func (s *Service) followCoreSettings(old model.Settings) {
	set := s.Settings()
	switch {
	case set.CorePath != old.CorePath:
		s.setWaitingCore("")
		s.goBackground(func() { s.opNeeded(perm.RegisterCore) })
	case set.CoreChannel != old.CoreChannel:
		s.goBackground(s.settleWaitingCore)
	}
}

// lookAtWaitingCore looks whether the switch to the core that waits takes the
// user's password.
func (s *Service) lookAtWaitingCore() {
	needs := false
	if v := s.waitingCore(); v != "" {
		if t, err := s.coreNamed(v); err == nil {
			needs, _ = s.coreLacksUser(t)
		}
	}
	s.cores.mu.Lock()
	changed := s.cores.waitsForUser != needs
	s.cores.waitsForUser = needs
	s.cores.mu.Unlock()
	if changed {
		s.em.emit(TopicCores)
	}
}

// leaveCoreForUser is what is left of an automatic update with TUN on, or with
// a core file the user has picked: the core is there, and the user switches to
// it.
func (s *Service) leaveCoreForUser(info model.CoreUpdateInfo) {
	s.setWaitingCore(info.Latest)
	s.Settle(UntilCoreUpdated) // the update that failed, tried again
	_ = s.Prompt(OnSchedule, perm.RegisterCore)
	s.alog.Infof("core %s installed; switching to it is up to the user", info.Latest)
}

// tryCoreTimeout bounds what a core is asked before a switch.
const tryCoreTimeout = 2 * time.Minute
