// Package netxtest picks ports for the tests that start the real core.
package netxtest

import (
	"net"
	"strconv"
	"testing"
)

// FreePort is a port of 127.0.0.1 that is free right now for both TCP and
// UDP. The core's mixed port listens on both, and gives up the port, with a
// line in its log only, when either is taken. The two are apart: a port the
// system hands out for TCP may be held for UDP by another program or, on
// Windows, be reserved. Windows reserves whole ranges and hands out ports one
// after the other, so asking for a TCP port again and again can stay within
// a range reserved for UDP; every other try lets UDP choose instead.
//
// The port is released before it is returned, so another program may still
// take it before the core does.
func FreePort(t testing.TB) int {
	t.Helper()
	var err error
	for i := range 50 {
		try := tryPort
		if i%2 == 1 {
			try = tryPortUDP
		}
		var port int
		if port, err = try("127.0.0.1:0"); err == nil {
			return port
		}
	}
	t.Fatalf("no port free for both TCP and UDP: %v", err)
	return 0
}

// tryPort listens on addr with TCP and on the port it got with UDP, and
// returns that port when both succeed.
func tryPort(addr string) (int, error) {
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return 0, err
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	pc, err := net.ListenPacket("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	return port, pc.Close()
}

// tryPortUDP is tryPort the other way round: UDP listens on addr, and TCP on
// the port that got.
func tryPortUDP(addr string) (int, error) {
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		return 0, err
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	return port, l.Close()
}
