//go:build linux

package service

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxFixSocketSets0600WithoutFchmodat2(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "ctrl.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Chmod(sock, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := fixSocket(dir, "ctrl.sock", os.Getuid()); err != nil {
		t.Fatalf("fixSocket: %v", err)
	}
	fi, err := os.Lstat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("socket perm = %#o, want 0600", got)
	}
}
