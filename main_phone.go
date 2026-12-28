package main

import (
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// onPhone is true on iOS and Android, where Lanflow is one process: no
// service split (iOS starts no programs), no single-instance lock, tray,
// global shortcuts, login item, updater or local API for ctl and MCP. The
// core runs in the system VPN (internal/platform/tunnel).
const onPhone = runtime.GOOS == "ios" || runtime.GOOS == "android"

// phoneBackground is the window's own color, which shows until the first
// frame is drawn: the token Bg, light and dark. The launch screens have the
// same two (TestLaunchBackground).
const phoneBackground = "light-dark(#F2F2F4, #111113)"

// runPhone is main on a phone.
func runPhone() {
	mygo.App.SetName("Lanflow")
	mygo.App.SetLanguages(languageTags()...)
	api := backend(i18n.FromSystem(mygo.App.PreferredLanguages()))
	if c, ok := api.(interface{ CatchPanic(where string) }); ok {
		defer c.CatchPanic("main")
	}
	setupLogging(api)
	env.CleanTemp()
	i18n.SetLang(api.Settings().Language)
	view.ApplyLanguage(api.Settings().Language)
	view.ApplyAppearance(api.Settings().Appearance)
	view.ApplyTheme(api.UIState().Theme)
	shell := view.New(api, view.Options{Mobile: true, Headless: runtime.GOOS == "android"})

	// Deep links (lanflow://, clash://install-config) open the import
	// dialog, as on the desktop; registered before Run for the launch URL.
	mygo.App.OnOpenURL(shell.OpenImportLink)
	view.OnNotificationClick(shell.Open)
	// The system may end a phone app in the background at any time and
	// never asks it to quit: frames stop on suspend, so slow the service's
	// streams down and trim caches via shell.SetBackground. The VPN keeps
	// running apart from the app.
	mygo.Power.OnSuspend(func() { shell.SetBackground(true) })
	mygo.Power.OnResume(func() { shell.SetBackground(false) })
	// iOS forgets the appearance chosen in the app once it has dropped the
	// window in the background; the system's increased contrast is read again
	// with it.
	mygo.Power.OnResume(func() { view.ApplyAppearance(api.Settings().Appearance) })
	if runtime.GOOS == "android" {
		// Also as the app first opens in a process that a tile or a widget
		// started, which is no resume.
		mygo.App.OnDidBecomeActive(shell.Shown)
		if w, ok := api.(interface{ AndroidResumed() }); ok {
			mygo.Power.OnResume(w.AndroidResumed)
		}
		if w, ok := api.(interface{ OnOpenPlace(func(app.NoticePlace)) }); ok {
			w.OnOpenPlace(shell.OpenPlace) // a widget or a tile that could not connect
		}
		if w, ok := api.(interface{ NetworkChanged() }); ok {
			var netMu sync.Mutex
			var lastNet mygo.NetworkStatus
			var hasNet bool
			mygo.Network.OnChanged(func(st mygo.NetworkStatus) {
				netMu.Lock()
				same := hasNet && st == lastNet
				lastNet = st
				hasNet = true
				netMu.Unlock()
				if !same {
					w.NetworkChanged()
				}
			})
		}
	} else if w, ok := api.(interface {
		Resumed()
		NetworkChanged()
	}); ok {
		mygo.Power.OnResume(w.Resumed)
		mygo.Network.OnChanged(func(mygo.NetworkStatus) { w.NetworkChanged() })
	}
	mygo.App.WhenReady(func() {
		armCrashOutput(api)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Lanflow",
			Content:         ui.View(shell.View),
			BackgroundColor: phoneBackground,
		})
		shell.Attach(win)
		if runtime.GOOS == "android" {
			go settings.CleanupAndroidUpdateCache()
			shell.CheckUpdatesAtLaunch()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
