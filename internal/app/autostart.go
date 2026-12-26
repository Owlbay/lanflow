package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/controller"
	"lanflow/internal/core"
	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/platform/tunnel"
)

// Starts of the core that the user has not just asked for, and what a start
// needs of the user first. On a phone the core is the system VPN, for which
// the system asks the user once (specs/permission-on-use/spec.md §3.2): only
// connecting may lead to that, and only as a step of its own before the start
// (Authorize), so that waiting for the answer takes nothing from the start's
// time and an answer that comes too late starts nothing.

// autoStart is why Lanflow would start the core by itself.
type autoStart uint8

const (
	// startFirst: Lanflow was opened, or there is something to run at last (a
	// first subscription or node).
	startFirst autoStart = iota
	// startAgain: the core the user had running went away, or hangs.
	startAgain
)

// mayStartItself reports whether Lanflow may start the core without the user
// asking for it. All such starts go through it; it never makes the system
// prompt. When it does not allow startAgain the core stays down, which is no
// failure: handleExternalStopLocked. The card says when it waits for the
// keychain (keyHold), on any system.
func (s *Service) mayStartItself(why autoStart) bool {
	if err := s.keyHold(s.rootCtx); err != nil {
		s.noteHeld()
		s.alog.Infof("the core does not start: %v", err)
		return false
	}
	if !onPhone() {
		return true
	}
	return why == startAgain && s.vpnStands()
}

// vpnStands reports whether the VPN could be started as things are: the user
// allows it, and has not turned to another one since. When the system does
// not tell, the start finds out (core.ErrVPNMissing).
func (s *Service) vpnStands() bool {
	if st := s.lookAtPermission(perm.VPN); !st.Given() && st != perm.Unknown {
		return false
	}
	if s.d.vpn == nil {
		return true
	}
	ctx, cancel := s.svcCtx(permQueryTimeout)
	defer cancel()
	st, err := s.d.vpn.VPNState(ctx)
	return err != nil || st != tunnel.VPNOff
}

// needVPN is an AuthError while the user, who asks to connect, has yet to
// allow the VPN: nothing was done then. With nothing to run the start says
// that, before anybody is asked.
func (s *Service) needVPN() error {
	if !onPhone() || !s.hasConfig() {
		return nil
	}
	return s.needPermission(perm.VPN)
}

// userStart marks the context of a start that the user asked for (asUserStart).
type userStart struct{}

func asUserStart(ctx context.Context) context.Context {
	return context.WithValue(ctx, userStart{}, true)
}

// takeVPNLocked is the last step before the start of ctx: when the user, who
// asks for it, has turned to another VPN since, ours takes its place again.
// Nothing before it may fail or be called off any more, for the other VPN is
// gone then. opMu must be held.
func (s *Service) takeVPNLocked(ctx context.Context) error {
	if s.d.vpn == nil || ctx.Value(userStart{}) == nil {
		return nil
	}
	if s.startCancelled(ctx) {
		return errStartCancelled
	}
	vctx, cancel := s.ctrlCtx(ctx, permQueryTimeout)
	defer cancel()
	err := s.d.vpn.EnableVPN(vctx)
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New(i18n.T("系统没有响应"))
	}
	if err != nil {
		return fmt.Errorf(i18n.T("无法启动系统 VPN：%w"), err)
	}
	return nil
}

// vpnNotTaken is a start that ended in takeVPNLocked: its config is not to
// blame.
type vpnNotTaken struct{ error }

func (e *vpnNotTaken) Unwrap() error { return e.error }

// startedForUser is the outcome of a start of ctx that the user asked for and
// that returned err. One that the VPN was missing for after all, though it was
// there a moment before (needVPN), asks for it like one that never had it.
func (s *Service) startedForUser(ctx context.Context, err error) error {
	if err != nil || s.running() || s.startCancelled(ctx) {
		return err
	}
	return s.needVPN()
}

// hasConfig reports whether there is something to run: a subscription in use,
// or nodes of the user's own.
func (s *Service) hasConfig() bool {
	_, ok := s.d.store.Current()
	return ok || len(s.d.store.ManualNodes()) > 0
}

