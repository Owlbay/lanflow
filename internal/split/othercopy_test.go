package split

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lanflow/internal/app/remote"
	"lanflow/internal/rpc"
)

// startOther runs the service from a copy of the executable: the Lanflow
// in use, seen from a development build.
func (h *harness) startOther(version string) (pid int, exe string) {
	h.t.Helper()
	exe = filepath.Join(h.dir, "other"+filepath.Ext(h.exe))
	src, err := os.Open(h.exe)
	if err != nil {
		h.t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(exe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err = io.Copy(dst, src); err == nil {
		err = dst.Close()
	}
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Setenv("LANFLOW_SPLIT_TEST_VERSION", version)
	if pid, err = Start(exe); err != nil {
		h.t.Fatal(err)
	}
	h.pids <- pid
	deadline := time.Now().Add(15 * time.Second)
	for {
		c, err := remote.Dial(context.Background(), remote.Options{DataDir: h.dir, Client: rpc.KindCtl})
		if err == nil {
			c.Close()
			return pid, exe
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("the other copy does not answer: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A development build must not end the Lanflow in use, whatever the two
// versions: the service refuses the window of another executable, and an
// older one was ended for its version.
func TestKeepOthersLeavesAnotherCopyRunning(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	for _, version := range []string{"0.9.0", "1.0.0", "1.1.0"} {
		t.Run("service "+version, func(t *testing.T) {
			h := newHarness(t)
			pid, exe := h.startOther(version)

			check := func(what string, err error) {
				t.Helper()
				var other *OtherCopyError
				if !errors.As(err, &other) || other.PID != pid || !sameFile(other.Exe, exe) {
					t.Fatalf("%s: err = %v, want the other copy %d (%s)", what, err, pid, exe)
				}
			}
			check("OtherCopy", OtherCopy(context.Background(), h.dir, "1.0.0"))
			_, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second,
				KeepOthers: true, Cleanup: func() { t.Error("cleaned up after a service that runs") }})
			check("Connect", err)

			if !Alive(pid) || h.starts.Load() != 0 {
				t.Fatalf("the other copy: alive %v, %d services started", Alive(pid), h.starts.Load())
			}
			if _, err := os.Stat(filepath.Join(h.dir, fmt.Sprintf("quit-%d", pid))); err == nil {
				t.Fatal("the other copy was asked to quit")
			}
		})
	}
}

// The released app still replaces another copy (run from a disk image
// beside the installed one).
func TestReleasedAppReplacesAnotherCopy(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)
	pid, _ := h.startOther("1.0.0")
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if Alive(pid) || c.Conn().Welcome().PID == pid {
		t.Fatalf("the other copy %d still serves", pid)
	}
}

// KeepOthers is about other copies: a rebuilt development build still
// replaces its own older service.
func TestKeepOthersReplacesItsOwnOlderService(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)
	if err := OtherCopy(context.Background(), h.dir, "1.0.0"); err != nil {
		t.Fatalf("nothing runs: %v", err)
	}
	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.0.0")
	first, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second, KeepOthers: true})
	if err != nil {
		t.Fatal(err)
	}
	old := first.Conn().Welcome().PID
	first.Close()
	if err := OtherCopy(context.Background(), h.dir, "1.1.0"); err != nil {
		t.Fatalf("its own service: %v", err)
	}
	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.1.0")
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.1.0", Start: h.start, Wait: 15 * time.Second, KeepOthers: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if Alive(old) || c.Conn().Welcome().Version != "1.1.0" {
		t.Fatalf("its older service %d still runs", old)
	}
}

func sameFile(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}
