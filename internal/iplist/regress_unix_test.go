//go:build unix

package iplist

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/model"
)

// openHere reports whether this process has path open.
func openHere(t *testing.T, path string) bool {
	t.Helper()
	var want, st syscall.Stat_t
	if err := syscall.Stat(path, &want); err != nil {
		t.Fatal(err)
	}
	for fd := range 1024 {
		if syscall.Fstat(fd, &st) == nil && st.Dev == want.Dev && st.Ino == want.Ino {
			return true
		}
	}
	return false
}

// Windows does not rename over a file that is open, so a confirmed version
// must be closed by the time its copy replaces it. There the update itself
// would fail (TestListUpdateNotModified); here it has to be looked at.
func TestListUpdateConfirmClosesFile(t *testing.T) {
	p := newPublisher(t)
	p.update(model.SourceOK, Oracle)
	path := filepath.Join(p.dir, "oracle.bin")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !openHere(t, path) {
		t.Fatal("an open file is not noticed")
	}
	f.Close()

	a := p.files["oracle"]
	gate := make(chan struct{})
	a.wait = gate
	p.set("oracle", a)
	p.pass(48 * time.Hour)
	done := make(chan string, 1)
	go func() { done <- p.s.Update(t.Context(), p.clients(), []string{Oracle})[Oracle] }()
	for len(p.requests("oracle")) < 2 {
		time.Sleep(time.Millisecond)
	}
	// With the store locked the update stops right before the rename,
	// holding the lock of the part.
	part := p.s.lists[3].parts[0]
	p.s.mu.Lock()
	close(gate)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if tmps, _ := filepath.Glob(filepath.Join(p.dir, ".oracle.bin.tmp-*")); len(tmps) == 1 {
			if !part.mu.TryLock() {
				break
			}
			part.mu.Unlock()
		}
		if time.Now().After(deadline) {
			p.s.mu.Unlock()
			t.Fatal("the update did not get to the rename")
		}
	}
	open := openHere(t, path)
	p.s.mu.Unlock()
	if got := <-done; got != model.SourceOK {
		t.Errorf("the confirmation: %s", got)
	}
	if open {
		t.Error("the file is still open when it is replaced")
	}
	if st := p.status(Oracle); !st.UpdatedAt.Equal(p.now()) {
		t.Errorf("not confirmed: %+v", st)
	}
}
