package helper

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lanflow/internal/core"
)

// An update of the app replaces its core in place, while the helper keeps the
// copy it was installed with: the ping answers as before, only the content
// tells. The files here are not cores and never run.
func TestCheckCore(t *testing.T) {
	f := startFakeHelper(t)
	ctx, dir := context.Background(), t.TempDir()
	write := func(name, content string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	bin, copied := write("mihomo", "core 1"), write("copy", "core 1")
	setCore := func(p string) { f.mu.Lock(); f.corePath = p; f.mu.Unlock() }
	setCore(copied)
	if err := CheckCore(ctx, bin); err != nil {
		t.Fatalf("the same core: %v", err)
	}
	// Same size, so only its digest tells, which must not be the kept one.
	write("mihomo", "core 2")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(bin, later, later); err != nil {
		t.Fatal(err)
	}
	if err := CheckCore(ctx, bin); !errors.Is(err, ErrCoreMismatch) {
		t.Fatalf("a core replaced by one of its size: %v", err)
	}
	write("mihomo", "a longer core 3")
	if err := CheckCore(ctx, bin); !errors.Is(err, ErrCoreMismatch) {
		t.Fatalf("a core replaced by a longer one: %v", err)
	}
	// What cannot be compared is left to the helper.
	for _, p := range []string{"", filepath.Join(dir, "absent"), dir} {
		setCore(p)
		if err := CheckCore(ctx, bin); err != nil {
			t.Errorf("copy at %q: %v", p, err)
		}
	}
	// One that has gone starts none; one that is slow may.
	f.mu.Lock()
	f.dialErrOn = true
	f.mu.Unlock()
	if err := CheckCore(ctx, bin); !errors.Is(err, ErrNotRunning) {
		t.Errorf("no helper: %v", err)
	}
	dial := dialHelper
	dialHelper = func(context.Context) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}
	}
	if err := CheckCore(ctx, bin); err != nil {
		t.Errorf("a slow helper: %v", err)
	}
	dialHelper = dial
}

// The helper knows its own copy by its path: the same core at a path it was
// not installed from (the app was moved) starts as that copy.
func TestRunnerStartsTheRegisteredCopy(t *testing.T) {
	f := startFakeHelper(t)
	dir := t.TempDir()
	bin, copied := filepath.Join(dir, "mihomo"), filepath.Join(dir, "copy")
	for _, p := range []string{bin, copied} {
		if err := os.WriteFile(p, []byte("core"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	f.corePath = copied
	f.mu.Unlock()
	started := func() string {
		t.Helper()
		r := newTestRunner()
		if err := r.Start(context.Background(), core.Spec{Bin: bin}); err != nil {
			t.Fatal(err)
		}
		if err := r.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.lastSpec.Bin
	}
	if got := started(); got != copied {
		t.Errorf("started %q, want the copy %q", got, copied)
	}
	if err := os.WriteFile(bin, []byte("another core"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := started(); got != bin {
		t.Errorf("started %q, want %q for the helper to refuse", got, bin)
	}
}
