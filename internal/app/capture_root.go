package app

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/capture/agent"
	"lanflow/internal/capture/ca"
	"lanflow/internal/capture/trust"
	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// The root of HTTPS decryption: the system's trust in it, which only a click
// of the user changes (specs/permission-on-use/spec.md §2.1, §3.4), and its
// key, which the service deletes by itself once the root is not used.
//
// Installing it is the permission perm.Certificate; removing and replacing it
// are operations of it. So the API methods return an AuthError, and the
// window has the coordinator run them. Where the system takes no root from a
// program (TrustHooks.Supported) nothing prompts, and the methods do what is
// Lanflow's to do.
//
// opMu is never held while the system asks the user.

// rootCert is a root and a leaf it signed, nil when that is lost.
type rootCert struct {
	pem        []byte
	cert, leaf *x509.Certificate
}

func (r *rootCert) is(cert *x509.Certificate) bool { return cert != nil && cert.Equal(r.cert) }

// trustStands reports whether the system still trusts r, as far as that is
// known: without a leaf to try, one that is in the store counts as trusted.
func (r *rootCert) trustStands() bool {
	if r.leaf != nil {
		return TrustHooks.StillTrusted(r.leaf)
	}
	return slices.ContainsFunc(TrustHooks.Leftovers(nil), func(h string) bool { return strings.EqualFold(h, trust.SHA1(r.cert.Raw)) })
}

// rootTaken is a root the system trusts no more, by the user's leave.
type rootTaken struct {
	*rootCert
	left error // why the certificate is still in the store, nil when it is not
}

// initCertificate adds what the root needs of the system to the permissions.
func (s *Service) initCertificate() {
	if !TrustHooks.Supported {
		return
	}
	if s.d.perms[perm.Certificate] == nil {
		s.d.perms[perm.Certificate] = certificateItem{s}
	}
	for op, do := range map[PermissionOp]permOp{
		perm.RemoveCertificate:     {needed: s.rootToRemove, run: s.removeRootTrust, after: s.rootRemoved},
		perm.RegenerateCertificate: {needed: func(context.Context) bool { return true }, run: s.replaceRoot, after: s.rootReplaced},
		perm.CleanCertificates:     {needed: s.oldRootsLeft, run: s.removeOldRoots, after: s.oldRootsRemoved},
	} {
		if _, ok := s.d.permOps[op]; !ok {
			s.d.permOps[op] = do
		}
	}
}

// certificateItem is the trust in the root there is now.
type certificateItem struct{ s *Service }

func (i certificateItem) Query(context.Context) perm.State {
	i.s.capLoad()
	i.s.capRecheckTrust()
	c := &i.s.capst
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.caCert != nil && c.trusted {
		return perm.Allowed
	}
	return perm.NotAsked
}

func (i certificateItem) Request(ctx context.Context) (perm.State, error) {
	if err := i.s.installRoot(ctx); err != nil {
		return "", err
	}
	return perm.Allowed, nil
}

func (certificateItem) OpenSettings(context.Context) error {
	return i18n.Error("系统设置里没有这一项")
}

// ---- API ----

// InstallCACert implements API.InstallCACert.
func (s *Service) InstallCACert() error {
	if !TrustHooks.Supported {
		return i18n.Error("Lanflow 不能在这个系统上安装根证书。请在「抓包」页导出证书，再让系统信任它。")
	}
	return s.needPermission(perm.Certificate)
}

// RegenerateCA implements API.RegenerateCA.
func (s *Service) RegenerateCA() (err error) {
	if TrustHooks.Supported {
		return s.needOp(perm.RegenerateCertificate)
	}
	defer func() { s.logOp("capture regenerate root", err) }()
	s.capLoad()
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	root, _, err := s.agentRoot("ca-regenerate", nil)
	if err != nil {
		return err
	}
	_ = s.captureOffLocked(false) // nothing trusts the new one yet
	s.takeRootLocked(root)
	s.em.emit(TopicCapture)
	return nil
}

