//go:build linux && !android

package helper

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxShellQuoteAndVerifiedExec(t *testing.T) {
	if got := shellQuote("it's a $test"); got != `'it'\''s a $test'` {
		t.Fatalf("shellQuote = %s", got)
	}
	script := verifiedExec("/opt/lanflow/lanflow-helper", "abc123", []string{"install", "--uid", "1000"})
	for _, want := range []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "cp -- ", "sha256sum", "chmod 0700", "'abc123'", "'install'", "'--uid'", "'1000'"} {
		if !strings.Contains(script, want) {
			t.Fatalf("verifiedExec missing %q: %s", want, script)
		}
	}
}

func TestLinuxInstallBuildsPkexecAndMapsErrors(t *testing.T) {
	dir := t.TempDir()
	helperBin := filepath.Join(dir, "lanflow-helper")
	coreBin := filepath.Join(dir, "mihomo")
	for _, p := range []string{helperBin, coreBin} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dataDir := filepath.Join(dir, "data dir")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}

	oldExec, oldUID, oldVer := execCommand, currentUID, helperVersionOf
	t.Cleanup(func() { execCommand, currentUID, helperVersionOf = oldExec, oldUID, oldVer })
	helperVersionOf = func(context.Context, string) (string, error) { return "", errors.New("not a real helper") }
	currentUID = func() int { return 1000 }

	var gotName string
	var gotArgs []string
	execCommand = func(_ context.Context, name string, args ...string) ([]byte, error) {
		gotName, gotArgs = name, args
		return []byte("Error executing command as another user: Request dismissed\n"), errors.New("exit status 126")
	}

	err := install(context.Background(), InstallOptions{HelperBin: helperBin, CoreBin: coreBin, DataDir: dataDir})
	if !errors.Is(err, ErrCanceled) {
		t.Fatalf("err = %v, want ErrCanceled", err)
	}
	if gotName != "pkexec" || len(gotArgs) != 3 || gotArgs[0] != "/bin/sh" || gotArgs[1] != "-c" {
		t.Fatalf("command = %s %v", gotName, gotArgs)
	}
	sum, _ := fileSHA256(helperBin)
	realCore, _ := filepath.EvalSymlinks(coreBin)
	coreSum, _ := fileSHA256(coreBin)
	wantScript := verifiedExec(helperBin, sum, []string{"install", "--core", realCore, "--core-sha256", coreSum, "--data-dir", dataDir, "--uid", "1000"})
	if gotArgs[2] != wantScript {
		t.Fatalf("script mismatch:\ngot:  %s\nwant: %s", gotArgs[2], wantScript)
	}

	// Missing pkexec produces a clear Chinese message.
	execCommand = func(context.Context, string, ...string) ([]byte, error) {
		return nil, exec.ErrNotFound
	}
	err = install(context.Background(), InstallOptions{HelperBin: helperBin, CoreBin: coreBin, DataDir: dataDir})
	if err == nil || !strings.Contains(err.Error(), "pkexec") {
		t.Fatalf("missing pkexec err = %v", err)
	}

	// Validation failure never invokes pkexec.
	called := false
	execCommand = func(context.Context, string, ...string) ([]byte, error) { called = true; return nil, nil }
	if err := install(context.Background(), InstallOptions{HelperBin: "relative", CoreBin: coreBin, DataDir: dataDir}); err == nil || called {
		t.Fatalf("err = %v called = %v", err, called)
	}

	// Exit code 127 (missing polkit auth agent / not authorized) returns a
	// clear localized message rather than raw stderr or ErrCanceled.
	execCommand = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Error executing command as another user: Not authorized\n"), exec.Command("/bin/sh", "-c", "exit 127").Run()
	}
	err = install(context.Background(), InstallOptions{HelperBin: helperBin, CoreBin: coreBin, DataDir: dataDir})
	if err == nil || errors.Is(err, ErrCanceled) || !strings.Contains(err.Error(), "polkit") {
		t.Fatalf("exit 127 err = %v, want polkit auth agent message", err)
	}

	// Real helper exit code 1 containing "dismissed" is not ErrCanceled.
	execCommand = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("lanflow-helper: dismissed request\n"), exec.Command("/bin/sh", "-c", "exit 1").Run()
	}
	err = install(context.Background(), InstallOptions{HelperBin: helperBin, CoreBin: coreBin, DataDir: dataDir})
	if err == nil || errors.Is(err, ErrCanceled) {
		t.Fatalf("exit 1 err = %v, must not be ErrCanceled", err)
	}
}
