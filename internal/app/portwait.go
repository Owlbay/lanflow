package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/fsx"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

const rootStoppedFile = "root-core-stopped"

// The helper can keep running with TUN off. Remember its eventual exit
// across app restarts too, before the next app starts an ordinary core.
func (s *Service) noteRootStopped() {
	now := s.d.now()
	s.mu.Lock()
	s.state.rootStoppedAt = now
	s.mu.Unlock()
	if err := writeRootStopped(s.opt.DataDir, now); err != nil {
		s.alog.Warnf("remember the privileged core's exit: %v", err)
	}
}

func writeRootStopped(dataDir string, when time.Time) error {
	return fsx.WriteFile(filepath.Join(dataDir, rootStoppedFile), []byte(when.Format(time.RFC3339Nano)), 0o600)
}

func readRootStopped(dataDir string, now time.Time) time.Time {
	path := filepath.Join(dataDir, rootStoppedFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}
	}
	when, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil || when.After(now) || now.Sub(when) >= rootTimeWait {
		_ = os.Remove(path)
		return time.Time{}
	}
	return when
}

// helperCoreEnds is how long a core that ends with its helper may hold the
// port after: the helper stops answering first and then gives the core up to
// 2*service.StopGrace. Plus a margin.
const helperCoreEnds = 12 * time.Second

// helperWent notes that the helper is gone, and a core it ran about to be.
func (s *Service) helperWent() {
	d := s.helperCoreEnds
	if d <= 0 {
		d = helperCoreEnds
	}
	s.portOursUntil.Store(time.Now().Add(d).UnixNano())
}