// RemoveCACert implements API.RemoveCACert.
func (s *Service) RemoveCACert() (err error) {
	if TrustHooks.Supported {
		return s.needOp(perm.RemoveCertificate)
	}
	defer func() { s.logOp("capture remove root", err) }()
	s.capLoad()
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	root := s.currentRoot()
	if root == nil {
		return nil
	}
	_ = s.captureOffLocked(true)
	return s.deleteKeyLocked(root, root.trustStands())
}

// RemoveCaptureLeftoverRoots implements API.RemoveCaptureLeftoverRoots.
func (s *Service) RemoveCaptureLeftoverRoots() error { return s.needOp(perm.CleanCertificates) }

// ---- installing and replacing ----

var errRootRetired = i18n.Error("根证书的私钥已删除，请先在「抓包」页重新生成根证书。")

var errRootNotTrusted = i18n.Error("已请求安装根证书，但系统仍不信任它（可能被取消，或被设备管理策略禁止）。")

// installRoot has the user trust the root, which is made when there is none
// that can be used. Unless they do, nothing is changed.
func (s *Service) installRoot(ctx context.Context) (err error) {
	defer func() { s.logPrompt("capture install root", err) }()
	s.capLoad()
	c := &s.capst
	var had []byte
	c.opMu.Lock()
	s.settlePendingLocked()
	c.installing.Store(true)
	defer c.installing.Store(false)
	if r := s.currentRoot(); r != nil {
		had = r.pem
	}
	root, created, err := s.agentRoot("ca-ensure", had)
	if err == nil && created {
		err = s.setPending(root)
	}
	c.opMu.Unlock()
	if err != nil {
		return err
	}
	if created || !TrustHooks.Trusted(root.leaf) {
		err = s.trustRoot(ctx, root)
	}
	if err != nil && err != errRootNotTrusted {
		if created {
			s.dropPending(root)
		}
		return err
	}
	c.opMu.Lock()
	old := s.takeRootLocked(root)
	c.opMu.Unlock()
	if old != nil && !old.trustStands() { // nobody is asked: only the certificate goes
		_ = TrustHooks.Remove(ctx, old.cert.Raw, old.leaf)
	}
	s.capRefreshLeftovers()
	s.em.emit(TopicCapture)
	return err
}

// setPending writes down that the user is asked to trust root, which is new.
// The caller holds opMu.
func (s *Service) setPending(root *rootCert) error {
	err := os.MkdirAll(s.capDir(), 0o700)
	if err == nil {
		err = fsx.WriteFile(s.capFile(capturePendingFile), append(ca.EncodePEM(root.cert.Raw), ca.EncodePEM(root.leaf.Raw)...), 0o600)
	}
	if err != nil {
		s.deleteKeyOf(root.pem)
	}
	return err
}

// dropPending deletes the key of root, which the user did not trust. Quitting
// waits for it (agentDestroyGrace); if it does not go, the next start tries
// again.
func (s *Service) dropPending(root *rootCert) {
	if s.enterBackground() {
		defer s.wg.Done()
	}
	if s.deleteKeyOf(root.pem) {
		os.Remove(s.capFile(capturePendingFile))
	}
}

// settlePending sees to the root the user was asked to trust as the last run
// ended: they may have answered since.
func (s *Service) settlePending() {
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	s.settlePendingLocked()
}

func (s *Service) settlePendingLocked() {
	if s.capst.installing.Load() {
		return // of this run
	}
	b, err := os.ReadFile(s.capFile(capturePendingFile))
	if err != nil {
		return
	}
	var root *rootCert
	if first, rest := pem.Decode(b); first != nil {
		if cert, err := x509.ParseCertificate(first.Bytes); err == nil {
			root = &rootCert{pem: ca.EncodePEM(cert.Raw), cert: cert}
			root.leaf, _ = ca.ParsePEM(rest)
		}
	}
	if root != nil {
		switch now := s.currentRoot(); {
		case now != nil && now.is(root.cert): // it was in use already
		case TrustHooks.Trusted(root.leaf):
			s.takeRootLocked(root)
			s.em.emit(TopicCapture)
		case !s.deleteKeyOf(root.pem):
			return
		}
	}
	os.Remove(s.capFile(capturePendingFile))
}

