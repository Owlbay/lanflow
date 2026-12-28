package app

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/capture/agent"
	"lanflow/internal/capture/ca"
	"lanflow/internal/capture/trust"
	"lanflow/internal/controller"
	"lanflow/internal/fsx"
	"lanflow/internal/model"
	"lanflow/internal/platform/helper"
	"lanflow/internal/platform/perm"
	"lanflow/internal/syncfile"
)

// The test binary doubles as the capture agent: with
// LANFLOW_TEST_CAPTURE_KEYS set it runs agent.Main with a file key store
// in that directory (never the Keychain).
func TestMain(m *testing.M) {
	if os.Getenv(leftoverSleepEnv) == "1" {
		// A process left behind (leftover_test.go): runs until its stdin
		// closes, or a minute at most.
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if dir := os.Getenv("LANFLOW_TEST_CAPTURE_KEYS"); dir != "" {
		os.Exit(agent.Main(os.Stdin, os.Stdout, ca.SecretKeys{S: fileSecrets(dir)}))
	}
	// These tests run the real service in temporary data directories. The
	// privileged helper of this machine serves the user's own Lanflow:
	// only the live suites (run in the VM) may reach it.
	live := false
	for _, kv := range os.Environ() {
		live = live || strings.HasPrefix(kv, "LANFLOW_LIVE_")
	}
	if !live {
		helper.Disable()
	}
	noTrust()
	fsx.SkipFlush()
	syncfile.CheapKeys()
	os.Exit(m.Run())
}

// What TestMain leaves out is never left out of Lanflow itself.
func TestShortcutsAreForTests(t *testing.T) {
	root := filepath.Join("..", "..")
	read := 0
	must(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n := d.Name(); d.IsDir() && p != root && (strings.HasPrefix(n, ".") || n == "build" || n == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		read++
		for _, call := range []string{"fsx.SkipFlush", "syncfile.CheapKeys"} {
			if bytes.Contains(src, []byte(call)) {
				t.Errorf("%s: %s", p, call)
			}
		}
		return nil
	}))
	if read == 0 {
		t.Fatal("no files read")
	}
}

type fileSecrets string

func (d fileSecrets) Get(k string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(string(d), hex.EncodeToString([]byte(k))))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ca.ErrNoKey
	}
	return b, err
}
func (d fileSecrets) Set(k string, v []byte) error {
	return os.WriteFile(filepath.Join(string(d), hex.EncodeToString([]byte(k))), v, 0o600)
}
func (d fileSecrets) Delete(k string) error {
	os.Remove(filepath.Join(string(d), hex.EncodeToString([]byte(k))))
	return nil
}

// fakeTrust is the system's trust store, with the user in front of it.
type fakeTrust struct {
	mu        sync.Mutex
	installed map[string]bool // trusted, by fingerprint
	store     map[string][]byte
	installs  int // the prompts
	removes   int
	// say is the user, or the system, about the next prompts: nil agrees.
	// ignored has the system say yes and change nothing.
	say     error
	ignored bool
	stays   error // why a certificate stays in the store when its trust goes
}

func (f *fakeTrust) prompts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.installs + f.removes
}

func (f *fakeTrust) answers(say error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.say = say
}

func (f *fakeTrust) trusts(cert *x509.Certificate) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.installed[ca.Fingerprint(cert.Raw)]
}

// forget is the user removing cert in the system.
func (f *fakeTrust) forget(cert *x509.Certificate) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.installed, ca.Fingerprint(cert.Raw))
	delete(f.store, trust.SHA1(cert.Raw))
}

func (f *fakeTrust) remove(der []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	fp := ca.Fingerprint(der)
	if f.installed[fp] {
		f.removes++
		if f.say != nil {
			return f.say
		}
		if f.ignored {
			return nil
		}
		delete(f.installed, fp)
	}
	if f.stays != nil {
		return &trust.CertificateLeftError{Err: f.stays}
	}
	delete(f.store, trust.SHA1(der))
	return nil
}