// connectFromOutside connects for a click on a widget or a tile that lacked
// the user's permission for the VPN and has opened the app for it.
func (s *Service) connectFromOutside() {
	if st := s.Status().Core; st == model.CoreRunning || st == model.CoreStarting {
		return
	}
	// Nothing is left to be done later (Work.Do): the connection card has the
	// refusal, and its button.
	var err error
	if s.hasConfig() {
		err = s.Authorize(FromTray(), perm.VPN, Work{Name: "connect"})
		if _, need := AuthNeeded(err); err != nil && !need && !errors.Is(err, ErrAuthCanceled) {
			s.askingFailed(err)
		}
	}
	if err == nil {
		err = s.StartCore() // Status has the reason
	}
	s.failedOutside(err)
}

// askingFailed has the connection card say that the user could not be asked for
// the VPN, unless the core is on its way by now.
func (s *Service) askingFailed(err error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if st := s.Status().Core; st == model.CoreStopped || st == model.CoreError {
		_ = s.failStart(fmt.Errorf(i18n.T("无法启动系统 VPN：%w"), err), model.CoreError)
	}
}

// failedOutside takes the window to where the reason is that a click on a
// widget or a tile did not connect; nil, or called off: there is none.
func (s *Service) failedOutside(err error) {
	if err == nil || errors.Is(err, ErrAuthCanceled) {
		return
	}
	s.alog.Infof("connect from a widget or tile: %v", err)
	if open := s.openPlace.Load(); open != nil { // else the window is new, and there already
		(*open)(PlaceOverview)
	}
}

// OnOpenPlace sets what takes the window, which came up for a click outside
// it, to where a click on a notice's notification would.
func (s *Service) OnOpenPlace(open func(NoticePlace)) { s.openPlace.Store(&open) }

// What the user last asked of the connection in this run (Service.wish): the
// VPN found up when the app opened is theirs to decide about.
const (
	wishNone int32 = iota
	wishOn
	wishOff
)

const (
	// vpnUpTimeout bounds each question of one look at the VPN as the app opens.
	vpnUpTimeout = 10 * time.Second
	// vpnWaitEvery and vpnWaitFor are how often, and for how long, one is
	// looked at that is on its way up or down.
	vpnWaitEvery = 500 * time.Millisecond
	vpnWaitFor   = time.Minute
)

// adoptVPN takes over the VPN that is up as the app opens: iOS leaves it when
// it ends the app, and lets the user turn it on in its settings. One on its
// way is waited for in the background, with nothing held up meanwhile.
func (s *Service) adoptVPN() {
	if s.d.vpnUp == nil || s.lookAtVPN() {
		return
	}
	s.watchVPN(s.lookAtVPN, "not taken over")
}

// watchVPN has look look at the VPN in the background until that was the last
// time. One that is neither up nor down for long is left, which the log says as
// left.
func (s *Service) watchVPN(look func() (last bool), left string) {
	every, limit := vpnWaitEvery, vpnWaitFor
	if s.vpnWaitEvery > 0 {
		every = s.vpnWaitEvery
	}
	if s.vpnWaitFor > 0 {
		limit = s.vpnWaitFor
	}
	s.goBackground(func() {
		tick, end := time.NewTicker(every), time.NewTimer(limit)
		defer tick.Stop()
		defer end.Stop()
		for {
			select {
			case <-s.rootCtx.Done():
				return
			case <-end.C:
				s.alog.Warnf("the VPN is neither up nor down after %v: %s", limit, left)
				return
			case <-tick.C:
				if look() {
					return
				}
			}
		}
	})
}

