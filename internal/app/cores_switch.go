package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/profile"
)

// Hot switch between installed cores (API.UseCore). Mihomo cannot replace
// its own binary, so the switch is a fast stop/start on the same runtime
// config, controller socket and ports: everything that can fail is done
// first (the new binary validates the current runtime.yaml with -t, and
// with TUN on the user has the TUN helper accept it, coreregister.go), then
// the old process is stopped and the new one started at once. The system
// proxy keeps pointing at the same port throughout and is never touched, nor
// is the DNS. Replacing a helper core after TUN was turned off also waits for
// its ports to become reusable by the user process. Any start failure
// puts the previous core back and starts it again.

// UseCore implements API.UseCore.
func (s *Service) UseCore(version string) error { return s.useCore(version, true) }

// useCore is UseCore; user says whether the user asks for it.
func (s *Service) useCore(version string, user bool) error {
	t, err := s.coreNamed(version)
	if err != nil {
		return err
	}
	s.mu.Lock()
	busy, set, bin := s.coreDLLocked().Active, s.state.settings, s.state.coreBin
	s.mu.Unlock()
	if bin == t.bin && set.CorePath == t.path && set.CoreVersion == t.version {
		return nil
	}
	if busy {
		return errCoreBusy
	}
	s.waitHelperProbe()
	if err := s.needCore(t, user); err != nil {
		return err
	}
	return s.useCoreNow(t, false, func() error { return s.switchCore(t.bin, t.path, t.version, user) })
}

// errCoreBusy is of a core asked for while one is downloaded or switched to.
var errCoreBusy = i18n.Error("内核正在下载中，请稍候。")

// useCoreNow does the switch to t, and shows how it goes. agreed: the user has
// typed a password for it, so a download under way does not keep it waiting,
// and has the progress record to itself.
func (s *Service) useCoreNow(t coreTarget, agreed bool, do func() error) (err error) {
	label := t.name()
	s.mu.Lock()
	dl := s.coreDLLocked()
	prev := *dl
	if prev.Active && !agreed {
		s.mu.Unlock()
		return errCoreBusy
	}
	if !prev.Active {
		*dl = model.CoreDownload{Active: true, Phase: phaseVerify, Version: label}
		if prev.Version == t.version {
			dl.Bytes, dl.Total = prev.Bytes, prev.Total
		}
	}
	s.mu.Unlock()
	s.em.emit(TopicCoreDownload)

	defer func() { s.logOp("use core "+label, err) }()
	err = do()
	_, asks := AuthNeeded(err)
	if !prev.Active {
		s.updateCoreDL(func(dl *model.CoreDownload) {
			switch {
			case asks:
				*dl = prev // nothing was done
			case err != nil:
				*dl = model.CoreDownload{Version: label, Error: err.Error()}
			default:
				*dl = model.CoreDownload{Version: label, Done: label, Bytes: dl.Bytes, Total: dl.Total}
			}
		})
	}
	s.em.emit(TopicCores)
	if err == nil {
		s.Settle(UntilCoreUpdated) // the update that failed, tried again
		s.setWaitingCore("")
		s.opNeeded(perm.RegisterCore) // no more
	}
	return err
}

// switchCore performs the switch; the progress record is already active.
// desiredPath is the CorePath to store ("" for the bundled core). While the
// user has to agree first it returns needCore's error.
func (s *Service) switchCore(target, desiredPath, version string, user bool) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	// Ensure bootstrap's background helper probe (if running) has finished
	// before checking whether the helper has to accept the new binary.
	s.waitHelperProbe()
	t := coreTarget{bin: target, path: desiredPath, version: version}
	if err := s.needCore(t, user); err != nil {
		return err // TUN was turned on meanwhile
	}
	if user {
		defer s.byUser()()
	}
	return s.switchCoreLocked(t, false)
}

