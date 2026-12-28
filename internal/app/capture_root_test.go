package app

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/capture/trust"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
)

// rootHarness is a service that decrypts when told to, with a root the user
// has installed. The keys are in the directory keys.
func rootHarness(t *testing.T) (keys string, ft *fakeTrust, h *harness) {
	t.Helper()
	keys = testAgent(t)
	ft = &fakeTrust{installed: map[string]bool{}}
	t.Cleanup(ft.hooks())
	h = newHarness(t, nil)
	must(t, h.s.StartCore())
	chooseCapture(t, h)
	must(t, installRootNow(h.s))
	return keys, ft, h
}

func chooseCapture(t testingT, h *harness) {
	enableCapture(t, h)
	if err := h.s.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"api.example.com"}, Acknowledged: true, AutoOffMin: -1}); err != nil {
		t.Fatalf("%v", err)
	}
}

// unused has the root unused for eight days.
func unused(h *harness) {
	withCapture(h, func(c *captureState) { c.set.LastDisabled = time.Now().Add(-8 * 24 * time.Hour) })
	if err := h.s.capSave(h.s.CaptureStatus().Settings); err != nil {
		panic(err)
	}
}

// nextRun is the next run on what h has written.
func nextRun(t *testing.T, h *harness) *harness {
	t.Helper()
	next := newHarness(t, nil)
	must(t, os.CopyFS(filepath.Join(next.dir, captureDir), os.DirFS(filepath.Join(h.dir, captureDir))))
	next.s.capLoad()
	return next
}

func withCapture(h *harness, change func(c *captureState)) {
	h.s.capst.mu.Lock()
	defer h.s.capst.mu.Unlock()
	change(&h.s.capst)
}

func filesIn(dir string) (names []string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// TestCertExpiryKeepsTrustNotice: the key of a root that is not used goes by
// itself, without a prompt; the trust stays, and what was said of it too,
// until the system trusts the root no more.
func TestCertExpiryKeepsTrustNotice(t *testing.T) {
	keys, ft, h := rootHarness(t)
	s := h.s
	root, _, _ := capState(s)
	s.TakeNotices()
	prompts := ft.prompts()
	unused(h)
	for range 3 { // the hourly look
		s.captureExpire()
		s.capRecheckTrust()
		s.recheckRetired()
	}
	if k := filesIn(keys); len(k) != 0 || !ft.trusts(root) || ft.prompts() != prompts {
		t.Fatalf("keys %v, trusted %v, %d prompts", k, ft.trusts(root), ft.prompts()-prompts)
	}
	n := stands(t, h, EvCertExpired)
	if n.Title != "抓包根证书 7 天没用，私钥已删除。" || n.Detail != "系统里还留着对它的信任。" || n.Count != 1 {
		t.Fatalf("notice %+v", n)
	}
	if left := s.skippedSubjects(); !slices.Equal(left, []string{string(perm.RemoveCertificate)}) {
		t.Fatalf("left for the user: %v", left)
	}
	if st, _ := statusOf(h, perm.Certificate); !slices.Equal(st.Ops, []PermissionOp{perm.RemoveCertificate}) {
		t.Fatalf("in the list of permissions: %+v", st)
	}
	if st := s.CaptureStatus(); st.CA != model.CARetired || len(st.LeftoverRoots) != 0 || !st.CAExpires.Equal(root.NotAfter) {
		t.Fatalf("status %+v", st)
	}
	if err := s.SetCapture(true); err == nil || !strings.Contains(err.Error(), "私钥已删除") || len(filesIn(keys)) != 0 {
		t.Fatalf("turning on: %v, keys %v", err, filesIn(keys))
	}

	// The next start knows it, and has nothing new to say.
	next := nextRun(t, h)
	next.s.resumeNotices([]Notice{n})
	next.s.captureExpire()
	next.s.recheckRetired()
	next.s.recheckSkipped()
	if _, still := next.s.standing(EvCertExpired); !still || next.s.CaptureStatus().CA != model.CARetired || len(next.s.TakeNotices()) != 0 {
		t.Fatalf("after a restart: stands %v, %+v", still, next.s.CaptureStatus())
	}

	// Closed, refused, or done by the system's word alone, it is as before.
	files := filesIn(s.capDir())
	for name, x := range map[string]struct {
		say     error
		ignored bool
		want    string
	}{
		"closed":           {say: trust.ErrCanceled, want: ErrAuthCanceled.Error()},
		"refused":          {say: &trust.StillTrustedError{Err: errors.New("denied")}, want: "没有移除，系统仍信任这张根证书：denied"},
		"no effect":        {say: &trust.StillTrustedError{}, want: "没有移除，系统仍信任这张根证书。"},
		"nothing happened": {ignored: true, want: "没有移除，系统仍信任这张根证书。"},
	} {
		ft.say, ft.ignored = x.say, x.ignored
		if err := s.RunPermissionOp(perm.RemoveCertificate); err == nil || err.Error() != x.want {
			t.Fatalf("%s: %v", name, err)
		}
		if _, still := s.standing(EvCertExpired); !still || s.CaptureStatus().CA != model.CARetired || !slices.Equal(filesIn(s.capDir()), files) {
			t.Fatalf("%s: stands %v, %+v", name, still, s.CaptureStatus())
		}
	}

	ft.say, ft.ignored = nil, false
	must(t, s.RunPermissionOp(perm.RemoveCertificate))
	withdrawn(t, h, EvCertExpired)
	if st := s.CaptureStatus(); st.CA != model.CANone || ft.trusts(root) {
		t.Fatalf("removed: %+v", st)
	}
	if f := filesIn(s.capDir()); slices.ContainsFunc(f, func(n string) bool { return strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".der") }) {
		t.Fatalf("files left: %v", f)
	}
	if st, ok := statusOf(h, perm.Certificate); ok {
		t.Fatalf("still in the list: %+v", st)
	}
	// Installed again, the seven days begin anew.
	must(t, installRootNow(s))
	s.captureExpire()
	if st := s.CaptureStatus(); st.CA != model.CATrusted {
		t.Fatalf("installed again: %+v", st)
	}
}