// lookAtVPN is one look of adoptVPN, and reports whether it was the last.
func (s *Service) lookAtVPN() bool {
	ctx, cancel := s.svcCtx(vpnUpTimeout)
	up, err := s.d.vpnUp(ctx)
	cancel()
	if err != nil {
		return false
	}
	if !up {
		s.tellVPNEnd(wishNone)
		return true
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.mu.Lock()
	bin, set, idle := s.state.coreBin, copySettings(s.state.settings), s.state.st.Core == model.CoreStopped
	s.mu.Unlock()
	if !idle || s.rootCtx.Err() != nil { // the user was faster
		return true
	}
	switch s.wish.Load() {
	case wishOn:
		return false // their start is next, or it came to nothing
	case wishOff:
		_ = s.stopFoundVPNLocked(set)
		return true
	}
	spec := core.Spec{Bin: bin, WorkDir: s.workDir, Config: s.runtime, Controller: s.ctrlAddr, LogFile: s.logFile}
	runs := s.keptConfigLocked(spec)
	err = errOpenProxy
	if !s.lacksLockedAuth(s.runtime) {
		ctx, cancel := s.svcCtx(vpnUpTimeout) // from here on: opMu may have taken long
		defer cancel()
		err = s.d.mgr.Adopt(ctx, spec, s.runnerFor(set.TUN))
	}
	switch {
	case err == nil:
		s.alog.Infof("took over the running VPN")
		s.adoptedVPNLocked(set, runs)
	case errors.Is(err, core.ErrNothingToAdopt): // on its way
		return false
	case s.mayStartItself(startAgain):
		s.alog.Warnf("take over the running VPN: %v; starting it again", err)
		// It may have failed before the VPN was to stop, which is up then.
		if err := s.startLocked(); notStopped(err) || s.vpnGone() {
			s.tellIfDownLocked(err)
		}
	}
	return true
}

// lookAtVPNEnd is for the user who comes back to Lanflow, which has no VPN: one
// they turned on in the system settings may have ended meanwhile. It asks the
// system, so neither the UI thread nor a holder of opMu may call it.
func (s *Service) lookAtVPNEnd() {
	wish := s.wish.Load()
	if s.d.vpnEnd != nil && s.Status().Core == model.CoreStopped && s.vpnGone() {
		s.tellVPNEnd(wish)
	}
}

// tellVPNEnd says how the VPN ended that Lanflow did not run and finds down,
// once, unless the user has asked for something since the last they asked was
// wish. Nobody but the user starts it again.
func (s *Service) tellVPNEnd(wish int32) {
	if s.d.vpnEnd == nil {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.Status().Core != model.CoreStopped || s.rootCtx.Err() != nil {
		return // of the VPN that Lanflow runs now, handleCrash hears
	}
	cause := s.d.vpnEnd()
	if cause == nil || s.wish.Load() != wish {
		return
	}
	s.alog.Infof("the VPN ended, which Lanflow did not run: %v", cause)
	// It was up since what was said of an end before. A notification that the
	// VPN has shown of this one is in the place of that one, and what waits in
	// 消息 is told of once this one does: without it, it would be taken away.
	queue, messages := s.settle(func(n Notice) bool { return n.Until() == UntilCoreRuns }, saidByVPN(cause))
	defer s.emitNotices(queue, messages)
	switch {
	case errors.Is(cause, core.ErrUserStop):
	case errors.Is(cause, core.ErrVPNTaken):
		s.tellVPNTaken(cause)
	case errors.Is(cause, core.ErrVPNEnded), errors.Is(cause, core.ErrVPNKilled):
		s.tellVPNEnded(cause)
	default:
		s.recordCoreExit(cause)
		s.tellConnDown("", cause, coreGone{})
	}
}

// askVPN asks the system about the VPN; known is false when it does not say.
func (s *Service) askVPN() (up, known bool) {
	if s.d.vpnUp == nil {
		return false, false
	}
	ctx, cancel := s.svcCtx(vpnUpTimeout)
	defer cancel()
	up, err := s.d.vpnUp(ctx)
	return up, err == nil
}

// vpnGone reports whether the system says that the VPN is down.
func (s *Service) vpnGone() bool {
	up, known := s.askVPN()
	return known && !up
}

// foundVPN reports whether a VPN is up that the manager does not know of: this
// run neither started it nor took it over.
func (s *Service) foundVPN() bool {
	if s.d.mgr.Running() {
		return false
	}
	up, known := s.askVPN()
	return known && up
}

// stopFoundVPNLocked takes down the VPN of foundVPN. opMu must be held.
func (s *Service) stopFoundVPNLocked(set model.Settings) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := s.runnerFor(set.TUN).Stop(ctx)
	s.logOp("stop the VPN found up", err)
	if err != nil {
		return s.failStart(stopFailed(err), model.CoreError)
	}
	return nil
}

// keptConfigLocked returns the config that the VPN found up runs, nil when
// that is not known, and has runtime.yaml be it: the last start of Lanflow may
// have put another one there. opMu must be held.
func (s *Service) keptConfigLocked(spec core.Spec) []byte {
	was, _ := os.ReadFile(s.runtime)
	k, ok := s.d.core.HelperRunner().(core.ConfigKeeper)
	if !ok {
		return was
	}
	runs, err := k.KeptConfig(spec)
	if err != nil {
		s.alog.Infof("what the VPN runs is not known: %v", err)
		return nil
	}
	if !bytes.Equal(runs, was) {
		if err := fsx.WriteFile(s.runtime, runs, 0o600); err != nil {
			s.alog.Warnf("keep the config that the VPN runs: %v", err)
		}
	}
	return runs
}

// adoptedVPNLocked is adoptedLocked for the VPN, whose core runs the config
// runs (keptConfigLocked): the one it was last given, whatever the user has
// changed since. When the settings of now make another one the core loads
// that. The VPN starts again only where it cannot be loaded. opMu must be held.
func (s *Service) adoptedVPNLocked(set model.Settings, runs []byte) {
	s.readRuntimeLocked()
	if port := probePortOf(runs); port != 0 {
		// Each run of Lanflow picks a port of its own (newServiceWith), but the
		// core listens on this one.
		s.mu.Lock()
		s.state.probePort = port
		s.mu.Unlock()
	}
	p, err := s.prepare(composeArgs{itself: true})
	same := err == nil && s.runsSameLocked(set, runs, p.out.YAML)
	s.adoptedLocked(set, set.TUN)
	switch {
	case same:
		s.tookConfig(runs)
	case runs != nil:
		s.noteRuns(runs, nil, nil)
	}
	switch {
	case s.rootCtx.Err() != nil, same, s.wish.Load() != wishNone: // the user's start or stop is next
		p.discard()
		return
	case err == nil:
		s.alog.Infof("the VPN runs an older config: loading that of now")
		if s.keepsTUN(runs, p.out.YAML) {
			err = s.reloadPrepared(p)
		} else {
			p.discard()
			err = errOtherTUN
		}
		if err == nil {
			return
		}
		if before, refused := s.refusedBefore(p.out.YAML); refused { // no use starting on it again
			s.alog.Warnf("load the config of now: %v", err)
			err = &configRefused{startFailed(before)}
		}
		if refused := (*configRefused)(nil); !errors.As(err, &refused) && s.rootCtx.Err() == nil && s.mayStartItself(startAgain) {
			s.alog.Warnf("load the config of now: %v; starting the VPN again", err)
			s.tellIfDownLocked(s.restartLocked())
			return
		}
	}
	s.alog.Warnf("the VPN goes on with the config it has: %v", err)
	s.Raise(rolledBack(err, err.Error()))
}

// errOtherTUN: see keepsTUN. For the log.
var errOtherTUN = errors.New("its TUN is another one")

// keepsTUN reports whether the core, which runs the config runs, can load next
// without a new start (core.TUNKeeper); on a desktop it always can.
func (s *Service) keepsTUN(runs, next []byte) bool {
	if !onPhone() {
		return true
	}
	k, ok := s.d.core.HelperRunner().(core.TUNKeeper)
	return !ok || k.KeepsTUN(runs, next)
}

// renewal is a start of the VPN for another TUN, in the start's context: for
// who asked for the change it is a reload.
type renewal struct {
	was     model.Settings // what the core did before, of toldKeys
	refused error          // why the new config did not start; the one before may have
}

type renewing struct{}

func renewalOf(ctx context.Context) *renewal {
	r, _ := ctx.Value(renewing{}).(*renewal)
	return r
}

// tunKept is an error of renewTUNLocked: the VPN runs what it ran before, or is
// down. Who stored the change for good all the same takes it back (keptTUN), or
// each one after it would break the connection again.
type tunKept struct {
	error
	mayBeUp bool // it did not stop in time: nobody knows yet
}

func (e *tunKept) Unwrap() error { return e.error }

func keptTUN(err error) bool {
	var k *tunKept
	return errors.As(err, &k)
}

// renewTUNLocked starts the running VPN again for next, whose config needs
// another TUN. Nobody is asked: one that could not start again stays as it is,
// and one that has been stopped, or is being, is left to that. When next does
// not start and the config before does, that is a configRefused, as of a
// reload.
//
// Whatever the user does is tried: they see what comes of it, and it may be
// what puts the config right. What Lanflow does by itself (itself) comes again
// and again, so the same config is not tried twice (refusedBefore), and nobody
// may be there to see that the VPN is down after it. opMu must be held.
func (s *Service) renewTUNLocked(next prepared) error {
	if s.stopping.Load() > 0 || !s.d.mgr.Running() {
		return nil // the next start composes afresh; handleCrash waits for opMu
	}
	stays := func(why any) error {
		return fmt.Errorf(i18n.T("内核重新加载配置失败：%v。仍在使用之前的配置。"), why)
	}
	if !s.mayStartItself(startAgain) {
		return &tunKept{error: stays(&AuthError{Permission: perm.VPN, State: s.lookAtPermission(perm.VPN)})}
	}
	if next.itself {
		if why, refused := s.refusedBefore(next.out.YAML); refused {
			s.alog.Infof("the VPN did not start with this config before: it goes on with the one it has")
			return &tunKept{error: &configRefused{stays(why)}}
		}
	}
	s.alog.Infof("the config needs another TUN: starting the VPN again")
	r := &renewal{was: s.runningSettings()}
	err := s.restartLockedCtx(context.WithValue(s.startScope(), renewing{}, r))
	mayBeUp := s.mayBeUp(err)
	switch {
	case !next.itself:
	case mayBeUp:
		s.tellOnceDownLocked(err) // who says the rest cannot say this
	case !next.says:
		s.tellIfDownLocked(err)
	}
	switch {
	case err != nil:
		return &tunKept{err, mayBeUp}
	case r.refused == nil:
		return nil
	case !s.running():
		return &tunKept{error: r.refused}
	}
	return &tunKept{error: &configRefused{stays(startFailure(r.refused))}}
}

// notStopped reports whether err is of a core that did not stop in time.
func notStopped(err error) bool {
	left := (*coreNotStopped)(nil)
	return errors.As(err, &left)
}

// mayBeUp reports whether err is of a VPN that did not stop, unless the system
// says that it has by now.
func (s *Service) mayBeUp(err error) bool { return notStopped(err) && !s.vpnGone() }

// afterChange is the detail of a notice that a change failed with err: kept,
// that all goes on as before, unless the VPN was started again for it and is
// down, or on its way there, which is told once it is (tellOnceDownLocked).
func (s *Service) afterChange(err error, kept string) string {
	var k *tunKept
	switch {
	case !errors.As(err, &k) || s.running():
		return kept
	case k.mayBeUp:
		return i18n.T("VPN 没有及时停止。")
	}
	return i18n.T("VPN 已断开")
}

// tellIfDownLocked says that the VPN is down, for cause, after a start again
// that nobody asked for. One that the user stopped meanwhile, or turned from in
// the system (core.ErrVPNMissing), left no error. opMu must be held.
func (s *Service) tellIfDownLocked(cause error) {
	switch {
	case cause == nil || s.stopping.Load() > 0 || s.rootCtx.Err() != nil:
	case s.mayBeUp(cause):
		s.tellOnceDownLocked(cause)
	default:
		s.tellConnDown("", cause, coreGone{})
	}
}

// tellOnceDownLocked is tellIfDownLocked for a VPN that did not stop in time
// (coreNotStopped): it waits in the background until that is down, unless the
// user does something about it first. opMu must be held.
func (s *Service) tellOnceDownLocked(cause error) {
	stands := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.state.st.Core == model.CoreError && s.state.st.CoreError == cause.Error()
	}
	s.watchVPN(func() (last bool) {
		if !stands() {
			return true
		}
		if !s.vpnGone() {
			return false
		}
		s.opMu.Lock()
		defer s.opMu.Unlock()
		if stands() && s.stopping.Load() == 0 && s.rootCtx.Err() == nil {
			s.tellConnDown("", cause, coreGone{})
		}
		return true
	}, "nobody is told")
}

