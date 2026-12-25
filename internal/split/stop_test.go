package split

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeProc is a service process for StopService: which steps end it.
type fakeProc struct {
	mu    sync.Mutex
	alive bool
	// onQuit, onTerm, onKill: whether that step ends the process.
	onQuit, onTerm, onKill bool
	calls                  []string
}

func (p *fakeProc) step(name string, ends bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, name)
	if ends {
		p.alive = false
	}
}

func (p *fakeProc) steps() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

const fakePID = 4242

func useFakeProc(t *testing.T, p *fakeProc) {
	t.Helper()
	old := procOps
	procOps.alive = func(pid int) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return pid == fakePID && p.alive
	}
	procOps.terminate = func(int) error { p.step("term", p.onTerm); return nil }
	procOps.kill = func(int) error { p.step("kill", p.onKill); return nil }
	procOps.pin = nil
	procOps.poll = 5 * time.Millisecond
	procOps.terminateIsKill = false
	t.Cleanup(func() { procOps = old })
}

func fastStop(p *fakeProc) StopOptions {
	return StopOptions{
		Quit:     func() error { p.step("quit", p.onQuit); return nil },
		Graceful: 50 * time.Millisecond, Term: 50 * time.Millisecond, Kill: 50 * time.Millisecond,
		Logf: func(string, ...any) {},
	}
}

func TestStopServiceSteps(t *testing.T) {
	cases := []struct {
		name string
		p    *fakeProc
		want []string
		err  bool
	}{
		{"quits when asked", &fakeProc{alive: true, onQuit: true, onTerm: true, onKill: true}, []string{"quit"}, false},
		{"ignores the quit", &fakeProc{alive: true, onTerm: true, onKill: true}, []string{"quit", "term"}, false},
		{"ignores the signal", &fakeProc{alive: true, onKill: true}, []string{"quit", "term", "kill"}, false},
		{"never ends", &fakeProc{alive: true}, []string{"quit", "term", "kill"}, true},
		{"already gone", &fakeProc{alive: false}, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.p
			useFakeProc(t, p)
			start := time.Now()
			err := StopService(fakePID, fastStop(p))
			if took := time.Since(start); took > 2*time.Second {
				t.Fatalf("took %s: the waits are not bounded", took)
			}
			if got := p.steps(); !slices.Equal(got, tc.want) {
				t.Fatalf("steps %v, want %v", got, tc.want)
			}
			if tc.err != (err != nil) {
				t.Fatalf("err %v, want error %v", err, tc.err)
			}
			if tc.err && !errors.Is(err, ErrServiceStuck) {
				t.Fatalf("err %v, want ErrServiceStuck", err)
			}
		})
	}
}

// procs are processes by pid, true while they run, for Services.
type procs struct {
	runs    map[int]bool
	pinned  map[int]int // pid -> releases still due
	stuck   int
	stopped []int
	reused  int // goes to another process as one is stopped
	owner   map[int]int
}

func useProcs(t *testing.T, pids ...int) *procs {
	useFakeProc(t, &fakeProc{}) // which puts procOps back
	p := &procs{runs: map[int]bool{}, pinned: map[int]int{}, owner: map[int]int{}}
	for _, pid := range pids {
		p.runs[pid] = true
	}
	procOps.alive = func(pid int) bool { return p.runs[pid] }
	end := func(pid int) error {
		p.stopped = append(p.stopped, pid)
		p.runs[pid] = pid == p.stuck
		p.owner[p.reused]++
		return nil
	}
	procOps.terminate, procOps.kill = end, end
	procOps.pin = func(pid int) (func() bool, func()) {
		p.pinned[pid]++
		owner := p.owner[pid]
		return func() bool { return p.runs[pid] && p.owner[pid] == owner }, func() { p.pinned[pid]-- }
	}
	return p
}