// trustRoot has the user trust root. What counts is whether the system does.
func (s *Service) trustRoot(ctx context.Context, root *rootCert) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err := TrustHooks.Install(ctx, root.cert.Raw)
	switch {
	case TrustHooks.Trusted(root.leaf):
		return nil
	case errors.Is(err, trust.ErrCanceled):
		return ErrAuthCanceled
	case err != nil && ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return fmt.Errorf(i18n.T("安装根证书失败：%v"), err)
	}
	return errRootNotTrusted
}

// replaceRoot is perm.RegenerateCertificate: the user trusts a new root, then
// it takes the place of the old one, and decryption goes on with it. Then they
// are asked to take the trust in the old one back; if they do not, it is one
// of the leftovers, which the page shows.
func (s *Service) replaceRoot(ctx context.Context) (err error) {
	defer func() { s.logPrompt("capture regenerate root", err) }()
	s.capLoad()
	c := &s.capst
	c.opMu.Lock()
	s.settlePendingLocked()
	c.installing.Store(true)
	defer c.installing.Store(false)
	root, _, err := s.agentRoot("ca-regenerate", nil)
	if err == nil {
		err = s.setPending(root)
	}
	c.opMu.Unlock()
	if err != nil {
		return err
	}
	if err := s.trustRoot(ctx, root); err != nil {
		s.dropPending(root)
		s.capRefreshLeftovers() // the system may have it without trusting it
		return err
	}

	c.opMu.Lock()
	c.mu.Lock()
	was := c.enabled
	c.mu.Unlock()
	if was {
		_ = s.captureOffLocked(false)
	}
	old := s.takeRootLocked(root)
	var resumed error
	if was {
		resumed = s.captureOnLocked()
	}
	c.mu.Lock()
	c.resumeErr = resumed
	c.mu.Unlock()
	c.opMu.Unlock()
	s.em.emit(TopicCapture)

	if old != nil && ctx.Err() == nil {
		if err := TrustHooks.Remove(ctx, old.cert.Raw, old.leaf); err != nil {
			s.alog.Warnf("the replaced capture root is still in the system: %v", err)
		}
	}
	return nil
}

func (s *Service) rootReplaced(context.Context) error {
	c := &s.capst
	c.mu.Lock()
	err := c.resumeErr
	c.resumeErr = nil
	c.mu.Unlock()
	s.capRefreshLeftovers()
	s.em.emit(TopicCapture)
	return err
}

// takeRootLocked makes root the one in use. It returns the one it replaces,
// nil for none, whose key is deleted. The seven days without use begin anew.
// The caller holds opMu.
func (s *Service) takeRootLocked(root *rootCert) (old *rootCert) {
	c := &s.capst
	old = s.currentRoot()
	same := old != nil && old.is(root.cert)
	c.mu.Lock()
	if old == nil {
		old = c.retired
	}
	retired := c.retired != nil
	c.retired = nil
	c.mu.Unlock()
	s.setRoot(root)
	os.Remove(s.capFile(capturePendingFile))
	s.captureUsed()
	if same {
		return nil
	}
	if retired {
		s.dropRetiredFiles()
	} else if old != nil {
		s.deleteKeyOf(old.pem)
	}
	s.rootTrustGone() // what was said of the old one
	return old
}

// dropReplaced deletes the key of pemb, a root the agent has replaced because
// it could not use it. The system is not asked to forget it, for this may be
// in the background: it shows with the leftovers.
func (s *Service) dropReplaced(pemb []byte) {
	if len(pemb) == 0 {
		return
	}
	s.deleteKeyOf(pemb)
	s.capRefreshLeftovers()
}

