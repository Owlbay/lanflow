//go:build (darwin && !ios) || (linux && !android)

package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/core"
	"lanflow/internal/platform/helper/protocol"
)

// regClient is a fake helper that runs "core 1" with its copies in dir, and an
// administrator prompt that answers with prompt.
type regClient struct {
	*fakeHelper
	dir     string
	prompts []string // the commands run as root
	prompt  func() (out string, err error)
}

func newRegClient(t *testing.T) *regClient {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &regClient{fakeHelper: startFakeHelper(t), dir: dir}
	registerFailed.Store(false)
	oldExec, oldUID, oldVer := execCommand, currentUID, helperVersionOf
	t.Cleanup(func() {
		execCommand, currentUID, helperVersionOf = oldExec, oldUID, oldVer
		registerFailed.Store(false)
	})
	setExpected(t, "0.2.0")
	helperVersionOf = func(context.Context, string) (string, error) { return "0.2.0", nil }
	currentUID = func() int { return 501 }
	c.prompt = func() (string, error) { return "", nil }
	execCommand = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		c.prompts = append(c.prompts, strings.Join(args, " "))
		out, err := c.prompt()
		return []byte(out), err
	}
	one := c.file(t, "copy-1", "core 1")
	c.set(func(f *fakeHelper) {
		f.version, f.corePath, f.cores, f.coreRuns, f.dataDir = "0.2.0", one, []string{one}, one, c.dir
	})
	return c
}

func (c *regClient) set(do func(*fakeHelper)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	do(c.fakeHelper)
}

func (c *regClient) file(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(c.dir, name)
	if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (c *regClient) options(t *testing.T, content string) InstallOptions {
	return InstallOptions{HelperBin: c.file(t, "bundled-helper", "helper"), CoreBin: c.file(t, "mihomo", content), DataDir: c.dir}
}

const canceledOut = "execution error: User canceled. (-128)\nRequest dismissed\n"

// What a click takes, for every pair of an app and a helper: nothing, a core
// registered by the installed helper, which restarts nothing, or an
// installation.
func TestInstallTakesTheLeast(t *testing.T) {
	const none, registers, installs = "none", "registers", "installs"
	for _, tc := range []struct {
		name  string
		core  string
		tweak func(f *fakeHelper)
		want  string
		err   error
	}{
		{"same core", "core 1", nil, none, nil},
		{"another core", "core 2", nil, registers, nil},
		{"another core, nothing runs", "core 2", func(f *fakeHelper) { f.coreRuns = "" }, registers, nil},
		{"the helper is newer, same core", "core 1", func(f *fakeHelper) { f.version = "0.3.0" }, none, nil},
		{"the helper is newer, another core", "core 2", func(f *fakeHelper) { f.version = "0.3.0" }, registers, nil},
		{"the helper is older", "core 1", func(f *fakeHelper) { f.version = "0.1.14" }, installs, nil},
		{"the helper is older and knows one core only", "core 2", func(f *fakeHelper) { f.version, f.cores, f.dataDir = "0.1.13", nil, "" }, installs, nil},
		{"it serves another data directory", "core 1", func(f *fakeHelper) { f.dataDir = "/elsewhere" }, installs, nil},
		{"none runs", "core 1", func(f *fakeHelper) { f.dialErrOn = true }, installs, nil},
		{"the helper is newer and speaks another protocol", "core 1", func(f *fakeHelper) { f.protocol = protocol.Version + 1 }, none, ErrDowngrade},
		{"the helper is older and speaks another protocol", "core 1", func(f *fakeHelper) { f.protocol = -1 }, installs, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newRegClient(t)
			if tc.tweak != nil {
				c.set(tc.tweak)
			}
			c.prompt = func() (string, error) { return canceledOut, errors.New("exit status 1") }
			o := c.options(t, tc.core)
			err := Install(context.Background(), o)
			want := tc.err
			if tc.want != none {
				want = ErrCanceled
			}
			if !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
			got := none
			for _, p := range c.prompts {
				got = installs
				if strings.Contains(p, "register") {
					got = registers
				}
			}
			if got != tc.want || len(c.prompts) > 1 {
				t.Fatalf("%s: %q, want %s", got, c.prompts, tc.want)
			}
			// Register asks only when it can do it.
			c.prompts = nil
			err = Register(context.Background(), o)
			if can := tc.want == registers || tc.want == none && tc.err == nil; can == errors.Is(err, ErrCannotRegister) {
				t.Fatalf("Register: %v", err)
			}
			if (len(c.prompts) == 1) != (tc.want == registers) {
				t.Fatalf("Register ran %q", c.prompts)
			}
		})
	}
}

