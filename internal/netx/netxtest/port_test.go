package netxtest

import (
	"net"
	"testing"
)

// A port that only UDP has taken is free for TCP, but not for the core.
func TestTryPortChecksUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	addr := pc.LocalAddr().String()
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Skipf("the port is taken for TCP, too: %v", err)
	}
	l.Close()
	if port, err := tryPort(addr); err == nil {
		t.Errorf("port %d counts as free while UDP holds it", port)
	}
}

func TestFreePort(t *testing.T) {
	if port := FreePort(t); port <= 0 {
		t.Errorf("port = %d", port)
	}
}