// staysHeld reports whether the port has a listener that is no core of ours:
// one that ends with the helper (helperWent) is waited for.
func (s *Service) staysHeld(ctx context.Context, listening func() bool) bool {
	for listening() {
		if ctx.Err() != nil || time.Now().UnixNano() >= s.portOursUntil.Load() {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	return false
}

var errPortListening = errors.New("proxy port has a listener")

const (
	// portWaitShort bounds the wait when no root core went away lately:
	// the port is unbindable for another reason, which waiting rarely fixes.
	portWaitShort = 4 * time.Second
	// rootTimeWait is how long TIME_WAIT sockets of a root core can keep
	// the port from the user's core: two MSLs (macOS net.inet.tcp.msl is
	// 15 s, measured 30 s in the VM) plus a margin.
	rootTimeWait = 35 * time.Second
)

// portWaitTimeout is how long to wait for the proxy port: the rest of
// rootTimeWait after a root core went away at rootStoppedAt (zero = never),
// and never less than portWaitShort.
func portWaitTimeout(now, rootStoppedAt time.Time) time.Duration {
	if rootStoppedAt.IsZero() {
		return portWaitShort
	}
	if left := rootTimeWait - now.Sub(rootStoppedAt); left > portWaitShort {
		return left
	}
	return portWaitShort
}

// waitTCPPortFree handles a macOS privilege transition: sockets left in
// TIME_WAIT by the root-run TUN core cannot be rebound by the user's core,
// even with SO_REUSEADDR. A successful Stop has already reaped the process;
// killing more processes or merely skipping the bind check cannot help.
// The caller picks timeout (portWaitTimeout). A real listener is still a
// conflict and is reported immediately.
func waitTCPPortFree(ctx context.Context, port int, lan bool, timeout time.Duration) error {
	if runtime.GOOS != "darwin" {
		return errPortListening
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return waitPortRelease(ctx, 50*time.Millisecond,
		func() bool { return tcpPortInUse(port, lan) },
		func() bool { return tcpPortListening(port) })
}

// tcpPortListening reports whether something accepts connections on
// 127.0.0.1:port.
func tcpPortListening(port int) bool {
	d := net.Dialer{Timeout: 200 * time.Millisecond}
	c, err := d.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func waitPortRelease(ctx context.Context, poll time.Duration, busy, listening func() bool) error {
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !busy() {
			return nil
		}
		if listening() {
			return errPortListening
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// waitStartPort also covers a binary switch that reuses runtime.yaml.
// opMu must be held.
func (s *Service) waitStartPort(set model.Settings, helperOK bool, prev model.CoreState) error {
	return s.waitStartPortCtx(s.rootCtx, set, helperOK, prev)
}

// waitStartPortCtx is waitStartPort for a start that can be cancelled.
func (s *Service) waitStartPortCtx(ctx context.Context, set model.Settings, helperOK bool, prev model.CoreState) error {
	if prev != model.CoreRunning && s.d.portInUse(set.MixedPort, set.AllowLAN) {
		// A core of ours the previous run left may hold it (takeover.go).
		s.stopStray()
		if s.foundVPN() { // as one whose core did not answer when the app opened
			if err := s.stopFoundVPNLocked(set); err != nil {
				return err
			}
		}
		busy := s.d.portInUse(set.MixedPort, set.AllowLAN)
		if busy && set.TUN && helperOK && runtime.GOOS == "darwin" {
			// The probe runs as this user; a root core binds over the
			// TIME_WAIT sockets that make it fail, so only a real listener
			// is a conflict. (Should launchLocked fall back to a plain
			// proxy because another TUN runs, the core logs the bind error.)
			if s.d.portListening != nil && s.staysHeld(ctx, func() bool { return s.d.portListening(set.MixedPort) }) {
				return s.portTaken(set.MixedPort)
			}
		} else if busy {
			if s.d.waitPortFree == nil {
				return s.portTaken(set.MixedPort)
			}
			s.mu.Lock()
			timeout := portWaitTimeout(s.d.now(), s.state.rootStoppedAt)
			s.mu.Unlock()
			s.alog.Infof("waiting up to %v for proxy port %d to become reusable", timeout.Round(time.Second), set.MixedPort)
			if timeout > portWaitShort {
				s.Raise(NewNotice(EvPortWait, i18n.T("正在等待端口释放"), ""))
			}
			var err error
			s.staysHeld(ctx, func() bool {
				if err = nil; s.d.portInUse(set.MixedPort, set.AllowLAN) {
					err = s.d.waitPortFree(ctx, set.MixedPort, set.AllowLAN, timeout)
				}
				return errors.Is(err, errPortListening)
			})
			s.Settle(UntilPortFree)
			if errors.Is(err, errPortListening) {
				return s.portTaken(set.MixedPort)
			}
			if err != nil {
				return fmt.Errorf(i18n.T("等待代理端口 %d 释放失败：%v。请稍后重试。"), set.MixedPort, err)
			}
		}
	}
	return nil
}

// SuggestPort returns a mixed port that is free now: the first one after the
// current port that nothing holds and that is none of the other ports set.
func (s *Service) SuggestPort() (int, error) {
	s.mu.RLock()
	cur, lan := s.state.settings.MixedPort, s.state.settings.AllowLAN
	dns := s.state.settings.Advanced.DNSListen
	s.mu.RUnlock()
	taken := append(s.blockedLoopbackPorts(), s.listenerPorts()...)
	if _, p, err := net.SplitHostPort(dns); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			taken = append(taken, n)
		}
	}
	const first, last = 1024, 65535 // below 1024 needs privileges
	for i, p := 0, cur; i < last-first; i++ {
		if p++; p > last || p < first {
			p = first
		}
		if !slices.Contains(taken, p) && !s.d.portInUse(p, lan) {
			return p, nil
		}
	}
	return 0, fmt.Errorf(i18n.T("端口 %d 已被其他程序占用，请换一个端口。"), cur)
}

// listenerPorts returns the ports of the current subscription's own
// listeners, such as those an aggregate subscription opens per node.
func (s *Service) listenerPorts() []int {
	cur, ok := s.d.store.Current()
	if !ok {
		return nil
	}
	data, err := s.d.store.Content(cur.ID)
	if err != nil || !subListenersRe.Match(data) {
		return nil
	}
	var doc struct {
		Listeners []struct {
			Port any `yaml:"port"`
		} `yaml:"listeners"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var ports []int
	for _, l := range doc.Listeners {
		if p, ok := l.Port.(int); ok {
			ports = append(ports, p)
		}
	}
	return ports
}