func (f *fakeTrust) hooks() func() {
	old := TrustHooks
	f.store = map[string][]byte{}
	TrustHooks.Supported = true
	TrustHooks.Install = func(_ context.Context, der []byte) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.installs++
		if f.say != nil {
			return f.say
		}
		f.store[trust.SHA1(der)] = der
		if !f.ignored {
			f.installed[ca.Fingerprint(der)] = true
			c, _ := x509.ParseCertificate(der)
			issuerFPs.Store(string(c.SubjectKeyId), ca.Fingerprint(der))
		}
		return nil
	}
	TrustHooks.Remove = func(_ context.Context, der []byte, _ *x509.Certificate) error { return f.remove(der) }
	TrustHooks.RemoveByHash = func(_ context.Context, h string) error {
		f.mu.Lock()
		der := f.store[h]
		f.mu.Unlock()
		return f.remove(der)
	}
	TrustHooks.Leftovers = func(keep []byte) []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		for h, der := range f.store {
			if !bytes.Equal(der, keep) {
				out = append(out, h)
			}
		}
		slices.Sort(out)
		return out
	}
	TrustHooks.Trusted = func(leaf *x509.Certificate) bool {
		if leaf == nil {
			return false
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.installed[leafIssuerFP(leaf)] // trusted when the leaf's issuer is
	}
	TrustHooks.StillTrusted = TrustHooks.Trusted
	return func() { TrustHooks = old }
}

// noTrust is the system of the tests that do not have a fakeTrust: one that
// has no root, and shows nothing. The real one is never asked.
func noTrust() {
	never := errors.New("a test asked the system about a root certificate")
	TrustHooks.Supported = true
	TrustHooks.Install = func(context.Context, []byte) error { return never }
	TrustHooks.Remove = func(context.Context, []byte, *x509.Certificate) error { return never }
	TrustHooks.RemoveByHash = func(context.Context, string) error { return never }
	TrustHooks.Trusted = func(*x509.Certificate) bool { return false }
	TrustHooks.StillTrusted = TrustHooks.Trusted
	TrustHooks.Leftovers = func([]byte) []string { return nil }
}

var issuerFPs sync.Map // subject key id → root fingerprint (filled by the fakes)

func leafIssuerFP(leaf *x509.Certificate) string {
	v, _ := issuerFPs.Load(string(leaf.AuthorityKeyId))
	s, _ := v.(string)
	return s
}