// What a window knows of the services is ended while it runs, and only then what
// they left is cleared: it may be the core of one that is not known.
func TestServicesEnd(t *testing.T) {
	const first, second, stranger = 100, 200, 300
	short := StopOptions{Graceful: 20 * time.Millisecond, Term: 20 * time.Millisecond, Kill: 20 * time.Millisecond, Logf: func(string, ...any) {}}
	for _, tc := range []struct {
		name    string
		then    func(p *procs, l *Services) // after the first was known
		stopped []int
		cleared bool
		fails   bool
	}{
		{"does not answer", func(*procs, *Services) {}, []int{first}, true, false},
		{"ended by itself", func(p *procs, _ *Services) { p.runs[first] = false }, nil, false, false},
		{"another took over, not known", func(p *procs, _ *Services) { p.runs[first] = false; p.runs[stranger] = true }, nil, false, false},
		{"another took over, started here or refusing", func(p *procs, l *Services) {
			p.runs[first] = false
			p.runs[second] = true
			l.Know(second)
			l.Know(second)
		}, []int{second}, true, false},
		{"it hangs, and one started here waits for it", func(p *procs, l *Services) { p.runs[second] = true; l.Know(second) }, []int{first, second}, true, false},
		{"the other ends meanwhile, its pid another's", func(p *procs, l *Services) {
			p.runs[second] = true
			l.Know(second)
			p.reused = second
		}, []int{first}, true, false},
		{"does not end", func(p *procs, _ *Services) { p.stuck = first }, []int{first, first}, false, true},
		{"another copy, which is kept", func(_ *procs, l *Services) { l.KeepOthers = true }, nil, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := useProcs(t, first)
			var l Services
			l.Know(0)
			l.Know(os.Getpid())
			l.Know(first)
			tc.then(p, &l)
			cleared := false
			err := l.End(short, 0, func() { cleared = true })
			if (err != nil) != tc.fails || cleared != tc.cleared || !slices.Equal(p.stopped, tc.stopped) {
				t.Errorf("End = %v, ended %v, cleared %v", err, p.stopped, cleared)
			}
			for pid, n := range p.pinned {
				if want := len(slices.DeleteFunc([]int{pid}, func(int) bool { return !p.runs[pid] || pid == p.reused })); n != want && pid != os.Getpid() {
					t.Errorf("%d is held %d times, want %d", pid, n, want)
				}
			}
		})
	}
}

// TestRestartRun: the service connected to is asked to quit, no other is, then
// made to end; what it left is cleared once it did, and only then.
func TestRestartRun(t *testing.T) {
	const connected, other = 100, 200
	for _, tc := range []struct {
		name           string
		conn           int
		old            bool
		quits          bool // when asked
		stuck, unasked bool
		stopped        []int // by a signal
		cleared        bool
	}{
		{name: "old, quits", conn: connected, old: true, quits: true, stopped: []int{other}, cleared: true},
		{name: "old, does not", conn: connected, old: true, stopped: []int{connected, other}, cleared: true},
		{name: "old, never ends", conn: connected, old: true, stuck: true, stopped: []int{connected, connected}},
		{name: "refused by it", old: true, unasked: true, stopped: []int{connected, other}, cleared: true},
		{name: "does not answer", unasked: true, stopped: []int{connected, other}, cleared: true},
		{name: "answers by now", conn: connected, unasked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := useProcs(t, connected, other)
			if tc.stuck {
				p.stuck = connected
			}
			asked, cleared := 0, false
			var r *Restart
			r = &Restart{
				Connected: func() int { return tc.conn },
				Stop: StopOptions{Graceful: 20 * time.Millisecond, Term: 20 * time.Millisecond, Kill: 20 * time.Millisecond, Logf: func(string, ...any) {},
					Quit: func() error {
						asked++
						if !r.Ending() || !r.Due() {
							t.Error("the client may connect, or the window quit with the service")
						}
						if err := r.Run(true); err != nil || asked != 1 { // a second click
							t.Errorf("twice at once: %v", err)
						}
						if r.Done(); !r.Due() { // a call that was under way reached the old one
							t.Error("connected to the old one, whose quitting ends the window")
						}
						if tc.quits {
							p.runs[connected] = false
						}
						return nil
					}},
				Cleanup: func() { cleared = true },
			}
			r.Services.Know(connected)
			r.Services.Know(other)
			err := r.Run(tc.old)
			if (err != nil) != tc.stuck || !slices.Equal(p.stopped, tc.stopped) || cleared != tc.cleared || (asked == 0) != tc.unasked {
				t.Errorf("Run = %v, ended %v, cleared %v, asked %d times", err, p.stopped, cleared, asked)
			}
			if r.Ending() || r.Due() != tc.cleared {
				t.Errorf("afterwards: ending %v, due %v", r.Ending(), r.Due())
			}
			if r.Done(); r.Due() {
				t.Error("connected again, and still due")
			}
		})
	}
}