// The installed helper registers the core, with the digest taken before the
// prompt, and is told which core to keep.
func TestRegisterCommand(t *testing.T) {
	c := newRegClient(t)
	o := c.options(t, "core 2")
	c.prompt = func() (string, error) {
		two := c.file(t, "copy-2", "core 2")
		c.set(func(f *fakeHelper) { f.cores = append([]string{two}, f.cores...) })
		return "", nil
	}
	if err := Register(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(c.prompts) != 1 {
		t.Fatalf("prompts = %q", c.prompts)
	}
	real, _ := filepath.EvalSymlinks(o.CoreBin)
	sum, _ := fileSHA256(o.CoreBin)
	cmd := strings.ReplaceAll(c.prompts[0], "'", "")
	want := strings.Join([]string{installedHelperBin, "register", "--core", real, "--core-sha256", sum, "--data-dir", c.dir, "--uid", "501", "--keep", filepath.Join(c.dir, "copy-1")}, " ")
	if !strings.Contains(cmd, want) {
		t.Fatalf("ran   %s\nwant  %s", cmd, want)
	}
	if err := CheckCore(context.Background(), o.CoreBin); err != nil {
		t.Fatal(err)
	}
	// Another content than the caller expects is refused without a prompt.
	o.CoreBin, o.CoreSHA256 = c.file(t, "mihomo-3", "core 3"), strings.Repeat("0", 64)
	if err := Register(context.Background(), o); err == nil || len(c.prompts) != 1 {
		t.Fatalf("err = %v, prompts %d", err, len(c.prompts))
	}
}

// A helper that did not register the core although it answered as one that can
// is replaced the next time; a cancelled prompt changes nothing, whether the
// user closed it or the app took it back.
func TestInstallAfterRegisterFailed(t *testing.T) {
	c := newRegClient(t)
	o := c.options(t, "core 2")
	step := func(out string, fails bool, want string) error {
		t.Helper()
		c.prompts = nil
		c.prompt = func() (string, error) {
			if fails {
				return out, exitStatus(t, 1)
			}
			return out, nil
		}
		err := Install(context.Background(), o)
		if len(c.prompts) != 1 || !strings.Contains(c.prompts[0], want) {
			t.Fatalf("ran %q, want %s", c.prompts, want)
		}
		return err
	}
	if err := step(canceledOut, true, "register"); !errors.Is(err, ErrCanceled) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.prompts = nil
	c.prompt = func() (string, error) { cancel(); return "", errors.New("signal: killed") }
	if err := Install(ctx, o); !errors.Is(err, context.Canceled) || errors.Is(err, ErrCanceled) || len(c.prompts) != 1 {
		t.Fatalf("called off in the app: %v, ran %q", err, c.prompts)
	}
	if err := step("0:300: execution error: lanflow-helper: 无法读取权限组件的配置，请重新安装权限组件: x (1)\n", true, "register"); err == nil || !strings.Contains(err.Error(), "重新安装") {
		t.Fatal(err)
	}
	if err := step(canceledOut, true, "install"); !errors.Is(err, ErrCanceled) {
		t.Fatal(err)
	}
	if err := step("", false, "install"); err != nil {
		t.Fatal(err)
	}
	// It said yes and registered nothing: not a success.
	if err := step("", false, "register"); !errors.Is(err, ErrCoreMismatch) {
		t.Fatal(err)
	}
}

func exitStatus(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("/bin/sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	if err == nil {
		t.Fatal("no error")
	}
	return err
}

// A wrong password says nothing of the helper: the core is registered the next
// time, also by a helper that is newer than the bundled one. That one is never
// installed over, so that it failed once does not end the tries either.
func TestRegisterAgainAfterItDidNotRun(t *testing.T) {
	for _, version := range []string{"0.2.0", "0.3.0"} {
		t.Run(version, func(t *testing.T) {
			c := newRegClient(t)
			c.set(func(f *fakeHelper) { f.version = version })
			o := c.options(t, "core 2")
			click := func(out string, code int) error {
				c.prompts = nil
				c.prompt = func() (string, error) {
					if code != 0 {
						return out, exitStatus(t, code)
					}
					two := c.file(t, "copy-2", "core 2")
					c.set(func(f *fakeHelper) { f.cores = append([]string{two}, f.cores...) })
					return "", nil
				}
				return Install(context.Background(), o)
			}
			registers := func() bool { return len(c.prompts) == 1 && strings.Contains(c.prompts[0], "register") }
			for range 2 {
				if err := click("0:300: execution error: The administrator user name or password was incorrect. (-60005)", 127); err == nil || errors.Is(err, ErrDowngrade) || !registers() {
					t.Fatalf("wrong password: %v, ran %q", err, c.prompts)
				}
			}
			if version == "0.3.0" {
				if err := click("0:300: execution error: lanflow-helper: x (1)", 1); err == nil || !registers() {
					t.Fatalf("failed: %v, ran %q", err, c.prompts)
				}
				if err := click("", 0); !errors.Is(err, ErrDowngrade) || len(c.prompts) != 0 {
					t.Fatalf("over a newer one: %v, ran %q", err, c.prompts)
				}
			}
			if err := click("", 0); err != nil || !registers() {
				t.Fatalf("err = %v, ran %q", err, c.prompts)
			}
		})
	}
}

// Any of the registered copies is the app's core, and starts by its own path.
// One that is gone is not it.
func TestCheckCoreAmongTwo(t *testing.T) {
	c := newRegClient(t)
	ctx := context.Background()
	one, two := filepath.Join(c.dir, "copy-1"), c.file(t, "copy-2", "core 2")
	c.set(func(f *fakeHelper) { f.cores = []string{two, one} })
	for content, copied := range map[string]string{"core 1": one, "core 2": two} {
		bin := c.file(t, "mihomo-"+content, content)
		if err := CheckCore(ctx, bin); err != nil {
			t.Fatalf("%s: %v", content, err)
		}
		r := newTestRunner()
		if err := r.Start(ctx, core.Spec{Bin: bin}); err != nil {
			t.Fatal(err)
		}
		_ = r.Stop(ctx)
		c.set(func(f *fakeHelper) {
			if f.lastSpec.Bin != copied {
				t.Errorf("%s started as %s, want %s", content, f.lastSpec.Bin, copied)
			}
		})
	}
	other := c.file(t, "mihomo-3", "core 3")
	if err := CheckCore(ctx, other); !errors.Is(err, ErrCoreMismatch) {
		t.Fatal(err)
	}
	if err := os.Remove(two); err != nil {
		t.Fatal(err)
	}
	if err := CheckCore(ctx, c.file(t, "mihomo-2", "core 2")); !errors.Is(err, ErrCoreMismatch) {
		t.Fatalf("a copy that is gone: %v", err)
	}
}

// Register gives up on a helper that has failed to register a core, before
// another prompt: it has to be installed anew. One that was only canceled has
// not failed.
func TestRegisterGivesUpOnFailedHelper(t *testing.T) {
	c := newRegClient(t)
	o := c.options(t, "core 2")
	click := func(out string) error {
		c.prompts = nil
		c.prompt = func() (string, error) { return out, exitStatus(t, 1) }
		return Register(context.Background(), o)
	}
	if err := click(canceledOut); !errors.Is(err, ErrCanceled) || len(c.prompts) != 1 {
		t.Fatalf("canceled: %v, ran %q", err, c.prompts)
	}
	if err := click("0:300: execution error: lanflow-helper: x (1)"); err == nil || errors.Is(err, ErrCannotRegister) || len(c.prompts) != 1 {
		t.Fatalf("failed: %v, ran %q", err, c.prompts)
	}
	if err := click(""); !errors.Is(err, ErrCannotRegister) || len(c.prompts) != 0 {
		t.Fatalf("after it failed: %v, ran %q", err, c.prompts)
	}
	// What is registered already needs neither.
	o.CoreBin = c.file(t, "mihomo-1", "core 1")
	if err := click(""); err != nil || len(c.prompts) != 0 {
		t.Fatalf("the core it runs: %v, ran %q", err, c.prompts)
	}
}
