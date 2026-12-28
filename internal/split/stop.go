package split

import (
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"lanflow/internal/i18n"
)

// Ending the service process before another version starts: an update
// that restarts the app (RestartForUpdate), or a window that finds an
// older service still running (Connect). The old service must be gone,
// with its core, its decryption process and its ports, before the new
// one starts: otherwise the new service finds the single-instance lock or
// the mixed port taken, or adopts the old core.

// StopOptions bound each step of StopService. Zero durations take the
// defaults.
type StopOptions struct {
	// Quit asks the service to quit as 退出 Lanflow does (QuitService over the
	// local interface): it restores the system proxy and DNS, stops the
	// decryption process and the core. nil skips this step.
	Quit func() error
	// Graceful is how long to wait for the service to exit after Quit
	// (default 25 s: Shutdown gives the core 10 s, the decryption process
	// 5 s).
	Graceful time.Duration
	// Term is how long to wait after Terminate (default 22 s: a signalled
	// service waits 5 s for its quit, then up to 15 s for the cleanup).
	Term time.Duration
	// Kill is how long to wait after Kill (default 5 s).
	Kill time.Duration
	// Logf logs each step (default log.Printf).
	Logf func(format string, args ...any)
}

func (o *StopOptions) defaults() {
	if o.Graceful == 0 {
		o.Graceful = 25 * time.Second
	}
	if o.Term == 0 {
		o.Term = 22 * time.Second
	}
	if o.Kill == 0 {
		o.Kill = 5 * time.Second
	}
	if o.Logf == nil {
		o.Logf = log.Printf
	}
}

// procOps are the process calls of StopService; tests replace them.
//
// pin ties the pid to the process it names now: StopService works on a
// pid the service reported itself and may take close to a minute, long
// enough for the service to exit and the number to go to another process
// of the user, which Terminate or Kill would then end. same reports
// whether pid is still that process; release frees what pin holds. On
// Windows pin keeps a handle open, which also keeps the system from
// reusing the pid; on macOS and Linux same compares the process's start
// time. nil skips the check.
var procOps = struct {
	alive           func(pid int) bool
	terminate       func(pid int) error
	kill            func(pid int) error
	pin             func(pid int) (same func() bool, release func())
	poll            time.Duration
	terminateIsKill bool
}{Alive, Terminate, Kill, pinProcess, 100 * time.Millisecond, terminateIsKill}

// ErrServiceStuck: the service process outlived every step of StopService.
var ErrServiceStuck = i18n.Error("旧的 Lanflow 后台服务没有退出")

// StopService ends the service process pid and waits until it is gone:
// first politely (o.Quit), then Terminate (SIGTERM: the service still
// restores the system proxy on the way out; on Windows this already ends
// it), then Kill. Every wait is bounded, so it never hangs; the error
// says the process still runs after all of them.
func StopService(pid int, o StopOptions) error {
	o.defaults()
	if pid <= 0 || !procOps.alive(pid) {
		return nil
	}
	same := func() bool { return true }
	if procOps.pin != nil {
		var release func()
		same, release = procOps.pin(pid)
		defer release()
	}
	// gone: the service ended (either cleanly or its pid was reused).
	gone := func() bool {
		if same() {
			return false
		}
		if procOps.alive(pid) {
			o.Logf("lanflow: the service %d ended (its pid belongs to another process now)", pid)
		} else {
			o.Logf("lanflow: the service %d ended", pid)
		}
		return true
	}
	if o.Quit != nil {
		if err := o.Quit(); err != nil {
			o.Logf("lanflow: ask the service %d to quit: %v", pid, err)
		} else if waitGone(pid, o.Graceful) {
			o.Logf("lanflow: the service %d quit", pid)
			return nil
		} else {
			o.Logf("lanflow: the service %d did not quit in %s; terminating it", pid, o.Graceful)
		}
	}
	if gone() {
		return nil
	}
	termWait := o.Term
	if procOps.terminateIsKill {
		termWait = o.Kill
	}
	if err := procOps.terminate(pid); err != nil && procOps.alive(pid) {
		o.Logf("lanflow: terminate the service %d: %v", pid, err)
	} else if waitGone(pid, termWait) {
		o.Logf("lanflow: the service %d ended", pid)
		return nil
	} else if procOps.terminateIsKill {
		return ErrServiceStuck
	} else {
		o.Logf("lanflow: the service %d did not end in %s; killing it", pid, termWait)
	}
	if gone() {
		return nil
	}
	if err := procOps.kill(pid); err != nil && procOps.alive(pid) {
		return fmt.Errorf("%w: %v", ErrServiceStuck, err)
	}
	if !waitGone(pid, o.Kill) {
		return ErrServiceStuck
	}
	o.Logf("lanflow: the service %d was killed", pid)
	return nil
}

