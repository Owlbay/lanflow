//go:build !windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// regEnv is an installed helper with one core, "core 1", in a temporary
// directory, and the policy of the helper that runs.
type regEnv struct {
	reg     registry
	dir     string // the helper's own
	sources string // the user's
	dataDir string
	policy  *Policy
}

func newRegEnv(t *testing.T) *regEnv {
	t.Helper()
	root := resolvedTempDir(t)
	e := &regEnv{dir: filepath.Join(root, "helper"), sources: filepath.Join(root, "user"), dataDir: filepath.Join(root, "user", "data")}
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.reg = registry{configPath: filepath.Join(e.dir, "config.json"), coreBin: filepath.Join(e.dir, "com.lanflow.mihomo"), own: func(string) error { return nil }}
	writeFile(t, e.reg.coreBin, "core 1", 0o755)
	cfg := Config{Version: ConfigVersion, Core: e.reg.coreBin, CoreSource: e.source(t, "core 1"), SHA256: sha([]byte("core 1")),
		DataDir: e.dataDir, UID: myUID(), HelperVersion: "0.2.0"}
	if err := SaveConfig(e.reg.configPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	e.policy = NewPolicy(cfg)
	e.policy.Reload = func() (Config, error) { return LoadConfig(e.reg.configPath) }
	return e
}

// source is the user's file with content.
func (e *regEnv) source(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(e.sources, strings.ReplaceAll(content, " ", "-"))
	writeFile(t, p, content, 0o755)
	return p
}

func (e *regEnv) options(t *testing.T, content string) InstallOptions {
	return InstallOptions{CoreBin: e.source(t, content), CoreSHA256: sha([]byte(content)), DataDir: e.dataDir, UID: myUID(), Version: "0.2.0"}
}

func (e *regEnv) register(t *testing.T, content, keep string) error {
	t.Helper()
	return e.reg.register(e.options(t, content), keep, t.Logf)
}

// cores are the contents of the registered cores, after checking that the
// config, the files and the running helper agree.
func (e *regEnv) cores(t *testing.T) string {
	t.Helper()
	cfg, err := LoadConfig(e.reg.configPath)
	if err != nil {
		t.Fatal(err)
	}
	var out, files []string
	for _, c := range cfg.Cores() {
		if !intact(c) {
			t.Fatalf("registered but not what was registered: %+v", c)
		}
		b, _ := os.ReadFile(c.Path)
		out = append(out, string(b))
		files = append(files, filepath.Base(c.Path))
		if got, err := e.policy.core(c.Path); err != nil || got != c {
			t.Fatalf("the running helper refuses %s: %v", c.Path, err)
		}
		if got, err := e.policy.core(c.Source); err != nil || got != c {
			t.Fatalf("the running helper refuses the source %s: %v", c.Source, err)
		}
	}
	entries, _ := os.ReadDir(e.dir)
	for _, d := range entries {
		if d.Name() != "config.json" && !slices.Contains(files, d.Name()) {
			t.Fatalf("left in the helper's directory: %s", d.Name())
		}
	}
	return strings.Join(out, "|")
}

// A new core joins the one that runs, both can be started, and the helper that
// runs learns of it without a restart. A third takes the place of the one that
// does not run.
func TestRegister(t *testing.T) {
	e := newRegEnv(t)
	first := e.reg.coreBin
	if got := e.cores(t); got != "core 1" {
		t.Fatal(got)
	}
	for _, step := range []struct{ content, keep, want string }{
		{"core 2", first, "core 2|core 1"},
		{"core 2", first, "core 2|core 1"}, // again: nothing to do
		{"core 3", first, "core 3|core 1"}, // it runs on, though core 2 came later
		{"core 1", "", "core 1|core 3"},
		{"core 3", first, "core 3|core 1"},
		{"core 4", "", "core 4|core 3"}, // none runs: the one registered last stays
		{"core 5", "/not/registered", "core 5|core 4"},
	} {
		if err := e.register(t, step.content, step.keep); err != nil {
			t.Fatalf("%s: %v", step.content, err)
		}
		if got := e.cores(t); got != step.want {
			t.Fatalf("%s keeping %q: %s, want %s", step.content, step.keep, got, step.want)
		}
	}
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the first core stays: %v", err)
	}
	if fi, err := os.Stat(e.reg.addedCore(sha([]byte("core 5")))); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("the user cannot compare the copy: %v, %v", fi, err)
	}
}