func TestCertExpiry(t *testing.T) {
	t.Run("past its end", func(t *testing.T) {
		keys, _, h := rootHarness(t)
		withCapture(h, func(c *captureState) {
			past := *c.caCert
			past.NotAfter = time.Now().Add(-time.Hour)
			c.caCert, c.set.LastDisabled = &past, time.Time{}
		})
		h.s.captureExpire()
		if n := stands(t, h, EvCertExpired); n.Title != "抓包根证书已过期，私钥已删除。" || len(filesIn(keys)) != 0 {
			t.Fatalf("%+v, keys %v", n, filesIn(keys))
		}
	})
	t.Run("in use", func(t *testing.T) {
		keys, _, h := rootHarness(t)
		must(t, h.s.SetCapture(true))
		unused(h)
		h.s.captureExpire()
		if _, told := h.s.standing(EvCertExpired); told || len(filesIn(keys)) != 1 {
			t.Fatal("the key in use was deleted")
		}
		if used := nextRun(t, h).s.CaptureStatus().Settings.LastDisabled; time.Since(used) > time.Minute {
			t.Fatalf("on for long, last used %v ago", time.Since(used))
		}
	})
	// However decryption ended, the seven days are from then.
	for name, end := range map[string]func(h *harness){
		"in use as Lanflow died":                  func(*harness) {},
		"in use for long before Lanflow was quit": func(h *harness) { unused(h); h.s.Shutdown() },
	} {
		t.Run(name, func(t *testing.T) {
			keys, _, h := rootHarness(t)
			unused(h)
			must(t, h.s.SetCapture(true))
			end(h)
			next := nextRun(t, h)
			next.s.captureExpire()
			if _, told := next.s.standing(EvCertExpired); told || next.s.CaptureStatus().CA != model.CATrusted || len(filesIn(keys)) != 1 {
				t.Fatalf("told %v, %+v, keys %v", told, next.s.CaptureStatus(), filesIn(keys))
			}
		})
	}
	// The user answers late: the key of what they come to trust is there.
	t.Run("while it is installed", func(t *testing.T) {
		keys, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		ft.forget(root)
		unused(h)
		install := TrustHooks.Install
		TrustHooks.Install = func(ctx context.Context, der []byte) error {
			h.s.captureExpire()
			return install(ctx, der)
		}
		must(t, installRootNow(h.s))
		h.s.captureExpire()
		if now, _, _ := capState(h.s); !now.Equal(root) || h.s.CaptureStatus().CA != model.CATrusted || len(filesIn(keys)) != 1 {
			t.Fatalf("%+v, keys %v", h.s.CaptureStatus(), filesIn(keys))
		}
	})
	// Nothing stays behind, and nothing is said.
	t.Run("not trusted", func(t *testing.T) {
		keys, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		ft.forget(root)
		unused(h)
		h.s.captureExpire()
		if _, told := h.s.standing(EvCertExpired); told || h.s.CaptureStatus().CA != model.CANone || len(filesIn(keys)) != 0 {
			t.Fatalf("told %v, %+v", told, h.s.CaptureStatus())
		}
	})
	t.Run("removed in the system", func(t *testing.T) {
		_, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		unused(h)
		h.s.captureExpire()
		stands(t, h, EvCertExpired)
		prompts := ft.prompts()
		ft.forget(root)
		h.s.recheckPermissions() // the window comes to the front
		withdrawn(t, h, EvCertExpired)
		if !waitFor(func() bool { return h.s.CaptureStatus().CA == model.CANone }) || ft.prompts() != prompts {
			t.Fatalf("%+v, %d prompts", h.s.CaptureStatus(), ft.prompts()-prompts)
		}
	})
	// Without the leaf nobody can tell whether it is trusted: it may be.
	t.Run("leaf lost", func(t *testing.T) {
		_, _, h := rootHarness(t)
		withCapture(h, func(c *captureState) { c.trustLeaf = nil })
		unused(h)
		h.s.captureExpire()
		stands(t, h, EvCertExpired)
	})
	// The key is still there, so nobody says that it is not. It is tried
	// again later, not every hour.
	t.Run("the key stays", func(t *testing.T) {
		keys, _, h := rootHarness(t)
		unused(h)
		agent, tries := CaptureAgentCommand, 0
		CaptureAgentCommand = func() (*exec.Cmd, error) { tries++; return nil, errors.New("no process") }
		for range 5 {
			h.s.captureExpire()
		}
		if _, told := h.s.standing(EvCertExpired); told || tries != 1 || h.s.CaptureStatus().CA != model.CATrusted {
			t.Fatalf("told %v, tried %d times, %+v", told, tries, h.s.CaptureStatus())
		}
		CaptureAgentCommand = agent
		withCapture(h, func(c *captureState) { c.removeNext = time.Now().Add(-time.Minute) })
		h.s.captureExpire()
		if stands(t, h, EvCertExpired); len(filesIn(keys)) != 0 || h.s.capst.removeFails != 0 {
			t.Fatalf("keys %v", filesIn(keys))
		}
	})
	// A new root takes the place of the one without a key.
	t.Run("regenerated", func(t *testing.T) {
		keys, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		unused(h)
		h.s.captureExpire()
		stands(t, h, EvCertExpired)
		must(t, h.s.RunPermissionOp(perm.RegenerateCertificate))
		withdrawn(t, h, EvCertExpired)
		if st := h.s.CaptureStatus(); st.CA != model.CATrusted || ft.trusts(root) || len(filesIn(keys)) != 1 {
			t.Fatalf("%+v, the old one trusted: %v", st, ft.trusts(root))
		}
	})
}

