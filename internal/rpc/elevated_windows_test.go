//go:build windows

package rpc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"lanflow/internal/app/fake"
)

// An ordinary window cannot read the token of a service left elevated: it goes
// by the pipe's owner and the program then, and only then.
func TestServerWithClosedToken(t *testing.T) {
	t.Setenv("LANFLOW_SOCKET", fmt.Sprintf(`\\.\pipe\lanflow-closed-%d-%d`, os.Getpid(), time.Now().UnixNano()))
	l, err := Listen("")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(Options{API: fake.NewInstant(), Version: "1.0"})
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()
	t.Cleanup(func() { serverSID = processSID; selfExeOverride.Store(nil) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	check := func() error {
		t.Helper()
		c, err := dialAddr(ctx, Endpoint(""))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return verifyServer(c)
	}
	serverSID = func(uint32) (string, error) { return "", windows.ERROR_ACCESS_DENIED }
	if err := check(); err != nil {
		t.Fatalf("this program, closed to us: %v", err)
	}
	other := os.Getenv("SystemRoot") + `\System32\cmd.exe`
	selfExeOverride.Store(&other)
	if err := check(); err == nil {
		t.Fatal("another program accepted")
	}
	selfExeOverride.Store(nil)
	broken := errors.New("broken")
	serverSID = func(uint32) (string, error) { return "", broken }
	if err := check(); !errors.Is(err, broken) {
		t.Fatalf("another failure: %v", err)
	}
}