// tryCore has the core at bin say its version, and check the configuration
// there is, without touching the one that runs.
func (s *Service) tryCore(ctx context.Context, bin string) (version string, err error) {
	ctx, cancel := s.ctrlCtx(ctx, tryCoreTimeout)
	defer cancel()
	version, err = s.d.core.Version(ctx, bin)
	if err != nil {
		return "", fmt.Errorf(i18n.T("内核无法运行：%v"), err)
	}
	if _, err := os.Stat(s.runtime); err == nil {
		if err := s.d.core.Validate(ctx, bin, s.workDir, s.runtime); err != nil {
			return "", fmt.Errorf(i18n.T("新内核无法运行当前配置，已保留现有内核：%v"), err)
		}
	}
	return version, nil
}

// switchCoreLocked is switchCore for a core the helper accepts, if TUN is on;
// it never prompts. lost: the helper was installed anew, and the core it ran
// went with the old one. opMu must be held.
func (s *Service) switchCoreLocked(t coreTarget, lost bool) error {
	target, desiredPath, version := t.bin, t.path, t.version
	s.mu.Lock()
	s.resetCrashRecoveryLocked()
	prevState := s.state.st.Core
	prevPath := s.state.settings.CorePath
	prevVersion := s.state.settings.CoreVersion
	prevBin := s.state.coreBin
	helperOK, stale := s.state.helperOK, s.state.helperStale
	s.mu.Unlock()
	wasRunning := prevState == model.CoreRunning || prevState == model.CoreStarting
	// A core that could not start (missing file, failed start) is given
	// another go with the new binary once there is a subscription.
	_, hasSub := s.d.store.Current()
	retryStart := !wasRunning && hasSub && (prevState == model.CoreMissing || prevState == model.CoreError)

	if lost && wasRunning && prevBin == target {
		s.setActiveCore(desiredPath, version)
		return s.restartOffHelperLocked()
	}
	if prevPath == desiredPath && prevVersion == version && prevBin == target {
		return nil
	}
	if prevBin == target {
		// Same file, different bookkeeping (a custom path that is one of ours).
		s.setActiveCore(desiredPath, version)
		return nil
	}

	phase := func(p string) {
		s.updateCoreDL(func(dl *model.CoreDownload) {
			if dl.Version == t.name() { // else another one is downloaded (useCoreNow)
				dl.Phase = p
			}
		})
	}

	// 1. Everything that can fail without touching the running core.
	ctx, cancel := s.svcCtx(tryCoreTimeout)
	defer cancel()
	reported, err := s.tryCore(ctx, target)
	if err != nil {
		if lost {
			return errors.Join(err, s.restartOffHelperLocked())
		}
		return err
	}

	if wasRunning && !lost {
		if err := s.switchHold(ctx, target); err != nil {
			return err // the one that runs goes on
		}
	}
	_, statErr := os.Stat(s.runtime)
	start := s.relaunchLocked
	if wasRunning && statErr == nil {
		switch anew, err := s.writeToldLocked(); {
		case anew:
			start = s.startLocked
		case err != nil && lost:
			return errors.Join(err, s.restartOffHelperLocked())
		case err != nil:
			return err
		}
	}

	// 2. Stop the old core. The system proxy and DNS are left as they are.
	phase(phaseInstall)
	if wasRunning {
		s.endProbeRunsFor(endedByReload)
		s.stopStreams()
		if !lost {
			drainCtx, drainCancel := context.WithTimeout(ctx, s.drainTotalTimeout(false))
			s.drainConnectionsLocked(drainCtx, false)
			drainCancel()
		}
		sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
		stopErr := s.stopCoreProcess(sctx)
		scancel()
		if lost {
			s.helperWent()
			stopErr = nil // the manager had only to forget it
		}
		if stopErr != nil {
			return s.failStart(fmt.Errorf(i18n.T("停止内核失败：%v"), stopErr), model.CoreError)
		}
		s.noteCoreStopped()
		s.mu.Lock()
		s.state.st.Core = model.CoreStopped
		s.mu.Unlock()
		s.em.emit(TopicStatus)
	}
	// 3. Point the settings at the new core. The helper still accepts the
	// previous one, unless it was installed anew: TUN is off then, and the
	// user told of it.
	use := func(path, version string) {
		s.setActiveCore(path, version)
		if (helperOK || stale || lost) && s.wantsTUN() {
			s.askHelperAgain()
		}
	}
	rollback := func() { use(prevPath, prevVersion) }
	use(desiredPath, version)
	s.mu.Lock()
	resolved := s.state.coreBin
	s.mu.Unlock()
	if resolved != target {
		rollback()
		return s.afterSwapFailure(wasRunning, start, errors.New(i18n.T("下载的内核文件无法使用，已恢复原内核。")))
	}

	// 4. Start the new core on the same config, or just record its version.
	from := describeCore(prevVersion, prevPath)
	to := describeCore(version, desiredPath)
	if wasRunning {
		phase(phaseStart)
		// One that had something to run and was stopped for this is to run on:
		// that the new one waits for the keychain is no switch then.
		if err := start(); err != nil && !((lost || statErr != nil) && s.heldDownLocked(err)) {
			rollback()
			s.alog.Errorf("core switch %s → %s failed, rolled back: %v", from, to, err)
			if rerr := s.bringBackLocked(start); rerr != nil {
				return fmt.Errorf(i18n.T("新内核启动失败：%v。已恢复原内核，但原内核也未能启动：%v"), err, rerr)
			}
			return heldOr(err, fmt.Errorf(i18n.T("新内核启动失败：%v。已恢复并重新启动原内核。"), err))
		}
	} else if retryStart {
		phase(phaseStart)
		if err := s.startLocked(); err != nil && !s.heldDownLocked(err) {
			rollback()
			s.alog.Errorf("core switch %s → %s: start failed, rolled back: %v", from, to, err)
			return fmt.Errorf(i18n.T("新内核启动失败：%v。已恢复原内核。"), err)
		}
	}
	if !s.running() {
		s.mu.Lock()
		s.state.st.CoreVersion = normalizeVersion(reported)
		s.mu.Unlock()
		s.em.emit(TopicStatus)
	}
	if stale && s.tunMissing() && s.refreshHelper() {
		// It is the core the helper has: TUN can come up after all.
		if err := s.restartLocked(); err != nil {
			s.alog.Warnf("core switch: restart with TUN: %v", err)
		}
	}
	if helperOK && !s.wantsTUN() {
		s.refreshHelper() // which may not accept this core: it does once TUN is turned on
	}
	s.alog.Infof("core switched: %s → %s (%s)", from, to, normalizeVersion(reported))
	return nil
}