// Of the two halves of a removal only one went through: nobody is told that
// the root was removed, but what is still there.
func TestCertPartlyRemoved(t *testing.T) {
	t.Run("the certificate stays", func(t *testing.T) {
		keys, ft, h := rootHarness(t)
		must(t, h.s.SetCapture(true))
		ft.stays = errors.New("the keychain is locked")
		err := h.s.RunPermissionOp(perm.RemoveCertificate)
		if err == nil || err.Error() != "系统已不再信任根证书，但证书还留在钥匙串里：the keychain is locked" {
			t.Fatalf("err = %v", err)
		}
		// What matters is gone, and the rest is where it can be removed.
		if st := h.s.CaptureStatus(); st.Enabled || st.CA != model.CANone || len(st.LeftoverRoots) != 1 || len(filesIn(keys)) != 0 {
			t.Fatalf("%+v, keys %v", st, filesIn(keys))
		}
		if st, _ := statusOf(h, perm.Certificate); st.Problem != err.Error() {
			t.Fatalf("%+v", st)
		}
		ft.stays = nil
		must(t, h.s.RunPermissionOp(perm.CleanCertificates))
		if st, ok := statusOf(h, perm.Certificate); ok || len(h.s.CaptureStatus().LeftoverRoots) != 0 {
			t.Fatalf("%+v", st)
		}
	})
	// They have seen to it in the system: nothing more is said of it.
	t.Run("the user removes the certificate", func(t *testing.T) {
		_, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		ft.stays = errors.New("the keychain is locked")
		problem := h.s.RunPermissionOp(perm.RemoveCertificate)
		h.s.recheckPermissions()
		h.s.capRefreshLeftovers()
		if st, _ := statusOf(h, perm.Certificate); problem == nil || st.Problem != problem.Error() {
			t.Fatalf("it is still there: %+v", st)
		}
		ft.forget(root)
		h.s.recheckPermissions() // the window comes to the front
		if !waitFor(func() bool { _, ok := statusOf(h, perm.Certificate); return !ok }) {
			st, _ := statusOf(h, perm.Certificate)
			t.Fatalf("%+v", st)
		}
	})
	t.Run("the trust stays", func(t *testing.T) {
		keys, ft, h := rootHarness(t)
		must(t, h.s.SetCapture(true))
		ft.answers(&trust.StillTrustedError{Err: errors.New("denied")})
		if err := h.s.RunPermissionOp(perm.RemoveCertificate); err == nil || !strings.Contains(err.Error(), "仍信任") {
			t.Fatalf("err = %v", err)
		}
		if st := h.s.CaptureStatus(); !st.Enabled || st.CA != model.CATrusted || len(filesIn(keys)) != 1 {
			t.Fatalf("%+v, keys %v", st, filesIn(keys))
		}
	})
	t.Run("the key stays", func(t *testing.T) {
		_, ft, h := rootHarness(t)
		root, _, _ := capState(h.s)
		agent := CaptureAgentCommand
		CaptureAgentCommand = func() (*exec.Cmd, error) { return nil, errors.New("no process") }
		if err := h.s.RunPermissionOp(perm.RemoveCertificate); err == nil || !strings.Contains(err.Error(), "私钥没有删除") {
			t.Fatalf("err = %v", err)
		}
		if st := h.s.CaptureStatus(); st.CA != model.CAUntrusted || ft.trusts(root) {
			t.Fatalf("%+v", st)
		}
		h.s.recheckPermissions()
		h.s.capRefreshLeftovers()
		if st, _ := statusOf(h, perm.Certificate); !strings.Contains(st.Problem, "私钥没有删除") {
			t.Fatalf("the key is still there: %+v", st)
		}
		CaptureAgentCommand = agent
		prompts := ft.prompts()
		must(t, h.s.RunPermissionOp(perm.RemoveCertificate)) // the rest of it
		if st, ok := statusOf(h, perm.Certificate); ok || h.s.CaptureStatus().CA != model.CANone || ft.prompts() != prompts {
			t.Fatalf("%+v, %+v", st, h.s.CaptureStatus())
		}
	})
}