func TestCaptureLifecycle(t *testing.T) {
	keys := t.TempDir()
	oldCmd := CaptureAgentCommand
	CaptureAgentCommand = func() (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), "LANFLOW_TEST_CAPTURE_KEYS="+keys)
		return cmd, nil
	}
	defer func() { CaptureAgentCommand = oldCmd }()
	ft := &fakeTrust{installed: map[string]bool{}}
	defer ft.hooks()()

	h := newHarness(t, nil)
	s := h.s
	if err := s.StartCore(); err != nil {
		t.Fatal(err)
	}
	if st := s.CaptureStatus(); st.CA != model.CANone || st.Enabled {
		t.Fatalf("initial %+v", st)
	}
	if s.Settings().CaptureEnabled {
		t.Fatal("抓包 enabled by default")
	}
	if err := s.SetCapture(true); err == nil || !strings.Contains(err.Error(), "抓包未启用") {
		t.Fatalf("turned on although 抓包 is off: %v", err)
	}
	enableCapture(t, h)
	if err := s.SetCapture(true); err == nil {
		t.Fatal("turned on without acknowledgement")
	}
	if err := s.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"bad domain"}}); err == nil {
		t.Fatal("bad pattern saved")
	}
	if err := s.SaveCaptureSettings(model.CaptureSettings{Domains: []string{"api.example.com"}, Acknowledged: true, AutoOffMin: -1}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCapture(true); err == nil || !strings.Contains(err.Error(), "根证书") {
		t.Fatalf("turned on without a trusted root: %v", err)
	}

	// install: the agent makes the root, the window only gets the certificate
	s.capLoad()
	if err := installRootNow(s); err != nil {
		t.Fatal(err)
	}
	st := s.CaptureStatus()
	if st.CA != model.CATrusted || ft.installs != 1 {
		t.Fatalf("after install %+v installs=%d", st, ft.installs)
	}
	pemb, _ := os.ReadFile(filepath.Join(h.dir, "capture", "ca.pem"))
	if strings.Contains(string(pemb), "PRIVATE") {
		t.Fatal("private key in the window's files")
	}
	if ents, _ := os.ReadDir(keys); len(ents) != 1 {
		t.Fatalf("keys stored: %d", len(ents))
	}

	reloads := h.ctrl.reloads
	if err := s.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	st = s.CaptureStatus()
	if !st.Enabled || !st.AgentUp || st.Until.IsZero() || time.Until(st.Until) > 31*time.Minute {
		t.Fatalf("on: %+v", st)
	}
	if h.ctrl.reloads <= reloads {
		t.Fatal("no reload on turning on")
	}
	in := h.prof.inputs[len(h.prof.inputs)-1].Capture
	if in.AgentPort == 0 || in.UpPort == 0 || !strings.HasPrefix(in.Domain.Outbound, "LANFLOW-MITM-") || len(in.Domains) != 1 || len(in.Bypass) == 0 {
		t.Fatalf("compose input %+v", in)
	}

	// the agent dies: restarted on the same port
	s.capst.mu.Lock()
	r := s.capst.run
	s.capst.lastID = 7
	s.capst.mu.Unlock()
	r.cmd.Process.Kill()
	if !waitFor(func() bool {
		s.capst.mu.Lock()
		defer s.capst.mu.Unlock()
		return s.capst.run != nil && s.capst.run != r
	}) {
		t.Fatal("agent not restarted")
	}
	s.capst.mu.Lock()
	nr := s.capst.run
	s.capst.mu.Unlock()
	// 清空 up to 7, asked for before, must not reach the new agent's records.
	countsOn := func(when string, r *captureRun) {
		t.Helper()
		var resp agent.FlowsResp
		if err := r.call("GET", "/flows", nil, &resp); err != nil || resp.MinID != 8 {
			t.Fatalf("%s: the first record gets the ID %d (%v), want 8", when, resp.MinID, err)
		}
	}
	countsOn("restarted", nr)
	if nr.agentPort != r.agentPort || nr.outbound != r.outbound {
		t.Fatalf("restart changed the port or outbound: %d→%d", r.agentPort, nr.agentPort)
	}

	// turning off: reload, close the decrypted connections, stop the agent
	h.ctrl.mu.Lock()
	h.ctrl.conns = controller.Connections{Connections: []controller.Connection{
		{ID: "dec", Chains: []string{nr.outbound}}, {ID: "plain", Chains: []string{"DIRECT"}}}}
	h.ctrl.mu.Unlock()
	if err := s.SetCapture(false); err != nil {
		t.Fatal(err)
	}
	h.ctrl.mu.Lock()
	closed := slices.Clone(h.ctrl.closedIDs)
	h.ctrl.mu.Unlock()
	if !slices.Contains(closed, "dec") || slices.Contains(closed, "plain") {
		t.Fatalf("closed %v", closed)
	}
	select {
	case <-nr.done:
	case <-time.After(5 * time.Second):
		t.Fatal("agent still running")
	}
	if in := h.prof.inputs[len(h.prof.inputs)-1].Capture; in.AgentPort != 0 {
		t.Fatal("layer still composed after turning off")
	}
	if s.CaptureStatus().Settings.LastDisabled.IsZero() {
		t.Fatal("LastDisabled not recorded")
	}

	// turning 抓包 off in the settings turns decryption off
	if err := s.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	s.capst.mu.Lock()
	nr = s.capst.run
	s.capst.mu.Unlock()
	countsOn("turned off and on", nr)
	set0 := s.Settings()
	set0.CaptureEnabled = false
	if err := s.SaveSettings(set0); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return !s.CaptureStatus().Enabled }) {
		t.Fatal("decryption still on after 抓包 was turned off")
	}
	if err := s.SetCapture(true); err == nil {
		t.Fatal("turned on although 抓包 is off")
	}
	enableCapture(t, h)

	// auto off by time
	if err := s.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	s.capst.mu.Lock()
	s.capst.until = time.Now().Add(-time.Second)
	s.capst.mu.Unlock()
	s.captureTick()
	if s.CaptureStatus().Enabled {
		t.Fatal("not turned off after the deadline")
	}

	// the user removes the root: trust, key and certificate go
	if err := s.SetCapture(true); err != nil {
		t.Fatal(err)
	}
	if err := s.RunPermissionOp(perm.RemoveCertificate); err != nil {
		t.Fatal(err)
	}
	if st := s.CaptureStatus(); st.CA != model.CANone || st.Enabled || ft.removes != 1 {
		t.Fatalf("not removed: %+v", st)
	}
	if ents, _ := os.ReadDir(keys); len(ents) != 0 {
		t.Fatal("key left behind")
	}
	if _, err := os.Stat(filepath.Join(h.dir, "capture", "ca.pem")); err == nil {
		t.Fatal("certificate left behind")
	}
}

