package split

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// The two processes with the fake backend: this test binary is the window
// process, and starts itself again as a headless service process
// (LANFLOW_SPLIT_TEST_SERVICE=1): the fake, the notice queue and the local
// interface with a host that quits on QuitService, as `Lanflow --service`
// does without the tray.

const serviceEnv = "LANFLOW_SPLIT_TEST_SERVICE"

// stubbornEnv makes the test service ignore QuitService and SIGTERM (a
// service stuck in its cleanup): only Kill ends it.
const stubbornEnv = "LANFLOW_SPLIT_TEST_STUBBORN"

func TestMain(m *testing.M) {
	if os.Getenv(serviceEnv) == "1" {
		runTestService()
		return
	}
	os.Exit(m.Run())
}

type testHost struct {
	once     sync.Once
	quit     chan struct{}
	bg       atomic.Bool
	stubborn bool
}

func (*testHost) Split() bool                 { return true }
func (*testHost) ShowWindow(string)           {}
func (h *testHost) SetBackground(hidden bool) { h.bg.Store(hidden) }
func (h *testHost) Quit() {
	if h.stubborn {
		return
	}
	// Leaves a mark: the service was asked to quit (not only signalled).
	_ = os.WriteFile(filepath.Join(os.Getenv("LANFLOW_SPLIT_TEST_DIR"), fmt.Sprintf("quit-%d", os.Getpid())), nil, 0o600)
	h.once.Do(func() { close(h.quit) })
}
func (*testHost) SetShortcut(string, string) error { return nil }

func runTestService() {
	f := fake.NewInstant()
	box := NewNotices(f)
	h := &testHost{quit: make(chan struct{}), stubborn: os.Getenv(stubbornEnv) == "1"}
	if h.stubborn {
		signal.Ignore(syscall.SIGTERM)
	}
	srv, err := rpc.Start(os.Getenv("LANFLOW_SPLIT_TEST_DIR"), rpc.Options{API: box, Version: os.Getenv("LANFLOW_SPLIT_TEST_VERSION"), Host: h})
	if err != nil {
		os.Exit(3)
	}
	go func() { // the streams of a running core
		for {
			time.Sleep(100 * time.Millisecond)
			f.Tick()
		}
	}()
	<-h.quit
	srv.SendUI(rpc.UIQuit, "")
	time.Sleep(50 * time.Millisecond)
	_ = srv.Close()
	os.Exit(0)
}

type harness struct {
	t    *testing.T
	dir  string
	exe  string
	pids chan int
	// starts counts the services started (start), whoever asked.
	starts atomic.Int32
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp" // unix socket paths are short
	}
	dir, err := os.MkdirTemp(base, "lfs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if runtime.GOOS == "windows" {
		t.Setenv("LANFLOW_SOCKET", `\\.\pipe\lanflow-split-test-`+filepath.Base(dir))
	} else {
		t.Setenv("LANFLOW_SOCKET", filepath.Join(dir, "s.sock"))
	}
	t.Setenv(serviceEnv, "1")
	t.Setenv("LANFLOW_SPLIT_TEST_DIR", dir)
	t.Setenv("LANFLOW_SPLIT_TEST_VERSION", "1.0")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, dir: dir, exe: exe, pids: make(chan int, 16)}
	t.Cleanup(h.killAll)
	return h
}

// start is ConnectOptions.Start: the service process.
func (h *harness) start() error {
	h.starts.Add(1)
	pid, err := Start(h.exe)
	if err == nil {
		h.pids <- pid
	}
	return err
}

// noStartWhileReplacing is a ConnectOptions.Cleanup that fails the test
// when a service was started while the older one was being replaced: the
// client still connected to the older one must not start one as it sees
// that one go (its reconnect loop), or two new services race for the
// socket. base is h.starts before Connect.
func (h *harness) noStartWhileReplacing(base int32) func() {
	return func() {
		if n := h.starts.Load() - base; n != 0 {
			h.t.Errorf("%d service(s) started while the older one was being replaced", n)
		}
	}
}

func (h *harness) killAll() {
	for {
		select {
		case pid := <-h.pids:
			if Alive(pid) {
				_ = Terminate(pid)
			}
		default:
			return
		}
	}
}