// describeCore names a core for the log.
func describeCore(version, path string) string {
	switch {
	case version != "":
		return version
	case path != "":
		return path
	}
	return "bundled"
}

// askHelperAgain is refreshHelper for the core that was just switched to, or
// back to: a helper that is slow to answer counts as before (helperTakes).
func (s *Service) askHelperAgain() {
	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()
	if bin == "" {
		s.refreshHelper()
		return
	}
	s.learnBundledHelper()
	s.helperTakes(s.rootCtx, bin)
}

// afterSwapFailure has start bring the previous core up again when the switch
// failed after it was stopped, and returns err.
func (s *Service) afterSwapFailure(wasRunning bool, start func() error, err error) error {
	if wasRunning {
		if rerr := s.bringBackLocked(start); rerr != nil {
			return fmt.Errorf(i18n.T("%v 原内核重新启动也失败了：%v"), err, rerr)
		}
	}
	return err
}

// bringBackLocked has start, relaunchLocked most often, bring up the core that
// ran before a switch that failed. When that does not come up either, nothing
// is left pointing at it. opMu must be held.
func (s *Service) bringBackLocked(start func() error) error {
	err := start()
	if err == nil || s.running() {
		return err
	}
	err = s.leftDownLocked(err)
	s.heldDownLocked(err)
	return err
}

// setActiveCore persists CorePath / CoreVersion and re-resolves the
// binary; opMu must be held.
func (s *Service) setActiveCore(path, version string) {
	_ = s.updateSettings(func(set *model.Settings) {
		set.CorePath = path
		set.CoreVersion = version
		s.resolveBinaryLocked()
	})
	s.em.emit(TopicSettings, TopicStatus)
}