// enableCapture turns 抓包 on in the settings (it is off by default).
func enableCapture(t testingT, h *harness) {
	t.Helper()
	set := h.s.Settings()
	set.CaptureEnabled = true
	if err := h.s.SaveSettings(set); err != nil {
		t.Fatalf("enable capture: %v", err)
	}
}

// installRootNow is the user installing the root.
func installRootNow(s *Service) error {
	return s.RequestPermissions([]Permission{perm.Certificate})
}

func TestCaptureAppFor(t *testing.T) {
	a := CaptureAppFor("/Applications/Slack.app/Contents/Frameworks/Slack Helper.app/Contents/MacOS/Slack Helper", "Slack Helper")
	if a.Match != "/Applications/Slack.app/*" || a.Name != "Slack" || a.Kind != "path" {
		t.Fatalf("%+v", a)
	}
	if a := CaptureAppFor("/usr/bin/curl", "curl"); a.Match != "/usr/bin/curl" {
		t.Fatalf("%+v", a)
	}
	if a := CaptureAppFor("", "curl"); a.Kind != "name" || CaptureAppRule(a) != "PROCESS-NAME,curl" {
		t.Fatalf("%+v", a)
	}
}

func TestCaptureDiagRedaction(t *testing.T) {
	y := []byte("rule-providers:\n  lanflow-mitm-sel:\n    type: inline\n    behavior: classical\n    payload:\n      - DOMAIN,secret-bank.example\n      - DOMAIN,b.example\nlisteners:\n  - name: lanflow-mitm-up\n    users:\n      - username: lanflow\n        password: abcdef\n")
	out := string(redactConfig(y))
	if strings.Contains(out, "secret-bank") || strings.Contains(out, "abcdef") || !strings.Contains(out, "(2 项，已隐藏)") {
		t.Fatal(out)
	}
	log := []byte("a\n[TCP] 127.0.0.1:1 --> bank.example:443 match AND using LANFLOW-MITM-1234\nb\n")
	if got := string(dropCaptureLines(log)); got != "a\nb\n" {
		t.Fatalf("%q", got)
	}
}

// An agent that has not answered yet (waiting on a keychain prompt) is
// ended when Lanflow quits, instead of holding up Shutdown for a minute.
func TestAgentStartEndsOnShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	oldCmd := CaptureAgentCommand
	CaptureAgentCommand = func() (*exec.Cmd, error) { return exec.Command("sleep", "60"), nil }
	defer func() { CaptureAgentCommand = oldCmd }()

	h := newHarness(t, nil)
	done := make(chan error, 1)
	go func() {
		_, _, err := h.s.agentStart(agent.Start{Op: "serve"})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	shut := make(chan struct{})
	go func() { h.s.Shutdown(); close(shut) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("agentStart succeeded without an agent")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("agentStart still waits after Shutdown")
	}
	select {
	case <-shut:
	case <-time.After(15 * time.Second):
		t.Fatal("Shutdown did not finish")
	}
}

