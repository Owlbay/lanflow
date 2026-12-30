//go:build linux

package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type linuxInstallEnv struct {
	in      *linuxInstaller
	root    string
	self    string
	core    string
	dataDir string
	calls   []string
	labeled []string
	fail    map[string]error
}

func newLinuxInstallEnv(t *testing.T) *linuxInstallEnv {
	t.Helper()
	root := t.TempDir()
	e := &linuxInstallEnv{root: root, fail: map[string]error{}}
	e.self = filepath.Join(root, "tmp", "lanflow-helper")
	e.core = filepath.Join(root, "user", "mihomo")
	for _, f := range []struct {
		path, body string
		mode       os.FileMode
	}{
		{e.self, "helper v2", 0o700},
		{e.core, "core v2", 0o755},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
	}
	e.dataDir = filepath.Join(root, "user", "data")
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.in = &linuxInstaller{
		helperDir:  filepath.Join(root, "libexec"),
		helperBin:  filepath.Join(root, "libexec", "lanflow-helper"),
		coreBin:    filepath.Join(root, "libexec", "lanflow-mihomo"),
		configDir:  filepath.Join(root, "etc"),
		configPath: filepath.Join(root, "etc", "config.json"),
		stateDir:   filepath.Join(root, "var-lib"),
		unitPath:   filepath.Join(root, "systemd", ServiceName),
		logDir:     filepath.Join(root, "var-log"),
		logPath:    filepath.Join(root, "var-log", "helper.log"),
		euid:       func() int { return 0 },
		self:       func() (string, error) { return e.self, nil },
		systemctl: func(_ context.Context, args ...string) error {
			call := strings.Join(args, " ")
			e.calls = append(e.calls, call)
			return e.fail[call]
		},
		chown: func(string, int, int) error { return nil },
		labelExec: func(_ context.Context, p string) error {
			e.labeled = append(e.labeled, p)
			return nil
		},
		waitSocket: func(context.Context, time.Duration) error { return nil },
	}
	return e
}

func (e *linuxInstallEnv) options() InstallOptions {
	b, _ := os.ReadFile(e.core)
	sum := sha256.Sum256(b)
	return InstallOptions{
		CoreBin:    e.core,
		CoreSHA256: hex.EncodeToString(sum[:]),
		DataDir:    e.dataDir,
		UID:        strconv.Itoa(os.Getuid()),
		Version:    "0.2.0",
	}
}

