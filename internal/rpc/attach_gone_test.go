package rpc

import (
	"bufio"
	"net"
	"testing"
)

type splitHost struct{}

func (splitHost) Split() bool                      { return true }
func (splitHost) ShowWindow(string)                {}
func (splitHost) SetBackground(bool)               {}
func (splitHost) Quit()                            {}
func (splitHost) SetShortcut(string, string) error { return nil }

// attached makes a window session on one end of a pipe, its writer
// running, and returns the other end (the window process).
func attached(t *testing.T, s *Server) (*session, net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	ss := newSession(a)
	t.Cleanup(ss.cancel)
	go ss.writeLoop()
	if res := s.attachUI(ss, ""); res.Forwarded {
		t.Fatal("the first window was forwarded")
	}
	return ss, b
}

// TestAttachUIForwardsToLiveWindow: a second window process is sent to
// the window that runs.
func TestAttachUIForwardsToLiveWindow(t *testing.T) {
	s := &Server{o: Options{Host: splitHost{}}}
	first, peer := attached(t, s)
	go func() { // the window reads its commands
		sc := bufio.NewScanner(peer)
		for sc.Scan() {
		}
	}()
	second := newSession(nil)
	defer second.cancel()
	if res := s.attachUI(second, "x"); !res.Forwarded {
		t.Fatal("a second window replaced the one that runs")
	}
	if s.ui != first {
		t.Fatal("the window that runs is no longer attached")
	}
}

// TestAttachUIReplacesGoneWindow: the window closed its connection and
// the service has not read the end of it yet (its session still lives).
// A window opened right then becomes the window: it is not forwarded to
// the one that is gone, which would leave no window at all.
func TestAttachUIReplacesGoneWindow(t *testing.T) {
	s := &Server{o: Options{Host: splitHost{}}}
	first, peer := attached(t, s)
	peer.Close()
	if first.ctx.Err() != nil {
		t.Fatal("setup: the session ended")
	}
	second := newSession(nil)
	defer second.cancel()
	if res := s.attachUI(second, ""); res.Forwarded {
		t.Fatal("the new window was forwarded to the one that closed")
	}
	if s.ui != second {
		t.Fatal("the new window is not attached")
	}
}