// The configs that the VPN did not start with though it started with another
// one right after, by what they say (configContent): runtime.yaml.refused, on a
// phone. One that runs is not among them, whatever happened before. noteRuns
// alone writes them. opMu must be held for these.

type refusedConfig struct {
	Config string `json:"config"`
	Why    string `json:"why"` // the core's reason
}

// keptRefused is how many of them are kept, the latest ones.
const keptRefused = 16

func (s *Service) refusedPath() string { return s.runtime + ".refused" }

func (s *Service) refusedConfigs() (list []refusedConfig) {
	if !onPhone() {
		return nil
	}
	if data, err := os.ReadFile(s.refusedPath()); err == nil {
		_ = json.Unmarshal(data, &list) // a damaged file is as good as none
	}
	return list
}

func (s *Service) storeRefused(list []refusedConfig) {
	var err error
	if len(list) == 0 {
		err = os.Remove(s.refusedPath())
	} else {
		data, _ := json.Marshal(list)
		err = fsx.WriteFile(s.refusedPath(), data, 0o600)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.alog.Warnf("keep which configs did not start: %v", err)
	}
}

// refusedBefore reports whether the VPN did not start with config before, and
// why.
func (s *Service) refusedBefore(config []byte) (why string, refused bool) {
	list := s.refusedConfigs()
	if len(list) == 0 {
		return "", false
	}
	key := configContent(config)
	for _, r := range list {
		if r.Config == key {
			return r.Why, true
		}
	}
	return "", false
}