func TestLinuxInstallFreshAndUnitContent(t *testing.T) {
	e := newLinuxInstallEnv(t)
	if err := e.in.install(context.Background(), e.options(), t.Logf); err != nil {
		t.Fatal(err)
	}
	wantCalls := "daemon-reload|enable --now " + ServiceName
	if got := strings.Join(e.calls, "|"); got != wantCalls {
		t.Fatalf("systemctl calls = %q, want %q", got, wantCalls)
	}
	unit, err := os.ReadFile(e.in.unitPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"After=network-online.target nftables.service iptables.service firewalld.service systemd-resolved.service",
		"ExecStart=" + e.in.helperBin + " run",
		"KillMode=mixed",
		"TimeoutStopSec=15s",
		"NoNewPrivileges=yes",
		"RestrictSUIDSGID=yes",
		"ProtectSystem=full",
		"ProtectControlGroups=yes",
		"ProtectKernelLogs=yes",
		"ProtectClock=yes",
		"SystemCallArchitectures=native",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(string(unit), want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
	if strings.Contains(string(unit), "ProtectKernelModules=yes") {
		t.Fatalf("unit must not block kernel module autoload for TUN/netfilter:\n%s", unit)
	}
	if len(e.labeled) != 2 {
		t.Fatalf("labelExec called %d times (%v), want 2 (helper + core)", len(e.labeled), e.labeled)
	}
	for _, p := range e.labeled {
		if filepath.Dir(p) != e.in.helperDir {
			t.Fatalf("labelExec called on non-libexec path %q", p)
		}
	}
	cfg, err := LoadConfig(e.in.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Core != e.in.coreBin || cfg.HelperVersion != "0.2.0" {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestLinuxInstallUpgradeRollsBackOnFailure(t *testing.T) {
	e := newLinuxInstallEnv(t)
	// Seed an existing v1 installation.
	for _, f := range []struct {
		path, body string
		mode       os.FileMode
	}{
		{e.in.helperBin, "helper v1", 0o755},
		{e.in.coreBin, "core v1", 0o755},
		{e.in.unitPath, "unit v1", 0o644},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
	}
	resolved, _ := filepath.EvalSymlinks(e.dataDir)
	sum := sha256.Sum256([]byte("core v1"))
	if err := SaveConfig(e.in.configPath, Config{
		Version:       ConfigVersion,
		Core:          e.in.coreBin,
		SHA256:        hex.EncodeToString(sum[:]),
		DataDir:       resolved,
		UID:           strconv.Itoa(os.Getuid()),
		HelperVersion: "0.1.0",
	}, 0o644); err != nil {
		t.Fatal(err)
	}

	e.in.waitSocket = func(context.Context, time.Duration) error {
		return errors.New("socket timeout")
	}
	if err := e.in.install(context.Background(), e.options(), t.Logf); err == nil {
		t.Fatal("expected install failure on socket timeout")
	}
	// Previous files must be restored cleanly.
	if b, _ := os.ReadFile(e.in.helperBin); string(b) != "helper v1" {
		t.Fatalf("helperBin not rolled back: %q", b)
	}
	if b, _ := os.ReadFile(e.in.unitPath); string(b) != "unit v1" {
		t.Fatalf("unitPath not rolled back: %q", b)
	}
}

func TestLinuxRegisterLabelsCoreOnly(t *testing.T) {
	e := newLinuxInstallEnv(t)
	if err := e.in.install(context.Background(), e.options(), t.Logf); err != nil {
		t.Fatal(err)
	}
	e.labeled = nil

	core2 := filepath.Join(e.root, "user", "mihomo-v3")
	if err := os.WriteFile(core2, []byte("core v3"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("core v3"))
	opts := e.options()
	opts.CoreBin = core2
	opts.CoreSHA256 = hex.EncodeToString(sum[:])
	if err := e.in.register(context.Background(), opts, "", t.Logf); err != nil {
		t.Fatal(err)
	}
	if len(e.labeled) != 1 || filepath.Dir(e.labeled[0]) != e.in.helperDir {
		t.Fatalf("register labelExec = %v, want 1 path in %s", e.labeled, e.in.helperDir)
	}
}

func TestLinuxFreshInstallFailureDisablesUnitAndIncludesDiag(t *testing.T) {
	e := newLinuxInstallEnv(t)
	e.in.waitSocket = func(context.Context, time.Duration) error {
		return errors.New("socket timeout")
	}
	e.in.systemctlShow = func(context.Context) string {
		return "ActiveState=failed ExecMainStatus=203"
	}
	err := e.in.install(context.Background(), e.options(), t.Logf)
	if err == nil {
		t.Fatal("expected install failure on socket timeout")
	}
	if !strings.Contains(err.Error(), "ExecMainStatus=203") {
		t.Fatalf("error missing systemd diag: %v", err)
	}
	wantCalls := "daemon-reload|enable --now " + ServiceName + "|stop " + ServiceName + "|disable " + ServiceName + "|daemon-reload"
	if got := strings.Join(e.calls, "|"); got != wantCalls {
		t.Fatalf("systemctl calls = %q, want %q", got, wantCalls)
	}
}

func TestLinuxInstallFailsFastOnLabelError(t *testing.T) {
	e := newLinuxInstallEnv(t)
	e.in.labelExec = func(context.Context, string) error {
		return errors.New("chcon failed")
	}
	if err := e.in.install(context.Background(), e.options(), t.Logf); err == nil || !strings.Contains(err.Error(), "SELinux") {
		t.Fatalf("err = %v, want SELinux label error", err)
	}
	if len(e.calls) != 0 {
		t.Fatalf("systemctl should not run after label failure: %v", e.calls)
	}
}

func TestSystemdQuoteExec(t *testing.T) {
	if got := systemdQuoteExec("/usr/local/libexec/lanflow-helper"); got != "/usr/local/libexec/lanflow-helper" {
		t.Fatalf("plain = %q", got)
	}
	if got := systemdQuoteExec(`/opt/my 100%/lanflow-helper`); got != `"/opt/my 100%%/lanflow-helper"` {
		t.Fatalf("quoted = %q", got)
	}
}