type window struct {
	c       *remote.Client
	res     rpc.AttachResult
	cmds    chan rpc.UICommand
	ups     chan bool
	topics  chan app.Topic
	holding atomic.Bool
}

func (h *harness) connect(attach string) (*window, error) {
	w := &window{cmds: make(chan rpc.UICommand, 16), ups: make(chan bool, 16), topics: make(chan app.Topic, 1024)}
	c, res, err := Connect(context.Background(), ConnectOptions{
		DataDir: h.dir, Version: "1.0", Attach: attach, Start: h.start, Wait: 15 * time.Second,
		OnUI:    func(u rpc.UICommand) { w.cmds <- u },
		OnState: func(up bool, _ error) { w.ups <- up },
		Hold:    w.holding.Load,
	})
	if err != nil {
		return nil, err
	}
	w.c, w.res = c, res
	if c != nil {
		h.t.Cleanup(func() { c.Close() })
		c.OnChange(func(t app.Topic) {
			select {
			case w.topics <- t:
			default:
			}
		})
	}
	return w, nil
}

func waitFor[T any](t *testing.T, ch <-chan T, what string, ok func(T) bool) T {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case v := <-ch:
			if ok == nil || ok(v) {
				return v
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestTwoProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)

	// The window finds no service and starts one.
	w, err := h.connect("")
	if err != nil {
		t.Fatal(err)
	}
	if w.res.Forwarded || !w.res.Split || w.res.PID == 0 || !Alive(w.res.PID) {
		t.Fatalf("attach: %+v", w.res)
	}
	if st := w.c.Status(); st.Core != model.CoreRunning {
		t.Fatalf("status over the service: %+v", st)
	}
	waitFor(t, w.topics, "a conns event", func(tp app.Topic) bool { return tp == app.TopicConns })
	if len(w.c.Connections()) == 0 || len(w.c.Logs()) == 0 {
		t.Fatal("lists empty over the service")
	}

	// A second window process is sent to the first one.
	w2, err := h.connect("lanflow://import?url=x")
	if err != nil {
		t.Fatal(err)
	}
	if !w2.res.Forwarded || w2.c != nil && w2.res.PID != w.res.PID {
		t.Fatalf("second window: %+v", w2.res)
	}
	cmd := waitFor(t, w.cmds, "the show command", nil)
	if cmd.Cmd != rpc.UIShow || cmd.Arg != "lanflow://import?url=x" {
		t.Fatalf("command %+v", cmd)
	}

	// The service crashes: the window starts a new one, reconnects and
	// gets every topic again.
	if err := w.c.SetMode(model.ModeGlobal); err != nil {
		t.Fatal(err)
	}
	old := w.res.PID
	if err := Kill(old); err != nil {
		t.Fatal(err)
	}
	waitFor(t, w.ups, "the connection to drop", func(up bool) bool { return !up })
	waitFor(t, w.ups, "the reconnection", func(up bool) bool { return up })
	waitFor(t, w.topics, "a settings refresh", func(tp app.Topic) bool { return tp == app.TopicSettings })
	if st := w.c.Status(); st.Core != model.CoreRunning || st.Mode != model.ModeRule {
		t.Fatalf("after the restart the window shows the new service's state: %+v", st)
	}

	// Closing the window leaves the service, the core and its
	// connections alone.
	conns := len(w.c.Connections())
	if err := w.c.DetachUI(); err != nil {
		t.Fatal(err)
	}
	w.c.Close()
	w3, err := h.connect("")
	if err != nil {
		t.Fatal(err)
	}
	if w3.res.Forwarded {
		t.Fatal("the closed window still counts as the window")
	}
	if st := w3.c.Status(); st.Core != model.CoreRunning || len(w3.c.Connections()) != conns {
		t.Fatalf("after closing the window: %+v, %d connections (want %d)", st, len(w3.c.Connections()), conns)
	}

	// 退出 Lanflow: the service quits, tells the window, and stays down.
	pid := w3.c.Conn().Welcome().PID
	w3.holding.Store(true) // what the window does on UIQuit
	if err := w3.c.QuitService(); err != nil {
		t.Fatal(err)
	}
	cmd = waitFor(t, w3.cmds, "the quit command", nil)
	if cmd.Cmd != rpc.UIQuit {
		t.Fatalf("command %+v", cmd)
	}
	deadline := time.Now().Add(10 * time.Second)
	for Alive(pid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if Alive(pid) {
		t.Fatal("the service did not quit")
	}
	time.Sleep(500 * time.Millisecond)
	if c, err := remote.Dial(context.Background(), remote.Options{DataDir: h.dir, Client: rpc.KindCtl}); err == nil {
		c.Close()
		t.Fatal("a service was started again after 退出 Lanflow")
	}
}

// noticesTest waits for OnNew.
type noticesTest struct{ *Notices }

// told waits until OnNew has all that was taken.
func (n noticesTest) told(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		n.mu.Lock()
		saying := n.saying
		n.mu.Unlock()
		if !saying {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("OnNew was not called with everything")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNotices(t *testing.T) {
	f := fake.NewInstant()
	n := noticesTest{NewNotices(f)}
	now := time.Unix(1000, 0)
	n.now = func() time.Time { return now }
	var shown []app.Notice
	n.OnNew = func(x app.Notice) { shown = append(shown, x) }
	f.PushNotice(app.NewNotice(app.EvConnDown, "crash", ""))
	f.PushNotice(app.NewNotice(app.EvConnRecovered, "hi", ""))
	n.Pull()
	if len(shown) != 2 {
		t.Fatalf("OnNew got %v", shown)
	}
	now = now.Add(5 * time.Minute) // the window opens later
	got := n.TakeNotices()
	if len(got) != 1 || got[0].Event != app.EvConnDown {
		t.Fatalf("kept for the window: %v", got)
	}
	if len(n.TakeNotices()) != 0 || len(shown) != 2 {
		t.Fatal("notices handed out twice")
	}
	f.PushNotice(app.NewNotice(app.EvConnRecovered, "fresh", ""))
	if got := n.TakeNotices(); len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	n.told(t)
	if len(shown) != 3 {
		t.Fatalf("a notice the window asks for first still reaches OnNew: %v", shown)
	}

	// Over before the window opened: only that it is over is left to tell.
	f.PushNotice(app.NewNotice(app.EvConnDown, "crash", ""))
	n.Pull()
	over := app.NewNotice(app.EvConnDown, "", "")
	over.Resolved = true
	f.PushNotice(over)
	n.Pull()
	if !shown[len(shown)-1].Resolved {
		t.Fatalf("OnNew was not told that it is over: %v", shown)
	}
	if got := n.TakeNotices(); len(got) != 1 || !got[0].Resolved {
		t.Fatalf("a notice that is over was kept for the window: %v", got)
	}
}

// heldTake is a service whose first hand-out of notices is held up.
type heldTake struct {
	app.API
	ch    chan []app.Notice
	hold  chan struct{}
	taken chan struct{}
	once  sync.Once
}

func (f *heldTake) TakeNotices() []app.Notice {
	select {
	case ns := <-f.ch:
		f.once.Do(func() {
			close(f.taken)
			<-f.hold
		})
		return ns
	default:
		return nil
	}
}

func overOf(n app.Notice) app.Notice {
	r := app.NewNotice(n.Event, "", "").About(n.Subject)
	r.Resolved = true
	return r
}

// A withdrawal stays behind what it withdraws, whoever takes which.
func TestNoticesInOrder(t *testing.T) {
	f := &heldTake{ch: make(chan []app.Notice, 2), hold: make(chan struct{}), taken: make(chan struct{})}
	n := noticesTest{NewNotices(f)}
	var order []bool
	n.OnNew = func(x app.Notice) { order = append(order, x.Resolved) }
	down := app.NewNotice(app.EvConnDown, "连接已中断", "")
	f.ch <- []app.Notice{down}
	f.ch <- []app.Notice{overOf(down)}
	var wg sync.WaitGroup
	wg.Go(n.Pull)
	<-f.taken
	wg.Go(n.Pull) // has to wait for the first
	time.Sleep(20 * time.Millisecond)
	close(f.hold)
	wg.Wait()
	n.told(t)
	if !slices.Equal(order, []bool{false, true}) {
		t.Errorf("OnNew got them in the order %v", order)
	}
	if st := app.StandingNotices(n.TakeNotices()); len(st) != 0 {
		t.Errorf("the window still shows %+v", st)
	}
}

// OnNew may take long: the window gets its notices, and what is taken
// meanwhile comes after.
func TestNoticesSlowOnNew(t *testing.T) {
	f := fake.NewInstant()
	n := noticesTest{NewNotices(f)}
	hold, called := make(chan struct{}), make(chan struct{}, 2)
	var order []bool
	n.OnNew = func(x app.Notice) {
		called <- struct{}{}
		<-hold
		order = append(order, x.Resolved)
	}
	down := app.NewNotice(app.EvConnDown, "连接已中断", "")
	f.PushNotice(down)
	got := n.TakeNotices() // OnNew is on its way
	if len(got) != 1 || got[0].Event != app.EvConnDown {
		t.Fatalf("got %+v", got)
	}
	<-called
	f.PushNotice(overOf(down))
	n.Pull()
	if got := n.TakeNotices(); len(got) != 1 || !got[0].Resolved {
		t.Fatalf("got %+v", got)
	}
	close(hold)
	n.told(t)
	if !slices.Equal(order, []bool{false, true}) {
		t.Fatalf("OnNew got them in the order %v", order)
	}
}

// While no window is open, a failure that repeats takes one place, and what
// asks for nothing goes before what waits for the user.
func TestNoticesKept(t *testing.T) {
	f := fake.NewInstant()
	n := NewNotices(f)
	push := func(x app.Notice) {
		f.PushNotice(x)
		n.Pull()
	}
	push(app.NewNotice(app.EvSyncPending, "同步需要你确认", ""))
	for i := range 25 {
		x := app.NewNotice(app.EvSubFailed, "更新失败", "")
		x.Count = i + 1
		push(x)
	}
	got := n.TakeNotices()
	if len(got) != 2 || got[0].Event != app.EvSyncPending || got[1].Count != 25 {
		t.Fatalf("got %+v", got)
	}

	push(app.NewNotice(app.EvRecovery, "上次的系统代理没有关闭", ""))
	push(app.NewNotice(app.EvSyncPending, "同步需要你确认", ""))
	for i := range 2 * keepNotices {
		push(app.NewNotice(app.EvSyncLoaded, strconv.Itoa(i), ""))
	}
	if got := n.TakeNotices(); len(got) != keepNotices || got[0].Event != app.EvRecovery || got[1].Event != app.EvSyncPending {
		t.Fatalf("%d notices: %+v", len(got), got)
	}
	push(app.NewNotice(app.EvRecovery, "上次的系统代理没有关闭", ""))
	for i := range 2 * keepNotices {
		push(app.NewNotice(app.EvSubInvalid, "x", "").About(strconv.Itoa(i)))
	}
	if got := n.TakeNotices(); len(got) != keepNotices || got[0].Event != app.EvRecovery {
		t.Fatalf("%d notices: %+v", len(got), got)
	}
}

// Two failures before the window looks come as one, the second. That it is
// new to the window is for Same to say, not for Count.
func TestNoticeNewToWindow(t *testing.T) {
	f := fake.NewInstant()
	n := NewNotices(f)
	x := app.NewNotice(app.EvBackupFailed, "WebDAV 备份失败", "")
	x.Count = 1
	f.PushNotice(x)
	n.Pull()
	x.Count = 2
	f.PushNotice(x)
	n.Pull()
	var have []app.Notice
	got := n.TakeNotices()
	if len(got) != 1 || got[0].Count != 2 || slices.ContainsFunc(have, got[0].Same) {
		t.Fatalf("got %+v", got)
	}
	have = append(have, got...)
	x.Count = 3
	f.PushNotice(x)
	if got := n.TakeNotices(); len(got) != 1 || !slices.ContainsFunc(have, got[0].Same) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseArgs(t *testing.T) {
	a := ParseArgs([]string{"--service", "--login", "--no-elevate", "--wait-exit=1234", "--open=feedback", "clash://install-config?url=x"})
	if !a.Service || !a.Login || !a.NoElevate || a.WaitExit != 1234 || a.Open != "feedback" || a.Link != "clash://install-config?url=x" {
		t.Fatalf("%+v", a)
	}
	if b := ParseArgs([]string{"--wait-exit=bad", "--wait-exit=0"}); b.WaitExit != 0 {
		t.Fatalf("expected invalid/non-positive wait-exit to stay 0: %+v", b)
	}
	t.Setenv("LANFLOW_SINGLE", "")
	dir := t.TempDir()
	if SingleProcess(dir) {
		t.Fatal("single without marker")
	}
	_ = os.WriteFile(filepath.Join(dir, SingleFile), nil, 0o600)
	if !SingleProcess(dir) {
		t.Fatal("marker ignored")
	}
	t.Setenv("LANFLOW_SINGLE", "0")
	if SingleProcess(dir) {
		t.Fatal("LANFLOW_SINGLE=0 should win")
	}
}

func TestProtocolMismatch(t *testing.T) {
	err := error(&rpc.Error{Code: rpc.CodeHandshake, Message: "x", Data: &rpc.ErrorData{Kind: "protocol", PID: 42}})
	if pid, ok := protocolMismatch(err); !ok || pid != 42 {
		t.Fatalf("%d %v", pid, ok)
	}
	if _, ok := protocolMismatch(&rpc.Error{Code: rpc.CodeHandshake}); ok {
		t.Fatal("a handshake error without a pid is not replaceable")
	}
}

// After the service is replaced, the window gets the new service's
// events and snapshots: a change made through another client shows.
func TestEventsAfterServiceRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	h := newHarness(t)
	w, err := h.connect("")
	if err != nil {
		t.Fatal(err)
	}
	if err := Kill(w.res.PID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, w.ups, "the reconnection", func(up bool) bool { return up })
	_ = w.c.Status() // read (and cache) the new service's state
	other, err := remote.Dial(context.Background(), remote.Options{DataDir: h.dir, Client: rpc.KindUI})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for range 3 { // a few rounds: every change must come through
		want := model.ModeDirect
		if w.c.Status().Mode == model.ModeDirect {
			want = model.ModeGlobal
		}
		if err := other.SetMode(want); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for w.c.Status().Mode != want {
			if time.Now().After(deadline) {
				t.Fatalf("the window still shows mode %s after the new service changed it to %s", w.c.Status().Mode, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// A window of a newer version (the app was updated while the service
// ran) ends the older service and starts its own; a window of the same or
// an older version keeps the running one.
func TestNewerWindowReplacesOlderService(t *testing.T) {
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
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.1.0", Start: h.start, Wait: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	w := c.Conn().Welcome()
	c.Close()
	if w.PID == old || Alive(old) {
		t.Fatalf("the 1.0.0 service (pid %d) still serves: %+v", old, w)
	}
	if w.Version != "1.1.0" {
		t.Fatalf("service version %q, want 1.1.0", w.Version)
	}

	// An older window keeps the newer service.
	c, _, err = Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0.0", Start: h.start, Wait: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := c.Conn().Welcome().PID; got != w.PID {
		t.Fatalf("an older window replaced the service: pid %d, want %d", got, w.PID)
	}
}

func TestFocusDialogNoWindow(t *testing.T) {
	if FocusDialog() {
		t.Fatal("FocusDialog() = true when no #32770 dialog belongs to this process")
	}
}

func TestOpensWindow(t *testing.T) {
	for _, tc := range []struct {
		args         string
		loud, silent bool
	}{
		{"--service", true, true}, // a window started it
		{"--service --login", true, false},
		{"--service --login --open=feedback", true, true},
		{"--service --login clash://install-config?url=x", true, true},
	} {
		a := ParseArgs(strings.Fields(tc.args))
		if loud, silent := a.OpensWindow(false), a.OpensWindow(true); loud != tc.loud || silent != tc.silent {
			t.Errorf("%s: %v, silent %v", tc.args, loud, silent)
		}
	}
}

// TestRefusedOnReconnect: a window whose service is gone and which another
// refuses is told of that one, and does not start a service beside it.
func TestRefusedOnReconnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a pipe has no plain listener")
	}
	h := newHarness(t)
	opt := rpc.Options{API: fake.NewInstant(), Version: "1.0", AuditDir: filepath.Join(h.dir, "logs"), Host: &testHost{}}
	srv, err := rpc.Start(h.dir, opt)
	if err != nil {
		t.Fatal(err)
	}
	type service struct {
		pid     int
		version string
	}
	told, holding := make(chan service, 64), atomic.Bool{}
	holding.Store(true)
	c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0", Start: h.start, Hold: holding.Load,
		OnRefused: func(pid int, version string) {
			select {
			case told <- service{pid, version}:
			default:
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = srv.Close()
	addr := rpc.Endpoint(h.dir)
	_ = os.Remove(addr)
	l, err := net.Listen("unix", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var m struct {
				ID json.RawMessage `json:"id"`
			}
			_ = json.Unmarshal(line, &m)
			fmt.Fprintf(c, `{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"x","data":{"kind":"protocol","pid":4242,"version":"2.0"}}}`+"\n", m.ID, rpc.CodeHandshake)
			_ = c.Close()
		}
	}()
	holding.Store(false)
	if got := waitFor(t, told, "the refusal", nil); got != (service{4242, "2.0"}) {
		t.Errorf("told %+v", got)
	}
	if n := h.starts.Load(); n != 0 {
		t.Errorf("%d services started", n)
	}
}

// TestRestartOldService: 重启 with the real processes. One that ignores the quit
// and the signal is killed, and another takes its place; when none can start,
// the window is told that it has no service.
func TestRestartOldService(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	for _, tc := range []struct {
		name             string
		stubborn, broken bool
	}{{"quits", false, false}, {"stuck", true, false}, {"no other starts", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.stubborn {
				t.Setenv(stubbornEnv, "1")
			}
			var broken atomic.Bool
			var client atomic.Pointer[remote.Client]
			ups, cleared := make(chan bool, 16), atomic.Int32{}
			r := &Restart{
				Connected: func() int { return client.Load().Conn().Welcome().PID },
				Stop: StopOptions{Quit: func() error { return client.Load().QuitService() },
					Graceful: time.Second, Term: 300 * time.Millisecond, Logf: t.Logf},
				Cleanup: func() { cleared.Add(1) },
			}
			c, _, err := Connect(context.Background(), ConnectOptions{DataDir: h.dir, Version: "1.0", Wait: 15 * time.Second,
				Start: func() error {
					if broken.Load() {
						return os.ErrNotExist
					}
					return h.start()
				},
				Hold: r.Ending,
				OnState: func(up bool, _ error) {
					if up {
						r.Done()
					}
					ups <- up
				}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			client.Store(c)
			first := c.Conn().Welcome().PID
			broken.Store(tc.broken)
			t.Setenv(stubbornEnv, "")
			if err := r.Run(true); err != nil {
				t.Fatal(err)
			}
			if Alive(first) || cleared.Load() != 1 {
				t.Fatalf("alive %v, cleared %d times", Alive(first), cleared.Load())
			}
			waitFor(t, ups, "the end of the connection", func(up bool) bool { return !up })
			if tc.broken {
				return
			}
			waitFor(t, ups, "the next service", func(up bool) bool { return up })
			if pid := c.Conn().Welcome().PID; pid == first || r.Due() || h.starts.Load() != 2 {
				t.Errorf("pid %d after %d, due %v, %d starts", pid, first, r.Due(), h.starts.Load())
			}
		})
	}
}

// TestProgramOfService: a window is not to open itself for the service's version:
// not when the service's file is the one it runs, but once an update put another
// in its place.
func TestProgramOfService(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, same := ThisProgram(exe).OfService(os.Getpid()); got == "" || !same {
		t.Errorf("its own file: %q, same %v", got, same)
	}
	before := filepath.Join(t.TempDir(), "Lanflow")
	if err := os.WriteFile(before, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, same := ThisProgram(before).OfService(os.Getpid()); got == "" || same {
		t.Errorf("another file: %q, same %v", got, same)
	}
	own := ThisProgram(before)
	same := func() bool {
		fi, err := os.Stat(before)
		if err != nil {
			t.Fatal(err)
		}
		return own.is(fi)
	}
	if !same() {
		t.Error("not itself")
	}
	if err := os.Rename(before, before+".old"); err != nil { // an update
		t.Fatal(err)
	}
	if err := os.WriteFile(before, []byte("new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if same() {
		t.Error("the one put in its place is taken for it")
	}
	if got, same := (Program{}).OfService(0); got != "" || same {
		t.Errorf("no service: %q, %v", got, same)
	}
}