// noteRuns keeps that the core runs the config runs and, unless refused is nil,
// that it did not start with that one just before, for cause.
func (s *Service) noteRuns(runs, refused []byte, cause error) {
	was := s.refusedConfigs()
	if !onPhone() || len(was) == 0 && refused == nil {
		return
	}
	without := func(list []refusedConfig, config []byte) []refusedConfig {
		key := configContent(config)
		return slices.DeleteFunc(slices.Clone(list), func(r refusedConfig) bool { return r.Config == key })
	}
	list := was
	if refused != nil {
		list = append(without(list, refused), refusedConfig{configContent(refused), startFailure(cause)})
	}
	if list = without(list, runs); !slices.Equal(list, was) {
		s.storeRefused(list[max(0, len(list)-keptRefused):])
	}
}

// sameConfig reports whether two configs say the same (configContent); on a
// desktop, where the core that starts is not told toldKeys, with them.
func sameConfig(a, b []byte) bool {
	_, toldA := cutTold(a)
	_, toldB := cutTold(b)
	return configContent(a) == configContent(b) && (onPhone() || toldA == toldB)
}

// configContent is a hash of what a composed config says, without what differs
// from run to run (the port for the probes, the password that stands in for
// those that cannot be read) and what the running core is told besides
// (toldKeys), which no start depends on.
func configContent(config []byte) string {
	rest, _ := cutTold(config)
	var doc map[string]any
	if yaml.Unmarshal(rest, &doc) == nil {
		listeners, _ := doc["listeners"].([]any)
		for _, l := range listeners {
			if l, ok := l.(map[string]any); ok && l["name"] == probeListener {
				delete(l, "port")
			}
		}
		users, _ := doc["authentication"].([]any)
		for i, u := range users {
			if u, ok := u.(string); ok && strings.HasPrefix(u, lockedAuthUser) {
				users[i] = lockedAuthUser
			}
		}
		if data, err := yaml.Marshal(doc); err == nil {
			rest = data
		}
	}
	return contentSHA256(rest)
}