// ensureRootByHand makes the root when there is none, for the user to install.
// One there is stays, however soon it expires: only 重新生成 replaces it.
func (s *Service) ensureRootByHand() error {
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	has := c.caCert != nil || c.retired != nil
	c.mu.Unlock()
	if has {
		return nil
	}
	root, _, err := s.agentRoot("ca-regenerate", nil)
	if err != nil {
		return err
	}
	s.takeRootLocked(root)
	s.em.emit(TopicCapture)
	return nil
}

// ---- removing ----

// rootToRemove is needed of perm.RemoveCertificate.
func (s *Service) rootToRemove(context.Context) bool {
	s.capLoad()
	c := &s.capst
	c.mu.Lock()
	has, retired := c.caCert != nil, c.retired
	c.mu.Unlock()
	if retired == nil {
		return has
	}
	if retired.trustStands() {
		return true
	}
	s.goBackground(s.recheckRetired) // opMu may be taken for long
	return false
}

var errStillTrusted = i18n.Error("没有移除，系统仍信任这张根证书。")

// removeRootTrust is perm.RemoveCertificate up to where the system trusts the
// root no more, which is looked at whatever the system answered.
func (s *Service) removeRootTrust(ctx context.Context) (err error) {
	defer func() { s.logPrompt("capture remove root", err) }()
	c := &s.capst
	root := s.currentRoot()
	if root == nil {
		c.mu.Lock()
		root = c.retired
		c.mu.Unlock()
	}
	if root == nil {
		return nil
	}
	err = TrustHooks.Remove(ctx, root.cert.Raw, root.leaf)
	taken := &rootTaken{rootCert: root}
	var left *trust.CertificateLeftError
	var still *trust.StillTrustedError
	switch {
	case errors.As(err, &left):
		taken.left = left.Err
	case errors.Is(err, trust.ErrCanceled):
		return ErrAuthCanceled
	case err != nil && ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &still) && still.Err == nil:
		return errStillTrusted
	case err != nil:
		return fmt.Errorf(i18n.T("没有移除，系统仍信任这张根证书：%v"), err)
	}
	if root.leaf != nil && TrustHooks.StillTrusted(root.leaf) {
		return errStillTrusted
	}
	c.mu.Lock()
	c.removed = taken
	c.mu.Unlock()
	return nil
}

// rootRemoved is what follows: decryption goes off, and the key and the
// certificate go. What could not go is its error.
func (s *Service) rootRemoved(context.Context) error {
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	taken := c.removed
	c.removed = nil
	retired := taken != nil && c.retired != nil && c.retired.is(taken.cert)
	c.mu.Unlock()
	if taken == nil {
		return nil
	}
	var err error
	switch root := s.currentRoot(); {
	case retired:
		s.forgetRetired()
	case root != nil && root.is(taken.cert):
		_ = s.captureOffLocked(true)
		s.capRecheckTrust()
		if err = s.deleteKeyLocked(root, false); err != nil {
			err = fmt.Errorf(i18n.T("系统已不再信任根证书，但私钥没有删除：%v"), err)
		}
	}
	s.rootTrustGone()
	s.capRefreshLeftovers()
	s.em.emit(TopicCapture)
	if err == nil && taken.left != nil {
		err = fmt.Errorf(i18n.T("系统已不再信任根证书，但证书还留在钥匙串里：%v"), taken.left)
	}
	return err
}

// rootTrustGone withdraws what was said of trust that stayed behind.
func (s *Service) rootTrustGone() {
	s.settleSkipped(string(perm.RemoveCertificate))
	s.Settle(UntilTrustRemoved)
	s.followSettled(askKey{perm.Certificate, perm.RemoveCertificate})
}

func (s *Service) oldRootsLeft(context.Context) bool { return len(s.CaptureStatus().LeftoverRoots) > 0 }