// A failed quit request (the service no longer answers) goes on to the
// signal at once, without waiting the graceful time.
func TestStopServiceQuitFails(t *testing.T) {
	p := &fakeProc{alive: true, onTerm: true}
	useFakeProc(t, p)
	o := fastStop(p)
	o.Graceful = time.Hour
	o.Quit = func() error { p.step("quit", false); return errors.New("connection closed") }
	if err := StopService(fakePID, o); err != nil {
		t.Fatal(err)
	}
	if got := p.steps(); !slices.Equal(got, []string{"quit", "term"}) {
		t.Fatalf("steps %v", got)
	}
}

// The update restart: the old service is ended, then the leftovers
// cleared, then the new version started, in that order; a service that
// will not end still lets the new version start.
func TestRestartForUpdateOrder(t *testing.T) {
	for _, stuck := range []bool{false, true} {
		t.Run(fmt.Sprintf("stuck=%v", stuck), func(t *testing.T) {
			p := &fakeProc{alive: true, onQuit: !stuck}
			useFakeProc(t, p)
			var order []string
			RestartForUpdate(UpdateRestart{
				PID:  fakePID,
				Stop: fastStop(p),
				Cleanup: func() {
					if procOps.alive(fakePID) != stuck {
						t.Errorf("cleanup ran while the service ran: %v", procOps.alive(fakePID))
					}
					order = append(order, "cleanup")
				},
				Relaunch: func() { order = append(order, "relaunch") },
			})
			if !slices.Equal(order, []string{"cleanup", "relaunch"}) {
				t.Fatalf("order %v", order)
			}
			if got := p.steps(); got[0] != "quit" {
				t.Fatalf("steps %v: the service was not asked to quit first", got)
			}
		})
	}
}

// With no service running (pid 0) the restart only cleans up and starts.
func TestRestartForUpdateNoService(t *testing.T) {
	p := &fakeProc{}
	useFakeProc(t, p)
	n := 0
	RestartForUpdate(UpdateRestart{Stop: fastStop(p), Cleanup: func() { n++ }, Relaunch: func() { n++ }})
	if n != 2 || len(p.steps()) != 0 {
		t.Fatalf("n=%d steps=%v", n, p.steps())
	}
}

// A newer window asks the older service to quit (as 退出 Lanflow does, so
// it restores the system proxy and stops its core) rather than only
// signalling it, and clears the leftovers before the new service starts.
func TestNewerWindowQuitsOlderServiceGracefully(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)
	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.0.0")
	first, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	old := first.Conn().Welcome().PID
	first.Close()

	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.1.0")
	var cleanups atomic.Int32
	noStart := h.noStartWhileReplacing(h.starts.Load())
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.1.0", Start: h.start, Wait: 15 * time.Second,
		Cleanup: func() {
			if Alive(old) {
				t.Errorf("cleanup ran while the old service %d ran", old)
			}
			noStart()
			cleanups.Add(1)
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if Alive(old) || c.Conn().Welcome().Version != "1.1.0" {
		t.Fatalf("the old service %d still runs, or serves: %+v", old, c.Conn().Welcome())
	}
	if n := cleanups.Load(); n != 1 {
		t.Fatalf("cleanup ran %d times, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(h.dir, fmt.Sprintf("quit-%d", old))); err != nil {
		t.Fatalf("the old service was not asked to quit: %v", err)
	}
}

// An older service that ignores the quit request and the signal is
// killed, and the new one still starts, within the bounds.
func TestNewerWindowKillsStuckOlderService(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)
	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.0.0")
	t.Setenv(stubbornEnv, "1")
	first, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	old := first.Conn().Welcome().PID
	first.Close()

	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.1.0")
	t.Setenv(stubbornEnv, "")
	start := time.Now()
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.1.0", Start: h.start, Wait: 15 * time.Second,
		Stop:    StopOptions{Graceful: 300 * time.Millisecond, Term: 300 * time.Millisecond, Kill: 5 * time.Second},
		Cleanup: h.noStartWhileReplacing(h.starts.Load())})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if Alive(old) {
		t.Fatalf("the stuck service %d still runs", old)
	}
	conn := c.Conn()
	if conn == nil {
		t.Fatal("Connect returned a client without a connection")
	}
	if w := conn.Welcome(); w.Version != "1.1.0" {
		t.Fatalf("serves %+v", w)
	}
	if n := h.starts.Load(); n != 2 {
		t.Fatalf("%d services started, want 2 (the old one, then one new)", n)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("took %s", took)
	}
}