// runningSettings is the settings with what the core does instead.
func (s *Service) runningSettings() model.Settings {
	s.mu.Lock()
	set := copySettings(s.state.settings)
	set.Mode, set.MixedPort, set.AllowLAN = s.state.st.Mode, s.state.st.MixedPort, s.state.st.AllowLAN
	s.mu.Unlock()
	ctx, cancel := s.svcCtx(ctrlTimeout)
	defer cancel()
	if cfg, err := s.d.ctrl.Configs(ctx); err == nil {
		set = runningAs(set, cfg)
	}
	return set
}

// tellLocked has the core, which has just started on an older config, do what
// want says of toldKeys, and Status say what it does. opMu must be held.
func (s *Service) tellLocked(want model.Settings) {
	is := want
	ctx, cancel := s.svcCtx(ctrlTimeout)
	defer cancel()
	cfg, err := s.d.ctrl.Configs(ctx)
	if err == nil {
		is = runningAs(want, cfg)
	}
	if patch, ok := settingsPatch(is, want); ok {
		if err := s.d.ctrl.PatchConfigs(ctx, patch); err != nil {
			s.alog.Warnf("tell the core what it did before: %v", err)
		} else {
			is = want
		}
	}
	s.mu.Lock()
	s.state.st.Mode, s.state.st.MixedPort, s.state.st.AllowLAN = is.Mode, is.MixedPort, is.AllowLAN
	s.mu.Unlock()
	s.em.emit(TopicStatus)
}

