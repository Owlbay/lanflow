//go:build darwin || linux

package rpc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const sleepEnv = "LANFLOW_RPC_TEST_SLEEP"

func TestSleepHelper(t *testing.T) {
	if os.Getenv(sleepEnv) != "1" {
		t.Skip("run by TestSameProgram")
	}
	_, _ = os.Stdout.WriteString("up\n")
	time.Sleep(30 * time.Second)
}

// TestSameProgram: a process counts as this program also after a rebuild
// moved its file away, deleted it and put a new one there (mygo dev).
func TestSameProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "app")
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, b, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(exe)
	cmd := exec.Command(exe, "-test.run=^TestSleepHelper$")
	cmd.Env = append(os.Environ(), sleepEnv+"=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	if _, err := out.Read(make([]byte, 1)); err != nil {
		t.Fatalf("the process did not come up: %v", err)
	}

	if got, same := SameProgram(pid); same || filepath.Base(got) != "app" {
		t.Fatalf("another executable: %q %v", got, same)
	}
	defer SetSelfExe(exe)()
	if got, same := SameProgram(pid); !same {
		t.Fatalf("its own executable: %q", got)
	}
	old := filepath.Join(dir, ".old")
	if err := os.Rename(exe, old); err != nil {
		t.Fatal(err)
	}
	write(exe)
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if got, same := SameProgram(pid); !same {
		exe, err := pidExe(pid)
		started, serr := startedExe(pid)
		t.Fatalf("after a rebuild: %q (file %q %v, started from %q %v)", got, exe, err, started, serr)
	}
	defer SetSelfExe(self)()
	if got, same := SameProgram(pid); same {
		t.Fatalf("another executable whose file is gone: %q", got)
	}
}
