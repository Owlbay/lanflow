//go:build !mygo_noinspector && !windows

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/rpc"
)

// serveAs answers handshakes at $LANFLOW_SOCKET as the process pid.
func serveAs(t *testing.T, pid int) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "lfd") // unix socket paths are short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	t.Setenv("LANFLOW_SOCKET", sock)
	serveAt(t, sock, pid)
}

func serveAt(t *testing.T, sock string, pid int) {
	t.Helper()
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var m struct {
				ID json.RawMessage `json:"id"`
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			if json.Unmarshal(line, &m) == nil {
				fmt.Fprintf(c, `{"jsonrpc":"2.0","id":%s,"result":{"protocol":%d,"version":"0.1.0","client":"ctl","pid":%d}}`+"\n", m.ID, rpc.ProtocolVersion, pid)
			}
		}
	}()
}

func TestOtherCopyRuns(t *testing.T) {
	t.Setenv("LANFLOW_FAKE", "")
	serveAs(t, 1) // launchd or init: not this program
	if err := otherCopyRuns(t.TempDir()); err == nil || !strings.Contains(err.Error(), "PID 1") {
		t.Fatalf("another copy runs: %v", err)
	}
	// Sample data on a socket somebody chose: it may be the real one.
	t.Setenv("LANFLOW_FAKE", "1")
	if otherCopyRuns(t.TempDir()) == nil {
		t.Fatal("the fake may replace what serves a chosen socket")
	}
	t.Setenv("LANFLOW_FAKE", "")
	serveAs(t, os.Getpid())
	if err := otherCopyRuns(t.TempDir()); err != nil {
		t.Fatalf("its own service: %v", err)
	}
}

// A real service on a socket of its own ($LANFLOW_SOCKET) would still take
// over the core of the data directory: the Lanflow in use there counts.
func TestOtherCopyRunsBesideAChosenSocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "lfd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.Mkdir(filepath.Join(dir, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LANFLOW_SOCKET", filepath.Join(dir, "nobody.sock"))
	t.Setenv("LANFLOW_FAKE", "")
	if err := otherCopyRuns(dir); err != nil {
		t.Fatalf("nothing runs: %v", err)
	}
	serveAt(t, filepath.Join(dir, "run", "lanflow.sock"), 1)
	if otherCopyRuns(dir) == nil {
		t.Fatal("the Lanflow of the data directory was not found")
	}
	t.Setenv("LANFLOW_FAKE", "1") // sample data: does not touch that directory's core
	if err := otherCopyRuns(dir); err != nil {
		t.Fatalf("the fake on its own socket: %v", err)
	}
}

func TestFakeEndpoint(t *testing.T) {
	t.Setenv("LANFLOW_SOCKET", "")
	t.Setenv("LANFLOW_FAKE", "")
	useFakeEndpoint()
	if s := os.Getenv("LANFLOW_SOCKET"); s != "" || !keepOthers() {
		t.Fatalf("the real service: socket %q, keepOthers %v", s, keepOthers())
	}
	real := rpc.Endpoint(t.TempDir())
	t.Setenv("LANFLOW_FAKE", "1")
	useFakeEndpoint()
	if s := rpc.Endpoint(t.TempDir()); s != rpc.FakeEndpoint() || s == real || keepOthers() {
		t.Fatalf("the fake: socket %q, keepOthers %v", s, keepOthers())
	}
	t.Setenv("LANFLOW_SOCKET", "/tmp/lf.sock")
	useFakeEndpoint()
	if s := os.Getenv("LANFLOW_SOCKET"); s != "/tmp/lf.sock" || !keepOthers() {
		t.Fatalf("a chosen socket: %q, keepOthers %v", s, keepOthers())
	}
}
