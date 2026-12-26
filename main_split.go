package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/remote"
	"lanflow/internal/applog"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
	"lanflow/internal/split"
	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// The two processes of docs/service-split.md S2.

// ---- the service process ----

// runService is `Lanflow --service`: app.Service, the tray, the global
// shortcuts, the system notifications and the local interface, without a
// window (and without a Dock icon on macOS). It holds the single-instance
// lock; the window processes connect to it and it starts one on demand.
func runService(args split.Args) {
	if !mygo.App.RequestSingleInstanceLock() {
		return // a service runs already; it got our arguments
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	api := backend(i18n.FromSystem(mygo.App.PreferredLanguages()))
	if c, ok := api.(interface{ CatchPanic(where string) }); ok {
		defer c.CatchPanic("main")
	}
	setupLogging(api)
	useNotifications()
	i18n.SetLang(api.Settings().Language)
	view.ApplyAppearance(api.Settings().Appearance) // the tray's panel and menu are here
	view.ApplyTheme(api.UIState().Theme)
	exe := executable()

	box := split.NewNotices(api)
	var srv *rpc.Server
	var bg *view.Background
	var startMu sync.Mutex
	var lastStart time.Time
	var lastStartArg string
	startWindow := func(arg string) error {
		split.AllowForeground(0)
		if srv != nil && srv.SendUI(rpc.UIShow, arg) {
			return nil
		}
		// A window process may be on its way (a double click on the
		// icon or tray): one start per second at most for the same target.
		startMu.Lock()
		if time.Since(lastStart) < time.Second && (arg == "" || arg == lastStartArg) {
			startMu.Unlock()
			return nil
		}
		lastStart = time.Now()
		lastStartArg = arg
		startMu.Unlock()
		split.AllowForeground(0)
		bg.ExpectWindow() // before it can say where it is
		err := split.StartWindow(exe, arg)
		if err != nil {
			log.Printf("lanflow: start the window: %v", err)
			bg.NoWindow()
		}
		return err
	}
	showWindow := func(arg string) { _ = startWindow(arg) }
	var confirmed, signaled, confirmingQuit atomic.Bool
	quitNow := func() {
		confirmed.Store(true)
		mygo.App.Quit()
	}
	bg = view.NewBackground(box, view.BackgroundOptions{
		Mac:        runtime.GOOS == "darwin",
		ShowWindow: showWindow,
		ToggleWindow: func() {
			split.AllowForeground(0)
			if srv == nil || !srv.SendUI(rpc.UIToggle, "") {
				showWindow("")
			}
		},
		Quit: func() {
			split.AllowForeground(0)
			mygo.App.Quit()
		},
		Settings: func(set model.Settings) { queueAutostart(exe, set.OpenAtLogin, set.RunAsAdmin) },
	})
	box.OnNew = bg.SystemNotice
	offNotices := api.OnChange(func(t app.Topic) {
		if t == app.TopicNotice {
			box.Pull()
		}
	})
	if args.OpensWindow(api.Settings().SilentStart) {
		bg.ExpectWindow() // before one can attach, or the system is told anything
	}
	host := &serviceHost{api: api, bg: bg, quit: quitNow}
	host.SetBackground(true) // no window yet
	srv = serveLocalAPI(box, backgroundPrompt(bg), host)
	if srv == nil {
		// Another process serves the endpoint: a single-process Lanflow
		// (an older version). Nothing to do here.
		log.Printf("lanflow: service: the local interface is taken; quitting")
		api.Shutdown()
		return
	}

	mygo.App.OnWindowAllClosed(func() {}) // dialogs only; never quit for them
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		a := split.ParseArgs(args)
		if a.Service || a.Fallback {
			return // the login item while running; a window that gave up on us
		}
		showWindow(firstOf(a.Open, a.Link))
	})
	// Finder, the Dock or Spotlight open the app while only the service
	// runs: LaunchServices activates this process instead of starting the
	// app again. Bring up the window.
	mygo.App.OnActivate(func(bool) {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		showWindow("")
	})
	mygo.App.OnOpenURL(func(u string) { showWindow(u) })
	view.OnNotificationClick(showWindow)
	if w, ok := api.(interface {
		Resumed()
		NetworkChanged()
	}); ok {
		mygo.Power.OnResume(w.Resumed)
		mygo.Network.OnChanged(func(mygo.NetworkStatus) { w.NetworkChanged() })
	}
	var cleanup sync.Once
	var sessionEnding atomic.Bool
	var stopWatcher func()
	finish := func() {
		cleanup.Do(func() {
			if stopWatcher != nil {
				stopWatcher()
			}
			if srv != nil {
				if sessionEnding.Load() {
					go srv.SendUI(rpc.UIQuit, "")
				} else {
					srv.SendUI(rpc.UIQuit, "")
				}
			}
			offNotices()
			if srv != nil {
				_ = srv.Close()
			}
			bg.Close()
			api.Shutdown()
		})
	}
	boundFinish := func() {
		// finish runs once: when the quit got stuck inside it, this call
		// waits on that one, so it is bounded too. Restoring the proxy
		// and stopping the core take well under finishWatchdog.
		done := make(chan struct{})
		go func() { finish(); close(done) }()
		select {
		case <-done:
		case <-time.After(finishWatchdog):
			log.Printf("lanflow: service: cleanup did not finish in %s; exiting without it", finishWatchdog)
		}
	}
	triggerQuit := func() {
		signaled.Store(true)
		mygo.App.Quit()
		// The main thread may be stuck (a system prompt): restore the
		// proxy and go anyway.
		time.Sleep(quitWatchdog)
		log.Printf("lanflow: service: quit did not finish in %s; exiting", quitWatchdog)
		boundFinish()
		os.Exit(0)
	}
	stopWatcher = startExitWatcher(triggerQuit, func() {
		sessionEnding.Store(true)
		signaled.Store(true)
		boundFinish()
	})
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigs
		triggerQuit()
	}()
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding {
			sessionEnding.Store(true)
			return
		}
		if confirmed.Load() || signaled.Load() {
			return
		}
		// 退出 Lanflow from the tray (docs/design.md §6.4): open the window and
		// confirm there while the system proxy is on (falling back to a native
		// dialog only if starting the window fails).
		e.PreventDefault()
		split.AllowForeground(0)
		if srv.SendUI(rpc.UIAskQuit, "") {
			return // the window calls QuitService when the user agrees
		}
		if !api.Status().SystemProxy {
			quitNow()
			return
		}
		if err := startWindow(view.OpenQuit); err == nil {
			return
		}
		if !confirmingQuit.CompareAndSwap(false, true) {
			if !split.FocusDialog() {
				mygo.App.Focus()
			}
			return
		}
		go func() {
			defer confirmingQuit.Store(false)
			if bg.ConfirmQuit() {
				quitNow()
			}
		}()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { finish() })
	mygo.App.WhenReady(func() {
		armCrashOutput(api)
		// LaunchServices can promote the service of this regular app
		// bundle while AppKit finishes launching. Reapply after launch,
		// when the native application is ready, so only the UI owns a
		// Dock icon.
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		bg.Start()
		// What the service raised while it was made, before anyone listened:
		// OnChange above does not say so. Not earlier, as a notification
		// needs the running app.
		box.Pull()
		registerURLScheme()
		dropLegacyInstallEntry()
		if args.Login && !api.Settings().SilentStart {
			showWindow("") // started at login: the window too, as before the split
		} else if args.Open != "" || args.Link != "" {
			showWindow(firstOf(args.Open, args.Link))
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// serviceHost is the service process's side of the window ops (rpc.Host).
type serviceHost struct {
	api  app.API
	bg   *view.Background
	quit func()
}

func (*serviceHost) Split() bool       { return true }
func (*serviceHost) ShowWindow(string) {}
func (h *serviceHost) Quit()           { h.quit() }
func (h *serviceHost) SetShortcut(action, acc string) error {
	return h.bg.SetShortcut(action, acc)
}

// TrayDark is what the window's settings page asks (rpc.TrayHost).
func (h *serviceHost) TrayDark() (dark, known bool) { return h.bg.TrayDark() }

// SetFront is told whether the window is in front (rpc.FrontHost).
func (h *serviceHost) SetFront(front bool) { h.bg.SetFront(front) }

// WindowAttached and WindowGone are told of the window (rpc.FrontHost).
func (h *serviceHost) WindowAttached() { h.bg.WindowAttached() }
func (h *serviceHost) WindowGone()     { h.bg.WindowGone() }

// SetBackground paces the service's streams by the window: slow while no
// window is open or it is hidden (app.Service.SetBackground).
func (h *serviceHost) SetBackground(hidden bool) {
	if b, ok := h.api.(interface{ SetBackground(bool) }); ok {
		b.SetBackground(hidden)
	}
}

// backgroundPrompt asks for agents' consent through the tray and a
// system notification (view.Background.AskAgentConsent).
func backgroundPrompt(bg *view.Background) rpc.PromptFunc {
	return func(ctx context.Context, c rpc.Consent) (rpc.Answer, error) {
		ch := make(chan string, 1)
		withdraw := bg.AskAgentConsent(view.AgentConsent{Client: c.Client, Agent: c.Agent, Kind: string(c.Kind), Summary: c.Summary},
			func(a string) { ch <- a })
		select {
		case a := <-ch:
			return rpc.Answer(a), nil
		case <-ctx.Done():
			withdraw()
			return "", ctx.Err()
		}
	}
}

// ---- the window process ----

// runWindow is a plain launch: the window, over the local interface of
// the service process, which it starts when needed. Closing the window
// ends this process; the service, the core and the connections stay.
func runWindow(args split.Args) {
	// The macOS bundle starts as LSUIElement so a service launch never
	// gets a second Dock icon. Only the attached window becomes regular.
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	exe := executable()
	own := split.ThisProgram(exe)
	o := app.DefaultOptions("Lanflow")
	version := mygo.App.Version()
	if err := os.MkdirAll(o.LogDir, 0o700); err == nil {
		if el := applog.OpenErrors(o.LogDir, version); el != nil {
			defer el.CatchPanic("window")
		}
		uiLogPath := filepath.Join(o.LogDir, "lanflow-ui.log")
		if st, err := os.Stat(uiLogPath); err == nil && st.Size() >= 1<<20 {
			_ = applog.Rotate(uiLogPath)
		}
		if f, err := os.OpenFile(uiLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			defer f.Close()
			log.SetOutput(f)
		}
	}
	useNotifications()

	var (
		shell           *view.Shell
		shellMu         sync.Mutex
		pendingOpen     []string // asked for before the window existed
		pendingAskQuit  bool     // tray quit asked before the window existed
		serviceQuitting atomic.Bool
		updating        atomic.Bool // restarting into an installed update
		closingWindow   atomic.Bool
		quitting        atomic.Bool
		signaled        atomic.Bool
	)
	withShell := func(fn func(*view.Shell)) {
		shellMu.Lock()
		s := shell
		shellMu.Unlock()
		if s != nil {
			fn(s)
		}
	}
	var client interface {
		QuitService() error
		Status() model.Status
	}
	var detachFn atomic.Pointer[func()] // DetachUI, once connected
	detach := func() {
		if fn := detachFn.Load(); fn != nil {
			(*fn)()
		}
	}
	// leaving: this window process is on its way out while the service
	// stays (the window was closed, a signal).
	leaving := func() bool {
		return closingWindow.Load() || signaled.Load() || (quitting.Load() && !serviceQuitting.Load())
	}
	// handOff passes a request for the window to a new window process
	// when this one is leaving: the service forgets this one first, so the
	// new one becomes the window.
	handOff := func(arg string) {
		go func() {
			detach()
			split.AllowForeground(0)
			if err := split.StartWindow(exe, arg); err != nil {
				log.Printf("lanflow: start the window: %v", err)
			}
		}()
	}
	quitAll := func() {
		go func() {
			withShell(func(s *view.Shell) { s.CommitUndo() }) // the service carries them out
			serviceQuitting.Store(true)
			if client != nil {
				if err := client.QuitService(); err != nil {
					log.Printf("lanflow: quit the service: %v", err)
				}
			}
			quitting.Store(true)
			mygo.App.Quit()
		}()
	}
	askQuitAll := func() {
		shellMu.Lock()
		s := shell
		if s == nil {
			pendingAskQuit = true
			shellMu.Unlock()
			return
		}
		shellMu.Unlock()
		if !s.NeedsQuitConfirm() {
			quitAll()
			return
		}
		s.AskQuit(quitAll)
		s.ShowWindow()
	}
	open := func(arg string) {
		if arg == view.OpenQuit {
			askQuitAll()
			return
		}
		shellMu.Lock()
		s := shell
		if s == nil {
			pendingOpen = append(pendingOpen, arg)
		}
		shellMu.Unlock()
		if s != nil {
			s.ShowWindow()
			s.Open(arg)
		}
	}
	var connected atomic.Pointer[remote.Client]
	// How this window has another service take the place of the one that runs.
	restart := split.Restart{
		Services: split.Services{KeepOthers: keepOthers()},
		Connected: func() int {
			if c := connected.Load(); c != nil {
				if conn := c.Conn(); conn != nil {
					return conn.Welcome().PID
				}
			}
			return 0
		},
		Stop:    split.StopOptions{Quit: func() error { return connected.Load().QuitService() }},
		Cleanup: func() { stopLeftovers(app.LeftoverOptions{DataDir: o.DataDir}) },
	}
	onUI := func(c rpc.UICommand) {
		switch c.Cmd {
		case rpc.UIShow:
			if leaving() {
				handOff(c.Arg)
				return
			}
			open(c.Arg)
		case rpc.UIToggle:
			if leaving() {
				handOff("")
				return
			}
			withShell(func(s *view.Shell) { s.ToggleWindow() })
		case rpc.UIAskQuit:
			if leaving() {
				if serviceQuitting.Load() || signaled.Load() {
					return
				}
				if client == nil || !client.Status().SystemProxy {
					quitAll()
					return
				}
				handOff(view.OpenQuit)
				return
			}
			askQuitAll()
		case rpc.UIQuit:
			if restart.Due() || updating.Load() {
				return // the old service of a restart; this window quits itself
			}
			serviceQuitting.Store(true)
			quitting.Store(true)
			mygo.App.Quit()
		}
	}
	var openNew func(program string) // set below, before there is a shell
	startService := func() error {
		pid, err := split.StartService(exe, false)
		if err == nil {
			restart.Services.Know(pid)
		}
		return err
	}
	// tellVersion compares the window with the service pid of version sv, which
	// it is connected to or refused by.
	tellVersion := func(pid int, sv string, refused bool) {
		withShell(func(s *view.Shell) {
			program, same := own.OfService(pid)
			v := view.ServiceVersion{Service: sv, Window: version, Refused: refused, Replaced: same}
			if program != "" {
				v.Open = func() { openNew(program) }
			}
			s.ServiceVersion(v)
		})
	}
	knowService := func() {
		if c := connected.Load(); c != nil {
			if conn := c.Conn(); conn != nil {
				w := conn.Welcome()
				restart.Services.Know(w.PID)
				if w.Version != version {
					log.Printf("lanflow: the service is version %s, the window %s", w.Version, version)
				}
				tellVersion(w.PID, w.Version, false)
			}
		}
	}
	var needsReplace func(int) bool
	if runtime.GOOS == "windows" && isElevated() {
		needsReplace = func(pid int) bool {
			elev, err := split.ProcessElevated(pid)
			return err == nil && !elev
		}
	}
	cl, res, err := split.Connect(context.Background(), split.ConnectOptions{
		DataDir: o.DataDir, Version: version, Attach: firstOf(args.Open, args.Link),
		Start: startService, OnUI: onUI, NeedsReplace: needsReplace, KeepOthers: keepOthers(),
		// An older service was ended (an update while it ran): clear what
		// it left before the new one starts.
		Cleanup: func() { stopLeftovers(app.LeftoverOptions{DataDir: o.DataDir}) },
		Hold:    func() bool { return serviceQuitting.Load() || restart.Ending() },
		OnState: func(up bool, err error) {
			if !up && serviceQuitting.Load() {
				return
			}
			if up {
				restart.Done()
			}
			withShell(func(s *view.Shell) { s.ServiceConnection(up) })
			if up {
				knowService()
			}
		},
		OnRefused: func(pid int, version string) {
			if restart.Ending() {
				return // which is why
			}
			restart.Services.Know(pid)
			tellVersion(pid, version, true)
		},
	})
	var other *split.OtherCopyError
	switch {
	case errors.As(err, &other):
		// It started after otherCopyRuns looked. Not the single process
		// below either: that would share its data directory.
		i18n.SetLang(i18n.FromSystem(mygo.App.PreferredLanguages()))
		showError(other.Error())
		return
	case errors.Is(err, split.ErrNotSplit), err == nil && res.Forwarded:
		return // another window shows instead
	case errors.Is(err, split.ErrOldService):
		i18n.SetLang(i18n.FromSystem(mygo.App.PreferredLanguages()))
		showError(split.OldServiceText())
		return
	case err != nil:
		// The service would not come up: run everything here instead,
		// rather than show nothing. A service that runs but does not
		// answer keeps the lock: then say so (FallbackFlag keeps it from
		// starting yet another window for us).
		log.Printf("lanflow: no service (%v); running as one process", err)
		os.Args = append(os.Args, split.FallbackFlag)
		if !mygo.App.RequestSingleInstanceLock() {
			i18n.SetLang(i18n.FromSystem(mygo.App.PreferredLanguages()))
			showError(split.NoServiceText(err))
			return
		}
		if err := otherCopyRuns(o.DataDir); err != nil { // it may have started meanwhile
			i18n.SetLang(i18n.FromSystem(mygo.App.PreferredLanguages()))
			showError(err.Error())
			return
		}
		runSingle(true)
		return
	}
	client = cl
	connected.Store(cl)
	knowService() // that it runs; the window is told once it is there
	detachUI := func() { _ = cl.DetachUI() }
	detachFn.Store(&detachUI)
	i18n.SetLang(cl.Settings().Language)
	view.ApplyLanguage(cl.Settings().Language)
	view.ApplyAppearance(cl.Settings().Appearance)
	view.ApplyTheme(cl.UIState().Theme)
	settings.SetMenuBarDark(cl.TrayDark) // the tray is in the service
	sh := view.New(cl, view.Options{
		Mac:         runtime.GOOS == "darwin",
		Windows:     runtime.GOOS == "windows",
		Linux:       runtime.GOOS == "linux",
		Elevated:    isElevated(),
		Remote:      true,
		SetShortcut: cl.SetShortcut,
	})
	quitService := func() error {
		sh.CommitUndo() // the service carries them out
		return cl.QuitService()
	}
	// 重新启动 after an update: the old service quits (restoring the
	// system proxy and DNS, stopping the decryption process and the core),
	// is terminated or killed when it does not, what it left is cleared
	// and the mixed port waited for; only then does this window quit and
	// the new version start (split.RestartForUpdate).
	sh.SetRelaunch(func() {
		if !updating.CompareAndSwap(false, true) {
			return
		}
		serviceQuitting.Store(true) // no reconnect, no 已断开 meanwhile
		set := cl.Settings()
		pid := 0
		if c := cl.Conn(); c != nil {
			pid = c.Welcome().PID
		}
		if pid == os.Getpid() {
			pid = 0
		}
		log.Printf("lanflow: update restart: ending the service %d first", pid)
		go split.RestartForUpdate(split.UpdateRestart{
			PID:  pid,
			Stop: split.StopOptions{Quit: quitService},
			Cleanup: func() {
				r := stopLeftovers(app.LeftoverOptions{DataDir: o.DataDir, MixedPort: set.MixedPort, AllowLAN: set.AllowLAN})
				log.Printf("lanflow: update restart: leftovers %+v", r)
			},
			Relaunch: func() {
				quitting.Store(true)
				mygo.App.Relaunch()
			},
		})
	})
	sh.SetRelaunchElevated(func() {
		if !updating.CompareAndSwap(false, true) {
			return
		}
		serviceQuitting.Store(true)
		set := cl.Settings()
		pid := 0
		if c := cl.Conn(); c != nil {
			pid = c.Welcome().PID
		}
		if pid == os.Getpid() {
			pid = 0
		}
		go func() {
			if err := split.RunElevated(exe, split.WaitExitFlag+strconv.Itoa(os.Getpid()), split.NoElevateFlag); err != nil {
				serviceQuitting.Store(false)
				updating.Store(false)
				if !errors.Is(err, split.ErrElevationCanceled) {
					sh.Env().Toast(err.Error(), true)
				}
				return
			}
			log.Printf("lanflow: elevated restart: ending the service %d first", pid)
			split.RestartForUpdate(split.UpdateRestart{
				PID:  pid,
				Stop: split.StopOptions{Quit: quitService},
				Cleanup: func() {
					r := stopLeftovers(app.LeftoverOptions{DataDir: o.DataDir, MixedPort: set.MixedPort, AllowLAN: set.AllowLAN})
					log.Printf("lanflow: elevated restart: leftovers %+v", r)
				},
				Relaunch: func() {
					quitting.Store(true)
					mygo.App.Quit()
				},
			})
		}()
	})
	// 重新启动 on a service that does not answer, 重启 on one of another version:
	// end it, and what it left; the client then starts another (startService).
	sh.SetRestartService(func(old bool) {
		if err := restart.Run(old); err != nil {
			log.Printf("lanflow: restart the service: %v", err)
			sh.Env().Toast(err.Error(), true)
			if cl.Conn() != nil { // it is still there
				sh.ServiceConnection(true)
				knowService()
			}
		}
	})
	// 打开新版本: a window of program takes the place of this one.
	openNew = func(program string) {
		detach() // or the service would send it to this one
		split.AllowForeground(0)
		if err := split.StartWindow(program, ""); err != nil {
			log.Printf("lanflow: start the window: %v", err)
			if _, err := cl.AttachUI(nil, ""); err == nil {
				sh.Attached()
			}
			sh.Env().Toast(err.Error(), true)
			knowService() // and the card, to try again
			return
		}
		closingWindow.Store(true)
		mygo.App.Quit()
	}
	if p := os.Getenv("LANFLOW_PAGE"); p != "" && os.Getenv("LANFLOW_FAKE") == "1" {
		page, arg, _ := strings.Cut(p, ":")
		sh.Env().Navigate(env.Page(page), arg)
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigs
		signaled.Store(true)
		if !serviceQuitting.Load() {
			go detach() // at once: a new window may be asked for meanwhile
		}
		mygo.App.Quit()
		time.Sleep(quitWatchdog) // the main thread may be stuck: leave anyway
		log.Printf("lanflow: window: quit did not finish in %s; exiting", quitWatchdog)
		os.Exit(0)
	}()
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			withShell(func(s *view.Shell) { s.ShowWindow() })
		}
	})
	mygo.App.OnOpenURL(func(u string) { open(u) })
	view.OnNotificationClick(func(arg string) { // the service may get it instead
		if leaving() {
			handOff(arg)
			return
		}
		open(arg)
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		// Closing the window ends this process only; any other quit (⌘Q,
		// the app menu, the tray asking) is 退出 Lanflow and ends the service
		// too, after the usual confirmation.
		if e.SessionEnding || quitting.Load() || closingWindow.Load() || serviceQuitting.Load() || signaled.Load() {
			quitting.Store(true)
			if !e.SessionEnding && !serviceQuitting.Load() {
				go detach() // at once: a new window may be asked for meanwhile
			}
			return
		}
		e.PreventDefault()
		askQuitAll()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if !serviceQuitting.Load() {
			detach()
		}
		// Saving the UI state and the deletions still waiting (3 s at most)
		// go to the service; wait for them a moment, not for a service that
		// does not answer.
		done := make(chan struct{})
		go func() { sh.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			log.Printf("lanflow: window: saving the UI state timed out")
		}
		_ = cl.Close()
	})
	mygo.App.WhenReady(func() {
		if mygo.App.WasOpenedAtLogin() && cl.Settings().SilentStart {
			// A login item that opens the app (macOS SMAppService, the
			// version before the split) started this window process; the
			// service is up now. Starting silently: nothing to show.
			closingWindow.Store(true)
			mygo.App.Quit()
			return
		}
		shellMu.Lock()
		earlyAskQuit := pendingAskQuit || firstOf(args.Open, args.Link) == view.OpenQuit
		for _, a := range pendingOpen {
			if a == view.OpenQuit {
				earlyAskQuit = true
				break
			}
		}
		shellMu.Unlock()
		if earlyAskQuit {
			if !sh.NeedsQuitConfirm() {
				quitAll()
				return
			}
			sh.AskQuit(quitAll)
		}
		win := newMainWindow(sh, false)
		sh.SetCloseWindow(func() {
			closingWindow.Store(true)
			win.Close()
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() || serviceQuitting.Load() {
				return
			}
			if !cl.Settings().CloseToTray {
				// 关闭窗口时退出: quit Lanflow, as in the single process.
				e.PreventDefault()
				mygo.App.Quit()
				return
			}
			closingWindow.Store(true)
			// macOS 关闭窗口时隐藏 Dock 图标
			if runtime.GOOS == "darwin" {
				mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
			}
			detachDone := make(chan struct{})
			go func() {
				detach() // a new window may attach while this one goes
				close(detachDone)
			}()
			select {
			case <-detachDone:
			case <-time.After(150 * time.Millisecond):
			}
			sh.HiddenToTray()
		})
		shellMu.Lock()
		shell = sh
		queued := pendingOpen
		pendingOpen = nil
		askQuit := pendingAskQuit
		pendingAskQuit = false
		shellMu.Unlock()
		if err := sh.RegisterGlobalShortcut(); err != nil {
			log.Printf("lanflow: global shortcut: %v", err)
		}
		sh.RegisterShortcuts() // through the service (Options.SetShortcut)
		sh.CheckUpdatesAtLaunch()
		for _, a := range append([]string{firstOf(args.Open, args.Link)}, queued...) {
			if a == view.OpenQuit {
				askQuit = true
				continue
			}
			sh.Open(a)
		}
		if askQuit {
			askQuitAll()
		} else if earlyAskQuit {
			sh.ShowWindow()
		}
		knowService()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// quitWatchdog is how long a signalled process waits for the normal quit
// before it exits on its own.
const quitWatchdog = 5 * time.Second

// finishWatchdog bounds the service's cleanup after quitWatchdog: Shutdown
// gives the core 10 s to stop.
const finishWatchdog = 15 * time.Second

// showError tells the user why the window cannot open, without a window.
func showError(msg string) {
	mygo.App.WhenReady(func() {
		go func() {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: "Lanflow", Message: msg})
			mygo.App.Quit()
		}()
	})
	_ = mygo.App.Run()
}

// stopLeftovers is app.StopLeftovers; nothing with the fake backend, whose
// data directory is the real service's.
func stopLeftovers(o app.LeftoverOptions) app.LeftoverReport {
	if fakeMode() {
		return app.LeftoverReport{}
	}
	return app.StopLeftovers(o)
}

func executable() string {
	exe, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return exe
}

func firstOf(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}