// A new root takes the place of the old one while decryption is on, which
// goes on with it. The user may leave the old one trusted: that shows.
func TestRegenerateRoot(t *testing.T) {
	for _, declined := range []bool{false, true} {
		keys, ft, h := rootHarness(t)
		s := h.s
		must(t, s.SetCapture(true))
		old, _, _ := capState(s)
		prompts := ft.prompts()
		if declined {
			remove := TrustHooks.Remove
			TrustHooks.Remove = func(ctx context.Context, der []byte, leaf *x509.Certificate) error {
				ft.answers(trust.ErrCanceled)
				return remove(ctx, der, leaf)
			}
		}
		if err := s.RegenerateCA(); !errors.Is(err, ErrAuthNeeded) || ft.prompts() != prompts {
			t.Fatalf("the call alone: %v", err)
		}
		must(t, s.RunPermissionOp(perm.RegenerateCertificate))
		now, _, _ := capState(s)
		st := s.CaptureStatus()
		if now.Equal(old) || !st.Enabled || st.CA != model.CATrusted || ft.prompts() != prompts+2 || len(filesIn(keys)) != 1 {
			t.Fatalf("declined %v: %+v, %d prompts, keys %v", declined, st, ft.prompts()-prompts, filesIn(keys))
		}
		if ft.trusts(old) != declined || (len(st.LeftoverRoots) == 1) != declined {
			t.Fatalf("declined %v: the old one trusted %v, leftovers %v", declined, ft.trusts(old), st.LeftoverRoots)
		}
	}
}