// Services are the service processes a window knows: those it was connected to,
// started, or was refused by. One may have ended since, and its pid gone to
// another process, which End leaves alone.
type Services struct {
	// KeepOthers: leave a service another executable runs alone
	// (ConnectOptions.KeepOthers).
	KeepOthers bool

	mu    sync.Mutex
	known []knownService
}

type knownService struct {
	pid     int
	same    func() bool
	release func()
}

func (k knownService) runs() bool { return k.same() && procOps.alive(k.pid) }

// Know notes pid, of a service that runs now.
func (l *Services) Know(pid int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget()
	if pid <= 0 || pid == os.Getpid() || slices.ContainsFunc(l.known, func(k knownService) bool { return k.pid == pid }) {
		return
	}
	k := knownService{pid, func() bool { return true }, func() {}}
	if procOps.pin != nil {
		k.same, k.release = procOps.pin(pid)
	}
	l.known = append(l.known, k)
}

// forget drops those that ended. Under the lock.
func (l *Services) forget() {
	l.known = slices.DeleteFunc(l.known, func(k knownService) bool {
		if k.runs() {
			return false
		}
		k.release()
		return true
	})
}

// End ends those that still run (StopService), asking only the service asks to
// quit (0 for none), then has cleanup clear what they left. When none ran it does
// not: a service that is not known may hold the lock, whose core that would stop.
// The next service clears what is left of one that ended by itself.
func (l *Services) End(o StopOptions, asks int, cleanup func()) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.forget()
	if len(l.known) == 0 {
		return nil
	}
	for _, k := range l.known {
		if l.KeepOthers {
			if err := otherCopy(k.pid, nil); err != nil {
				return err
			}
		}
	}
	for _, k := range l.known {
		if !k.runs() {
			continue // it ended while another was being ended
		}
		so := o
		if k.pid != asks {
			so.Quit = nil
		}
		if err := StopService(k.pid, so); err != nil {
			return err
		}
	}
	l.forget()
	cleanup()
	return nil
}

// Restart ends the services a window knows, for the client to start another in
// their place (ConnectOptions.Start): one that does not answer, or one of
// another version.
type Restart struct {
	Services Services
	// Connected is the pid of the service the window is connected to, 0 for
	// none: that one is asked to quit first (Stop.Quit).
	Connected func() int
	Stop      StopOptions
	Cleanup   func() // Services.End

	ending atomic.Bool
	due    atomic.Bool // the old one ended, and no other is connected to yet
}

// Run ends them. old says that the one connected to is meant too; otherwise it
// answers by now, and is left alone. A second call while one is at work does
// nothing.
func (r *Restart) Run(old bool) error {
	if !r.ending.CompareAndSwap(false, true) {
		return nil
	}
	defer r.ending.Store(false)
	pid := r.Connected()
	if pid != 0 && !old {
		return nil
	}
	r.Services.Know(pid)
	err := r.Services.End(r.Stop, pid, r.Cleanup)
	r.due.Store(err == nil)
	return err
}

// Ending reports whether a service is being ended: nothing is to connect to it,
// or to start another (ConnectOptions.Hold).
func (r *Restart) Ending() bool { return r.ending.Load() }

// Due reports whether another service is to come: that the old one quits does
// not end the window.
func (r *Restart) Due() bool { return r.Ending() || r.due.Load() }

// Done is told that the window is connected again. While the old one is being
// ended it is to that one, which answered after all, and Due stays.
func (r *Restart) Done() { r.due.Store(false) }

// waitGone waits up to d for pid to exit, reporting whether it did.
func waitGone(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for procOps.alive(pid) {
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(procOps.poll)
	}
	return true
}

// UpdateRestart is what RestartForUpdate does, step by step.
type UpdateRestart struct {
	// PID is the service process (0 = none runs).
	PID  int
	Stop StopOptions
	// Cleanup ends what the old service left behind once it is gone: a
	// core it could not stop (the privileged helper's too), decryption
	// processes, and waits for the mixed port (app.StopLeftovers). It
	// must be bounded.
	Cleanup func()
	// Relaunch quits this window process and starts the new version
	// (mygo.App.Relaunch).
	Relaunch func()
}

// RestartForUpdate restarts Lanflow into the version an update just
// installed: the old service is ended (StopService) and what it left
// cleaned up before this window quits and the new version starts. A step
// that fails is logged and the restart goes on: the new version must come
// up, and it checks for leftovers again at start.
func RestartForUpdate(u UpdateRestart) {
	u.Stop.defaults()
	if err := StopService(u.PID, u.Stop); err != nil {
		u.Stop.Logf("lanflow: update restart: %v; restarting anyway", err)
	}
	if u.Cleanup != nil {
		u.Cleanup()
	}
	if u.Relaunch != nil {
		u.Relaunch()
	}
}