// probeListener is what package profile calls the listener of the probes.
const probeListener = "lanflow-probe"

// probePortOf returns the port of the probe listener in a composed config, 0
// when it has none.
func probePortOf(config []byte) int {
	var doc struct {
		Listeners []struct {
			Name string `yaml:"name"`
			Port int    `yaml:"port"`
		} `yaml:"listeners"`
	}
	_ = yaml.Unmarshal(config, &doc) // what can be read of it counts
	for _, l := range doc.Listeners {
		if l.Name == probeListener && l.Port > 0 && l.Port < 1<<16 {
			return l.Port
		}
	}
	return 0
}

// runsSameLocked reports whether the core that runs the config runs does what
// now, composed of set, says. What the running core is told without a config
// (SetMode and its like) it is asked for.
func (s *Service) runsSameLocked(set model.Settings, runs, now []byte) bool {
	was, wasTold := cutTold(runs)
	is, isTold := cutTold(now)
	if !bytes.Equal(was, is) {
		return false
	}
	ctx, cancel := s.svcCtx(ctrlTimeout)
	cfg, err := s.d.ctrl.Configs(ctx)
	cancel()
	if err != nil {
		return wasTold == isTold
	}
	r := runningAs(set, cfg)
	return r.Mode == set.Mode && r.MixedPort == set.MixedPort && r.AllowLAN == set.AllowLAN && r.LogLevel == set.LogLevel
}

// runningAs is set with what cfg says the core does instead. The port is 0
// when the core could not have it, which is no other one.
func runningAs(set model.Settings, cfg controller.Configs) model.Settings {
	if cfg.Mode == "" { // no answer worth the name
		return set
	}
	set.Mode, set.AllowLAN = model.Mode(cfg.Mode), cfg.AllowLan
	if cfg.MixedPort != 0 {
		set.MixedPort = cfg.MixedPort
	}
	if cfg.LogLevel != "" {
		set.LogLevel = cfg.LogLevel
	}
	return set
}

// toldKeys are the top-level keys of a composed config that runningAs knows.
var toldKeys = []string{"mode:", "mixed-port:", "allow-lan:", "log-level:"}

// cutTold splits a composed config into its lines but those of toldKeys, which
// Compose writes on one line each, and these.
func cutTold(config []byte) (rest []byte, told string) {
	rest = make([]byte, 0, len(config))
	for line := range bytes.Lines(config) {
		if slices.ContainsFunc(toldKeys, func(k string) bool { return bytes.HasPrefix(line, []byte(k)) }) {
			told += string(line)
			continue
		}
		rest = append(rest, line...)
	}
	return rest, told
}