// Installed as the system says, but not trusted: the administrator may not
// allow it. The root is kept, and the page says how it stands.
func TestInstalledButNotTrusted(t *testing.T) {
	testAgent(t)
	ft := &fakeTrust{installed: map[string]bool{}, ignored: true}
	t.Cleanup(ft.hooks())
	h := newHarness(t, nil)
	if err := installRootNow(h.s); err != errRootNotTrusted || h.s.CaptureStatus().CA != model.CAUntrusted {
		t.Fatalf("%v, %+v", err, h.s.CaptureStatus())
	}
}

// Lanflow ends while the system asks about a new root. Its key does not stay
// behind unknown: it goes, or the root is the one in use where the user has
// agreed after all.
func TestQuitDuringPrompt(t *testing.T) {
	for _, regenerate := range []bool{false, true} {
		// asked is the root the system asks about; over has what came of it.
		asked := func(t *testing.T) (keys string, ft *fakeTrust, h *harness, root *x509.Certificate, over chan error) {
			var ask func(s *Service) error
			if regenerate {
				keys, ft, h = rootHarness(t)
				ask = func(s *Service) error { return s.RunPermissionOp(perm.RegenerateCertificate) }
			} else {
				keys, ft = testAgent(t), &fakeTrust{installed: map[string]bool{}}
				t.Cleanup(ft.hooks())
				h, ask = newHarness(t, nil), installRootNow
			}
			up := make(chan []byte, 1)
			agree := TrustHooks.Install
			TrustHooks.Install = func(ctx context.Context, der []byte) error { up <- der; <-ctx.Done(); return ctx.Err() }
			over = make(chan error, 1)
			go func() { over <- ask(h.s) }()
			root, err := x509.ParseCertificate(<-up)
			must(t, err)
			TrustHooks.Install = agree
			t.Cleanup(func() { // what comes after the prompt uses the hooks
				h.s.Shutdown()
				waitFor(func() bool { h.s.perms.mu.Lock(); defer h.s.perms.mu.Unlock(); return h.s.perms.open == nil })
			})
			return keys, ft, h, root, over
		}
		had := 0
		if regenerate {
			had = 1
		}
		name := map[bool]string{false: "install", true: "regenerate"}[regenerate]
		t.Run(name+"/quit", func(t *testing.T) {
			keys, _, h, _, over := asked(t)
			h.s.Shutdown()
			<-over
			if !waitFor(func() bool {
				return len(filesIn(keys)) == had && !slices.Contains(filesIn(h.s.capDir()), capturePendingFile)
			}) {
				t.Fatalf("keys %v, files %v", filesIn(keys), filesIn(h.s.capDir()))
			}
		})
		t.Run(name+"/killed", func(t *testing.T) {
			keys, _, h, _, _ := asked(t)
			b, err := os.ReadFile(h.s.capFile(capturePendingFile))
			if err != nil || strings.Contains(string(b), "PRIVATE KEY") {
				t.Fatalf("%v: %q", err, b)
			}
			next := nextRun(t, h)
			next.s.goBackground(next.s.captureLoop)
			if !waitFor(func() bool {
				return len(filesIn(keys)) == had && !slices.Contains(filesIn(next.s.capDir()), capturePendingFile)
			}) {
				t.Fatalf("keys %v, files %v", filesIn(keys), filesIn(next.s.capDir()))
			}
			if st := next.s.CaptureStatus(); (st.CA == model.CATrusted) != regenerate {
				t.Fatalf("%+v", st)
			}
		})
		t.Run(name+"/killed, then agreed", func(t *testing.T) {
			keys, _, h, root, _ := asked(t)
			next := nextRun(t, h)
			must(t, TrustHooks.Install(context.Background(), root.Raw))
			next.s.goBackground(next.s.captureLoop)
			if !waitFor(func() bool {
				return len(filesIn(keys)) == 1 && !slices.Contains(filesIn(next.s.capDir()), capturePendingFile)
			}) {
				t.Fatalf("keys %v, files %v", filesIn(keys), filesIn(next.s.capDir()))
			}
			if now, _, _ := capState(next.s); now == nil || !now.Equal(root) || next.s.CaptureStatus().CA != model.CATrusted {
				t.Fatalf("%+v", next.s.CaptureStatus())
			}
			// It has its key.
			must(t, next.s.StartCore())
			chooseCapture(t, next)
			must(t, next.s.SetCapture(true))
		})
	}
}

