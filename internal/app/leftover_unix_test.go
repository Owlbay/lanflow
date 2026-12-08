//go:build !windows

package app

import (
	"os"
	"testing"
	"time"
)

func TestParseEtime(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"00:05":      5 * time.Second,
		"12:34":      12*time.Minute + 34*time.Second,
		"01:02:03":   time.Hour + 2*time.Minute + 3*time.Second,
		"2-01:00:00": 49 * time.Hour,
		"bad":        -1,
		"1:2:3:4":    -1,
		"x-00:01":    -1,
	} {
		got, ok := parseEtime(in)
		if want < 0 {
			if ok {
				t.Errorf("%q parsed as %s", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%q = %s, %v; want %s", in, got, ok, want)
		}
	}
}

func TestParseLsof(t *testing.T) {
	if got := parseLsof([]byte("p4321\ncClashX Meta\nf7\n")); got != "ClashX Meta (PID 4321)" {
		t.Fatalf("%q", got)
	}
	if got := parseLsof(nil); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestParseSS(t *testing.T) {
	sample := []byte(
		"State  Recv-Q Send-Q Local Address:Port Peer Address:Port Process\n" +
			"LISTEN 0      4096   127.0.0.1:8080     0.0.0.0:*         users:((\"nginx\",pid=42,fd=6))\n" +
			"LISTEN 0      4096   127.0.0.1:7890     0.0.0.0:*         users:((\"mihomo\",pid=1234,fd=5))\n" +
			"LISTEN 0      128    [::]:7891          [::]:*            users:((\"Clash Party\",pid=5678,fd=12),(\"Clash Party\",pid=5679,fd=13))\n" +
			"LISTEN 0      128    *:7892             *:*               users:((\"\",pid=999,fd=3))\n" +
			"LISTEN 0      128    127.0.0.1:7893     0.0.0.0:*\n",
	)
	if got := parseSS(sample, 7890); got != "mihomo (PID 1234)" {
		t.Fatalf("7890 = %q", got)
	}
	if got := parseSS(sample, 7891); got != "Clash Party (PID 5678)" {
		t.Fatalf("7891 = %q", got)
	}
	if got := parseSS(sample, 7892); got != "PID 999" {
		t.Fatalf("7892 = %q", got)
	}
	if got := parseSS(sample, 7893); got != "" {
		t.Fatalf("7893 without users = %q", got)
	}
	if got := parseSS(sample, 9999); got != "" {
		t.Fatalf("9999 = %q", got)
	}
	if got := parseSS(nil, 7890); got != "" {
		t.Fatalf("nil = %q", got)
	}
}

// The real check: a process that does not run capture-agent, or started
// after the record, is not taken for one.
func TestIsCaptureAgentReal(t *testing.T) {
	sl := startSleeper(t)
	if isCaptureAgent(sl.pid(), time.Now().Add(time.Hour)) {
		t.Fatal("the test binary was taken for a decryption process")
	}
	if isCaptureAgent(os.Getpid(), time.Now()) {
		t.Fatal("this process was taken for a decryption process")
	}
	agent := startSleeper(t, "capture-agent") // runs `… capture-agent`
	time.Sleep(100 * time.Millisecond)
	if !isCaptureAgent(agent.pid(), time.Now()) {
		t.Fatal("a decryption process was not recognised")
	}
	if isCaptureAgent(agent.pid(), time.Now().Add(-time.Hour)) {
		t.Fatal("a process started after the record (a reused PID) was taken for the recorded one")
	}
}
