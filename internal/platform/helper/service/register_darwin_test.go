package service

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/platform/helper/protocol"
)

// The core that runs is untouched by a registration, the ping tells of both,
// and each starts from its own copy.
func TestSupervisorWithTwoCores(t *testing.T) {
	s, f, fs := newTestSupervisor(t)
	ctx := context.Background()
	reg := registry{configPath: filepath.Join(filepath.Dir(f.core), "config.json"), coreBin: f.core}
	cfg := f.policy.Config
	cfg.HelperVersion = "0.2.0"
	if err := SaveConfig(reg.configPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Policy.Config.HelperVersion = "0.2.0"
	s.Policy.Reload = func() (Config, error) { return LoadConfig(reg.configPath) }
	ping := func() protocol.Response { return NewHandler(s, "0.2.0")(ctx, protocol.Request{Op: protocol.OpPing}) }

	if r := ping(); !slices.Equal(r.Cores, []string{f.core}) || r.CorePath != f.core || r.RunningCore != "" || r.DataDir != cfg.DataDir {
		t.Fatalf("ping = %+v", r)
	}
	if err := s.StartCore(ctx, f.spec); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(t.TempDir(), "mihomo")
	writeFile(t, next, "core 2", 0o755)
	spec := f.spec
	spec.Bin = next
	if err := s.StartCore(ctx, spec); err == nil {
		t.Fatal("a second core started")
	}
	sum := sha([]byte("core 2"))
	if err := reg.register(InstallOptions{CoreBin: next, CoreSHA256: sum, DataDir: f.dataDir, UID: cfg.UID, Version: "0.2.0"}, ping().RunningCore, t.Logf); err != nil {
		t.Fatal(err)
	}
	added := reg.addedCore(sum)
	if r := ping(); !slices.Equal(r.Cores, []string{added, f.core}) || r.RunningCore != f.core || !r.Running {
		t.Fatalf("ping = %+v", r)
	}
	if len(fs.procs[0].sent()) != 0 {
		t.Fatalf("the running core got %v", fs.procs[0].sent())
	}
	for i, bin := range []string{next, added, f.source, f.core} {
		if err := s.StopCore(ctx); err != nil {
			t.Fatal(err)
		}
		spec.Bin = bin
		if err := s.StartCore(ctx, spec); err != nil {
			t.Fatalf("%s: %v", bin, err)
		}
		want := added
		if i > 1 {
			want = f.core
		}
		if got := ping().RunningCore; got != want {
			t.Fatalf("%s runs %s, want %s", bin, got, want)
		}
	}
	_ = s.StopCore(ctx)
	// Beside a core that is registered, another file still does not run.
	spec.Bin = filepath.Join(t.TempDir(), "mihomo")
	writeFile(t, spec.Bin, "core 2", 0o755)
	if err := s.StartCore(ctx, spec); err == nil || !strings.Contains(err.Error(), "未登记") {
		t.Fatalf("err = %v", err)
	}
	writeFile(t, added, "damaged", 0o755)
	spec.Bin = added
	if err := s.StartCore(ctx, spec); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("err = %v", err)
	}
}

// An installation leaves the one core it was given: the cores registered
// before go once the new helper runs, and stay when it does not.
func TestInstallOverRegisteredCores(t *testing.T) {
	for _, fails := range []bool{false, true} {
		e := newInstallEnv(t)
		e.previous(t)
		o := e.options()
		o.Version = "0.1.0"
		if err := e.in.register(o, "", t.Logf); err != nil {
			t.Fatal(err)
		}
		if e.launchctlCalls() != "" {
			t.Fatalf("registering a core called launchctl: %s", e.launchctlCalls())
		}
		before := e.read(e.in.configPath)
		writeFile(t, e.core, "core v3", 0o755)
		if fails {
			e.fail["bootstrap#1"] = context.DeadlineExceeded
		}
		err := e.in.install(context.Background(), e.options(), t.Logf)
		if (err != nil) != fails {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(e.in.configPath)
		if err != nil {
			t.Fatal(err)
		}
		want := 1
		if fails {
			want = 2
			if e.read(e.in.configPath) != before {
				t.Fatal("config not put back")
			}
		}
		if len(cfg.Cores()) != want {
			t.Fatalf("fails %v: cores %+v", fails, cfg.Cores())
		}
		for _, c := range cfg.Cores() {
			if !intact(c) {
				t.Fatalf("fails %v: not what was registered: %+v", fails, c)
			}
		}
		left, _ := filepath.Glob(e.in.coreBin + "*")
		if len(left) != want {
			t.Fatalf("fails %v: %v left", fails, left)
		}
	}
}

// Registering needs root like installing.
func TestRegisterNeedsRoot(t *testing.T) {
	e := newInstallEnv(t)
	e.previous(t)
	e.in.euid = func() int { return 501 }
	o := e.options()
	o.Version = "0.1.0"
	if err := e.in.register(o, "", t.Logf); err == nil || !strings.Contains(err.Error(), "管理员权限") {
		t.Fatal(err)
	}
}