// The hourly look, and the first, leave alone the root the user is asked
// about right now.
func TestPromptIsNotLeftOver(t *testing.T) {
	keys, _, h := rootHarness(t)
	install := TrustHooks.Install
	TrustHooks.Install = func(ctx context.Context, der []byte) error {
		h.s.settlePending()
		if n := len(filesIn(keys)); n != 2 {
			t.Errorf("%d keys during the prompt", n)
		}
		return install(ctx, der)
	}
	must(t, h.s.RunPermissionOp(perm.RegenerateCertificate))
	must(t, h.s.StartCore())
	must(t, h.s.SetCapture(true))
}

// Quitting leaves an agent that deletes a key a moment, and not more.
func TestDeletingKeyAsLanflowQuits(t *testing.T) {
	keys, _, h := rootHarness(t)
	pemb := h.s.currentRoot().pem
	h.s.rootCancel()
	if !h.s.deleteKeyOf(pemb) || len(filesIn(keys)) != 0 {
		t.Fatalf("keys %v", filesIn(keys))
	}
	CaptureAgentCommand = func() (*exec.Cmd, error) { return exec.Command("sleep", "60"), nil }
	begun := time.Now()
	if h.s.deleteKeyOf(pemb) || time.Since(begun) > agentDestroyGrace+5*time.Second {
		t.Fatalf("took %v", time.Since(begun))
	}
}