// Roots of earlier installations are found without asking the user, and
// removed when they say so; where they stop, the rest stays.
func TestCaptureLeftoverRootsAndRemove(t *testing.T) {
	ft := &fakeTrust{installed: map[string]bool{}}
	defer ft.hooks()()
	for _, name := range []string{"one", "two"} {
		r, _, err := ca.Generate(&ca.MemKeys{}, name, time.Now())
		must(t, err)
		must(t, TrustHooks.Install(context.Background(), r.Cert.Raw))
	}
	scans, leftovers, byHash := 0, TrustHooks.Leftovers, TrustHooks.RemoveByHash
	TrustHooks.Leftovers = func(keep []byte) []string { scans++; return leftovers(keep) }

	s := newHarness(t, nil).s
	if got := s.CaptureLeftoverRoots(); len(got) != 2 {
		t.Fatalf("CaptureLeftoverRoots = %v", got)
	}
	was := scans
	if st := s.CaptureStatus(); len(st.LeftoverRoots) != 2 || scans != was {
		t.Fatalf("CaptureStatus.LeftoverRoots = %v, the store was read %d times", st.LeftoverRoots, scans-was)
	}
	before := ft.prompts()
	need, ok := AuthNeeded(s.RemoveCaptureLeftoverRoots())
	if !ok || need.Op != perm.CleanCertificates || ft.prompts() != before {
		t.Fatalf("the call alone: %+v, %d prompts", need, ft.prompts()-before)
	}

	n := 0
	TrustHooks.RemoveByHash = func(ctx context.Context, h string) error {
		if n++; n == 2 {
			return trust.ErrCanceled
		}
		return byHash(ctx, h)
	}
	if err := s.RunPermissionOp(need.Op); err != ErrAuthCanceled || len(s.CaptureStatus().LeftoverRoots) != 1 {
		t.Fatalf("stopped at the second: %v, %v left", err, s.CaptureStatus().LeftoverRoots)
	}
	TrustHooks.RemoveByHash = func(context.Context, string) error { return &trust.StillTrustedError{Err: errors.New("denied")} }
	if err := s.RunPermissionOp(need.Op); err == nil || !strings.Contains(err.Error(), "清理旧根证书失败") || len(s.CaptureStatus().LeftoverRoots) != 1 {
		t.Fatalf("refused by the system: %v", err)
	}
	TrustHooks.RemoveByHash = byHash
	must(t, s.RunPermissionOp(need.Op))
	if left := s.CaptureStatus().LeftoverRoots; len(left) != 0 {
		t.Fatalf("still there: %v", left)
	}
	must(t, s.RemoveCaptureLeftoverRoots()) // nothing to ask about
}

func TestCaptureTickNoSpuriousTopicCapture(t *testing.T) {
	h := newHarness(t, nil)
	s := h.s
	t.Cleanup(s.Shutdown)

	var mu sync.Mutex
	seen := map[Topic]int{}
	off := s.OnChange(func(tp Topic) {
		mu.Lock()
		seen[tp]++
		mu.Unlock()
	})
	defer off()

	nowSec := time.Now().Unix()
	s.capst.mu.Lock()
	s.capst.enabled = true
	s.capst.until = time.Now().Add(10 * time.Minute)
	s.capst.lastCountdownSec = nowSec - 1
	s.capst.mu.Unlock()

	// Core stopped, foreground: emits TopicMetrics once for the current second, never TopicCapture.
	s.captureTick()
	if time.Now().Unix() == nowSec {
		s.captureTick()
	}
	time.Sleep(coalesceWindow + 30*time.Millisecond)
	mu.Lock()
	capCount, metCount := seen[TopicCapture], seen[TopicMetrics]
	clear(seen)
	mu.Unlock()
	if capCount != 0 || metCount != 1 {
		t.Fatalf("stopped foreground ticks: capture=%d metrics=%d, want 0/1", capCount, metCount)
	}

	// Background: emits nothing.
	s.SetBackground(true)
	s.capst.mu.Lock()
	s.capst.lastCountdownSec = 0
	s.capst.mu.Unlock()
	s.captureTick()
	time.Sleep(coalesceWindow + 30*time.Millisecond)
	mu.Lock()
	capCount, metCount = seen[TopicCapture], seen[TopicMetrics]
	clear(seen)
	mu.Unlock()
	if capCount != 0 || metCount != 0 {
		t.Fatalf("background tick: capture=%d metrics=%d, want 0/0", capCount, metCount)
	}

	// Core running, foreground: TopicTraffic already ticks every second, so captureTick emits nothing.
	s.SetBackground(false)
	s.mu.Lock()
	s.state.st.Core = model.CoreRunning
	s.mu.Unlock()
	s.capst.mu.Lock()
	s.capst.lastCountdownSec = 0
	s.capst.mu.Unlock()
	s.captureTick()
	time.Sleep(coalesceWindow + 30*time.Millisecond)
	mu.Lock()
	capCount, metCount = seen[TopicCapture], seen[TopicMetrics]
	mu.Unlock()
	if capCount != 0 || metCount != 0 {
		t.Fatalf("running foreground tick: capture=%d metrics=%d, want 0/0", capCount, metCount)
	}
}