// Every refusal and failure leaves the registered cores as they were.
func TestRegisterRefuses(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name  string
		tweak func(t *testing.T, e *regEnv, o *InstallOptions)
		want  string
	}{
		{"no digest", func(_ *testing.T, _ *regEnv, o *InstallOptions) { o.CoreSHA256 = "" }, "--core-sha256"},
		{"core replaced during the prompt", func(t *testing.T, e *regEnv, o *InstallOptions) { writeFile(t, o.CoreBin, "evil", 0o755) }, "不一致"},
		{"core turned into a link", func(t *testing.T, e *regEnv, o *InstallOptions) {
			link := filepath.Join(e.sources, "link")
			if err := os.Symlink(o.CoreBin, link); err != nil {
				t.Fatal(err)
			}
			o.CoreBin = link
		}, "内核文件不可用"},
		{"relative core", func(_ *testing.T, _ *regEnv, o *InstallOptions) { o.CoreBin = "mihomo" }, "绝对路径"},
		{"another helper version", func(_ *testing.T, _ *regEnv, o *InstallOptions) { o.Version = "0.2.1" }, "重新安装"},
		{"another data directory", func(t *testing.T, e *regEnv, o *InstallOptions) { o.DataDir = e.sources }, "重新安装"},
		{"another user", func(_ *testing.T, _ *regEnv, o *InstallOptions) { o.UID = "4294967000" }, "不属于用户"},
		{"the user of the config is another", func(t *testing.T, e *regEnv, _ *InstallOptions) {
			cfg, _ := LoadConfig(e.reg.configPath)
			cfg.UID = "4294967000"
			if err := SaveConfig(e.reg.configPath, cfg, 0o644); err != nil {
				t.Fatal(err)
			}
		}, "重新安装"},
		{"no config", func(t *testing.T, e *regEnv, _ *InstallOptions) {
			if err := os.Remove(e.reg.configPath); err != nil {
				t.Fatal(err)
			}
		}, "重新安装"},
		{"the core cannot be handed to root", func(_ *testing.T, e *regEnv, _ *InstallOptions) {
			e.reg.own = func(string) error { return boom }
		}, "boom"},
		{"the config cannot be handed to root", func(_ *testing.T, e *regEnv, _ *InstallOptions) {
			n := 0
			e.reg.own = func(string) error {
				if n++; n == 2 {
					return boom
				}
				return nil
			}
		}, "写入配置失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRegEnv(t)
			if err := e.register(t, "core 2", ""); err != nil {
				t.Fatal(err)
			}
			o := e.options(t, "core 3")
			tc.tweak(t, e, &o)
			before, _ := os.ReadFile(e.reg.configPath)
			if err := e.reg.register(o, "", t.Logf); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if after, _ := os.ReadFile(e.reg.configPath); string(after) != string(before) {
				t.Fatalf("config changed:\n%s", after)
			}
			// The running helper goes on with both cores, also when the
			// config is gone or another user's.
			var got []string
			for _, c := range e.policy.cores() {
				if !intact(c) {
					t.Fatalf("a registered core was damaged: %+v", c)
				}
				got = append(got, c.SHA256[:4])
			}
			if len(got) != 1 && len(got) != 2 {
				t.Fatalf("cores = %v", got)
			}
			if n := len(coreFiles(t, e)); n != 2 {
				t.Fatalf("%d core files, want 2", n)
			}
			noStaged(t, e.dir)
		})
	}
}

func coreFiles(t *testing.T, e *regEnv) []string {
	t.Helper()
	var out []string
	entries, err := os.ReadDir(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if e.reg.managed(filepath.Join(e.dir, d.Name())) {
			out = append(out, d.Name())
		}
	}
	return out
}

// A copy that is no longer what was registered is refused at the start, and
// registering the core again repairs it.
func TestRegisterRepairs(t *testing.T) {
	e := newRegEnv(t)
	writeFile(t, e.reg.coreBin, "damaged", 0o755)
	if err := e.register(t, "core 2", e.reg.coreBin); err != nil {
		t.Fatal(err)
	}
	if got := e.cores(t); got != "core 2" { // the damaged one goes
		t.Fatal(got)
	}
	writeFile(t, e.reg.addedCore(sha([]byte("core 2"))), "damaged", 0o755)
	if err := e.register(t, "core 2", ""); err != nil {
		t.Fatal(err)
	}
	if got := e.cores(t); got != "core 2" {
		t.Fatal(got)
	}
}

// So is the first core, whose copy has another name.
func TestRegisterRepairsFirst(t *testing.T) {
	e := newRegEnv(t)
	writeFile(t, e.reg.coreBin, "damaged", 0o755)
	if err := e.register(t, "core 1", ""); err != nil {
		t.Fatal(err)
	}
	if got := e.cores(t); got != "core 1" {
		t.Fatal(got)
	}
}

// The running helper takes cores only from the config of its own installation:
// not from that of another user, data directory or version.
func TestReloadOwnConfigOnly(t *testing.T) {
	for name, change := range map[string]func(c *Config){
		"user":           func(c *Config) { c.UID = "4294967000" },
		"data directory": func(c *Config) { c.DataDir = filepath.Dir(c.DataDir) },
		"version":        func(c *Config) { c.HelperVersion = "0.2.1" },
	} {
		e := newRegEnv(t)
		if err := e.register(t, "core 2", ""); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(e.reg.configPath)
		if err != nil {
			t.Fatal(err)
		}
		added := cfg.Core
		change(&cfg)
		if err := SaveConfig(e.reg.configPath, cfg, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := e.policy.core(added); err == nil {
			t.Errorf("another %s: its core is accepted", name)
		}
		if _, err := e.policy.core(e.reg.coreBin); err != nil {
			t.Errorf("another %s: %v", name, err)
		}
	}
}

// What may stand beside the core in the config.
func TestConfigAlso(t *testing.T) {
	sum := sha([]byte("x"))
	base := Config{Version: ConfigVersion, Core: "/h/core", SHA256: sum, DataDir: "/d", UID: "501"}
	for _, tc := range []struct {
		name string
		also []CoreFile
		ok   bool
	}{
		{"none", nil, true},
		{"one", []CoreFile{{Path: "/h/core-2", SHA256: sum}}, true},
		{"two", []CoreFile{{Path: "/h/core-2", SHA256: sum}, {Path: "/h/core-3", SHA256: sum}}, false},
		{"another directory", []CoreFile{{Path: "/tmp/core-2", SHA256: sum}}, false},
		{"relative", []CoreFile{{Path: "core-2", SHA256: sum}}, false},
		{"no digest", []CoreFile{{Path: "/h/core-2"}}, false},
	} {
		c := base
		c.Also = tc.also
		if err := c.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