// Agents get the error, and nothing makes the system prompt. That a new root
// was wanted leaves the user nothing to do.
func TestRootForAgent(t *testing.T) {
	_, ft, h := rootHarness(t)
	prompts := ft.prompts()
	call := func(do func() error) *AuthError {
		t.Helper()
		need, ok := AuthNeeded(do())
		if !ok || need.Error() == "需要用户授权：缺少系统授权" {
			t.Fatalf("err = %+v", need)
		}
		h.s.SkippedForAgent(need)
		return need
	}
	call(h.s.RegenerateCA)
	if left := h.s.skippedSubjects(); len(left) != 0 {
		t.Fatalf("left for the user: %v", left)
	}
	call(h.s.RemoveCACert)
	if left := h.s.skippedSubjects(); !slices.Equal(left, []string{string(perm.RemoveCertificate)}) {
		t.Fatalf("left for the user: %v", left)
	}
	// It expires since: one thing to do, said once.
	unused(h)
	h.s.captureExpire()
	if left := h.s.skippedSubjects(); len(left) != 1 || ft.prompts() != prompts {
		t.Fatalf("left %v, %d prompts", left, ft.prompts()-prompts)
	}
	if _, still := h.s.standing(EvAuthNeeded); still {
		t.Fatal("said twice")
	}
	stands(t, h, EvCertExpired)
	must(t, h.s.RunPermissionOp(perm.RemoveCertificate))
	if need := call(h.s.InstallCACert); need.Permission != perm.Certificate || need.Op != "" {
		t.Fatalf("%+v", need)
	}
}

// Where only the user can have the system trust a root, they get the
// certificate, never the key, and nothing claims that the trust was removed.
func TestRootByHand(t *testing.T) {
	keys := testAgent(t)
	ft := &fakeTrust{installed: map[string]bool{}}
	t.Cleanup(ft.hooks())
	byHand := TrustHooks.Install // the user
	TrustHooks.Supported = false
	TrustHooks.Leftovers = func([]byte) []string { return nil }
	refuse := errors.New("not on this system")
	TrustHooks.Install = func(context.Context, []byte) error { t.Error("Install"); return refuse }
	TrustHooks.Remove = func(context.Context, []byte, *x509.Certificate) error { t.Error("Remove"); return refuse }
	h := newHarness(t, nil)
	s := h.s
	must(t, s.StartCore())
	chooseCapture(t, h)
	if err := s.InstallCACert(); err == nil || errors.Is(err, ErrAuthNeeded) {
		t.Fatalf("install: %v", err)
	}

	out := filepath.Join(t.TempDir(), "root.pem")
	must(t, s.ExportCACert(out)) // makes it
	data, err := os.ReadFile(out)
	must(t, err)
	block, rest := pem.Decode(data)
	root, _, _ := capState(s)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 || strings.Contains(string(data), "PRIVATE KEY") || !slices.Equal(block.Bytes, root.Raw) {
		t.Fatalf("exported %q", data)
	}
	must(t, s.ExportCACert(out))
	if again, _, _ := capState(s); !again.Equal(root) || len(filesIn(keys)) != 1 {
		t.Fatal("exporting it again made another one")
	}
	if err := s.SetCapture(true); err == nil {
		t.Fatal("on without trust")
	}
	must(t, byHand(context.Background(), root.Raw))
	must(t, s.SetCapture(true)) // seen without a restart
	// One that expires soon is exported as it is: what decrypts goes on.
	withCapture(h, func(c *captureState) {
		soon := *c.caCert
		soon.NotAfter = time.Now().Add(3 * 24 * time.Hour)
		c.caCert = &soon
	})
	key := filesIn(keys)
	must(t, s.ExportCACert(out))
	again, err := os.ReadFile(out)
	must(t, err)
	if st := s.CaptureStatus(); st.CA != model.CAExpiring || !st.Enabled || !slices.Equal(again, data) || !slices.Equal(filesIn(keys), key) {
		t.Fatalf("%+v, keys %v, before %v", st, filesIn(keys), key)
	}
	must(t, s.SetCapture(false))

	s.TakeNotices()
	unused(h)
	s.captureExpire()
	if n := stands(t, h, EvCertExpired); n.Subject != "" || len(filesIn(keys)) != 0 || s.CaptureStatus().CA != model.CARetired {
		t.Fatalf("%+v, %+v", n, s.CaptureStatus())
	}
	if st, ok := statusOf(h, perm.Certificate); ok {
		t.Fatalf("an operation this system has not: %+v", st)
	}
	// Without a key it is good for nothing, and what is said of it stays.
	if err := s.ExportCACert(out); err != errRootRetired || s.CaptureStatus().CA != model.CARetired || len(filesIn(keys)) != 0 {
		t.Fatalf("exported: %v, %+v", err, s.CaptureStatus())
	}
	if _, still := s.standing(EvCertExpired); !still {
		t.Fatal("nothing is said of the trust any more")
	}
	ft.forget(root)
	s.recheckPermissions()
	withdrawn(t, h, EvCertExpired)

	// 移除 can only delete the key, and says so.
	must(t, s.RegenerateCA())
	root, _, _ = capState(s)
	must(t, byHand(context.Background(), root.Raw))
	must(t, s.RemoveCACert())
	if s.CaptureStatus().CA != model.CARetired || len(filesIn(keys)) != 0 {
		t.Fatalf("%+v, keys %v", s.CaptureStatus(), filesIn(keys))
	}
}