// switchHold is keyWanted while no core would come up after a switch to bin,
// for want of the keychain (relaunchLocked). A runtime.yaml that is gone is no
// reason to stay with the core that runs: nothing is, to start it on again.
func (s *Service) switchHold(ctx context.Context, bin string) error {
	if _, err := os.Stat(s.runtime); err != nil || s.keyWanted() == nil {
		return nil
	}
	s.mu.Lock()
	tun, helperOK := s.state.settings.TUN, s.state.helperOK
	s.mu.Unlock()
	if tun { // as helperTakes, of which nobody is to hear yet
		cctx, cancel := s.ctrlCtx(ctx, 5*time.Second)
		err := s.d.helper.Check(cctx)
		if err == nil {
			err = s.d.helper.CheckCore(cctx, bin)
		}
		cancel()
		helperOK = err == nil || isSlow(err) && helperOK
	}
	if !s.lacksLockedAuth(s.runtime) && (!tun || helperOK && hasTUN(s.runtime)) {
		if _, err := s.toldRuntime(); err == nil {
			return nil
		}
	}
	return s.keyHoldFor(tun && helperOK)
}

// relaunchLocked starts the resolved core on the runtime config that is
// already on disk, skipping the recompose startLocked does; opMu must be
// held. What the core was told since that was written is in it already
// (writeToldLocked). Without a runtime config yet it falls back to a full start.
func (s *Service) relaunchLocked() error {
	if s.rootCtx.Err() != nil {
		return errors.New(i18n.T("Lanflow 正在退出，内核不再启动。"))
	}
	if err := s.waitGeoReady(); err != nil {
		return err
	}
	if _, err := os.Stat(s.runtime); err != nil || s.lacksLockedAuth(s.runtime) {
		return s.startLocked()
	}
	s.mu.Lock()
	s.resolveBinaryLocked()
	bin := s.state.coreBin
	set := copySettings(s.state.settings)
	helperOK := s.state.helperOK
	if bin != "" {
		s.state.st.Core = model.CoreStarting
		s.state.st.CoreError = ""
	}
	s.mu.Unlock()
	s.em.emit(TopicStatus)
	if bin == "" {
		return errors.New(coreMissingText(set.CorePath, core.ErrNotFound))
	}
	if set.TUN && (!helperOK || !s.helperTakes(s.rootCtx, bin) || !hasTUN(s.runtime)) {
		// The config on disk may be one with TUN, or, where the core ran
		// without it for lack of the helper, one with none.
		return s.startLocked()
	}
	if err := s.waitStartPort(set, helperOK, model.CoreStopped); err != nil {
		return s.failStart(err, model.CoreError)
	}
	s.mu.Lock()
	s.state.keyHeld = false
	s.mu.Unlock()
	return s.launchLocked(bin, set, helperOK, model.CoreStopped)
}

// toldRuntime is runtime.yaml with what the core has been told since that was
// written (hotInputs). When nothing can be composed any more the settings alone
// say that, as far as they do.
func (s *Service) toldRuntime() ([]byte, error) {
	last, err := os.ReadFile(s.runtime)
	if err != nil {
		return nil, err
	}
	var now profile.Output
	in, _, err := s.buildInput(composeArgs{})
	if err == nil {
		in.SkipLines = true
		now, err = s.d.prof.Compose(in)
	}
	if err != nil {
		if now, err = s.d.prof.Compose(settingsInput(s.Settings())); err != nil {
			return nil, err
		}
		return withHotSet(last, now.YAML)
	}
	return withHot(last, now.YAML)
}

// hasTUN reports whether the runtime config at path switches TUN on.
func hasTUN(path string) bool {
	var cfg struct {
		TUN struct {
			Enable bool `yaml:"enable"`
		} `yaml:"tun"`
	}
	data, err := os.ReadFile(path)
	return err == nil && yaml.Unmarshal(data, &cfg) == nil && cfg.TUN.Enable
}