// removeOldRoots is perm.CleanCertificates: the system may ask about each. It
// stops where the user says no; those before are gone.
func (s *Service) removeOldRoots(ctx context.Context) (err error) {
	defer func() { s.logPrompt("capture remove leftover roots", err) }()
	defer s.capRefreshLeftovers()
	var failed error
	for _, h := range s.capRefreshLeftovers() {
		err := TrustHooks.RemoveByHash(ctx, h)
		switch {
		case err == nil:
		case errors.Is(err, trust.ErrCanceled):
			return ErrAuthCanceled
		case ctx.Err() != nil:
			return ctx.Err()
		case failed == nil:
			failed = err
		}
	}
	if failed != nil {
		return fmt.Errorf(i18n.T("清理旧根证书失败：%v"), failed)
	}
	return nil
}

func (s *Service) oldRootsRemoved(context.Context) error {
	s.followSettled(askKey{perm.Certificate, perm.RemoveCertificate}) // a certificate that stayed is one of them
	return nil
}

// ---- not used ----

// captureExpire deletes the key of a root that has expired, or that has not
// been used for seven days, which one that decrypts is (docs/capture.md §6): without the key nobody can
// make use of the trust in it. That stays, for the system would ask the user
// about it, and they are told: they remove it when they like.
func (s *Service) captureExpire() {
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	now := s.d.now()
	root := s.currentRoot()
	c.mu.Lock()
	on := c.enabled
	unused := !c.set.LastDisabled.IsZero() && now.Sub(c.set.LastDisabled) > captureRemoveAfter
	skip := root == nil || on || c.installing.Load() || now.Before(c.removeNext)
	c.mu.Unlock()
	if on {
		s.captureUsed()
	}
	if skip || !unused && !now.After(root.cert.NotAfter) {
		return
	}
	trusted := root.trustStands()
	err := s.deleteKeyLocked(root, trusted)
	s.logOp("capture delete the key of an unused root", err)
	c.mu.Lock()
	c.removeFails, c.removeNext = captureRemoveBackoff(c.removeFails, err, now)
	c.mu.Unlock()
	if err != nil || !trusted || onPhone() {
		return
	}
	title := i18n.T("抓包根证书 7 天没用，私钥已删除。")
	if now.After(root.cert.NotAfter) {
		title = i18n.T("抓包根证书已过期，私钥已删除。")
	}
	n := NewNotice(EvCertExpired, title, i18n.T("系统里还留着对它的信任。"))
	if TrustHooks.Supported {
		// One thing to do, in the list of the permissions too (skippedSubjects).
		s.SettleAbout(UntilAuthorized, string(perm.RemoveCertificate))
		n = n.About(string(perm.RemoveCertificate))
	}
	s.Raise(n)
	s.em.emit(TopicPerms)
}

// deleteKeyLocked deletes the key of root, the one in use. When the system
// trusts it the certificate is kept, to have it removed by. When the key could
// not be deleted everything is as before. The caller holds opMu.
func (s *Service) deleteKeyLocked(root *rootCert, trusted bool) error {
	if err := s.destroyKey(root.pem); err != nil {
		return err
	}
	if trusted {
		var err error
		// The file that says the root is in use goes last, and in one step.
		if root.leaf != nil {
			err = fsx.WriteFile(s.capFile(captureRetiredLeafFile), root.leaf.Raw, 0o600)
		}
		if rerr := os.Rename(s.capFile(captureCAFile), s.capFile(captureRetiredFile)); err == nil {
			err = rerr
		}
		if err != nil { // the key is gone all the same, and the next start tries again
			s.alog.Warnf("capture root without a key: %v", err)
		}
	} else {
		os.Remove(s.capFile(captureCAFile))
	}
	os.Remove(s.capFile(captureLeafFile))
	c := &s.capst
	c.mu.Lock()
	c.caPEM, c.caCert, c.trustLeaf, c.trusted = nil, nil, nil, false
	if trusted {
		c.retired = root
	}
	c.mu.Unlock()
	s.capRefreshLeftovers()
	s.em.emit(TopicCapture)
	return nil
}