// What the user does with the root and closes the system's prompt for. The
// keys are among the files that may not change.
var certificateCancelCases = func() map[string]cancelCase {
	var ft *fakeTrust
	setup := func(t *testing.T) {
		testAgent(t)
		ft = &fakeTrust{installed: map[string]bool{}}
		t.Cleanup(ft.hooks())
	}
	no := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	// with has a root, and decryption on when the core runs.
	with := func(more func(h *harness)) func(h *harness) {
		return func(h *harness) {
			// The first look at the status after the proxy went on has it write
			// this file, in the background: no click's doing.
			if h.s.Status().SystemProxy && !waitFor(func() bool { _, err := os.Stat(filepath.Join(h.dir, hintFile)); return err == nil }) {
				panic("no " + hintFile)
			}
			keys := filepath.Join(h.dir, "test-keys")
			no(os.Mkdir(keys, 0o700))
			CaptureAgentCommand = func() (*exec.Cmd, error) {
				cmd := exec.Command(os.Args[0], "-test.run=^$")
				cmd.Env = append(os.Environ(), "LANFLOW_TEST_CAPTURE_KEYS="+keys)
				return cmd, nil
			}
			set := h.s.Settings()
			set.CaptureEnabled = true
			no(h.s.SaveSettings(set))
			no(h.s.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"api.example.com"}, Acknowledged: true, AutoOffMin: -1}))
			if more != nil {
				no(installRootNow(h.s))
				more(h)
			}
			ft.say = trust.ErrCanceled
		}
	}
	decrypting := func(h *harness) {
		if h.s.Status().Core == model.CoreRunning {
			no(h.s.SetCapture(true))
		}
	}
	// asked does job, during which the page may not change either.
	asked := func(job func(s *Service) error) func(h *harness) error {
		return func(h *harness) error {
			before, prompts := h.s.CaptureStatus(), ft.prompts()
			err := job(h.s)
			if after := h.s.CaptureStatus(); !reflect.DeepEqual(before, after) {
				return errors.New("the state of the page changed")
			}
			if ft.prompts() != prompts+1 {
				return errors.New("the system did not ask once")
			}
			return err
		}
	}
	op := func(op PermissionOp) func(h *harness) error {
		return asked(func(s *Service) error { return s.RunPermissionOp(op) })
	}
	expired := func(h *harness) { unused(h); h.s.captureExpire() }
	return map[string]cancelCase{
		"install":              {setup, with(nil), asked(installRootNow)},
		"remove":               {setup, with(decrypting), op(perm.RemoveCertificate)},
		"regenerate":           {setup, with(decrypting), op(perm.RegenerateCertificate)},
		"remove when expired":  {setup, with(expired), op(perm.RemoveCertificate)},
		"install when expired": {setup, with(expired), asked(installRootNow)},
	}
}()