// recheckLeftovers looks whether the user has seen to the certificates of
// before in the system.
func (s *Service) recheckLeftovers() {
	c := &s.capst
	c.mu.Lock()
	some := len(c.leftovers) > 0
	c.mu.Unlock()
	a := &s.perms
	a.mu.Lock()
	some = some || a.problems[askKey{perm.Certificate, perm.RemoveCertificate}] != nil
	a.mu.Unlock()
	if some {
		s.capRefreshLeftovers()
	}
}

// recheckRetired forgets a root without a key once the system trusts it no
// more: the user may have seen to that in the system.
func (s *Service) recheckRetired() {
	c := &s.capst
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	r := c.retired
	c.mu.Unlock()
	if r == nil || r.trustStands() {
		return
	}
	s.forgetRetired()
	s.rootTrustGone()
	s.capRefreshLeftovers()
	s.em.emit(TopicCapture)
}

func (s *Service) forgetRetired() {
	s.dropRetiredFiles()
	c := &s.capst
	c.mu.Lock()
	c.retired = nil
	c.mu.Unlock()
}

func (s *Service) dropRetiredFiles() {
	for _, f := range []string{captureRetiredFile, captureRetiredLeafFile} {
		os.Remove(s.capFile(f))
	}
}

func (s *Service) readRetired() *rootCert {
	b, err := os.ReadFile(s.capFile(captureRetiredFile))
	if err != nil {
		return nil
	}
	cert, err := ca.ParsePEM(b)
	if err != nil {
		return nil
	}
	r := &rootCert{pem: b, cert: cert}
	if b, err := os.ReadFile(s.capFile(captureRetiredLeafFile)); err == nil {
		if leaf, err := x509.ParseCertificate(b); err == nil && leaf.CheckSignatureFrom(cert) == nil {
			r.leaf = leaf
		}
	}
	return r
}

// ---- the agent ----

func (s *Service) capFile(name string) string { return filepath.Join(s.capDir(), name) }

// currentRoot is the root in use, nil for none.
func (s *Service) currentRoot() *rootCert {
	c := &s.capst
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.caCert == nil {
		return nil
	}
	return &rootCert{pem: c.caPEM, cert: c.caCert, leaf: c.trustLeaf}
}

// agentRoot has the agent make a root, or with ca-ensure open that of had.
// Nothing uses it yet. The caller holds opMu.
func (s *Service) agentRoot(op string, had []byte) (root *rootCert, created bool, err error) {
	host, _ := os.Hostname()
	_, ready, err := s.agentStart(agent.Start{Op: op, CAPEM: string(had), Host: host})
	if err != nil {
		return nil, false, err
	}
	cert, err := ca.ParsePEM([]byte(ready.CAPEM))
	if err != nil {
		return nil, false, err
	}
	leaf, err := agent.ParseTrustLeaf(ready.TrustLeaf)
	if err != nil {
		if ready.Created {
			s.deleteKeyOf([]byte(ready.CAPEM))
		}
		return nil, false, err
	}
	return &rootCert{pem: []byte(ready.CAPEM), cert: cert, leaf: leaf}, ready.Created, nil
}

func (s *Service) destroyKey(pemb []byte) error {
	_, _, err := s.agentStart(agent.Start{Op: "ca-destroy", CAPEM: string(pemb)})
	return err
}

// deleteKeyOf is destroyKey for a root that is in use no more, or never was.
// It reports whether the key is gone.
func (s *Service) deleteKeyOf(pemb []byte) bool {
	err := s.destroyKey(pemb)
	if err != nil {
		s.alog.Errorf("the key of a capture root that is not used is still there: %v", err)
	}
	return err == nil
}

// logPrompt is logOp for what the user was asked about.
func (s *Service) logPrompt(what string, err error) {
	if errors.Is(err, ErrAuthCanceled) || errors.Is(err, context.Canceled) {
		s.alog.Infof("%s: canceled", what)
		return
	}
	s.logOp(what, err)
}
