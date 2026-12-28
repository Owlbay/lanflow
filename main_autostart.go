package main

import (
	"log"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/egoist/mygo"

	autostartpkg "lanflow/internal/autostart"
)

var migrateLogin sync.Once

// autostart runs applyAutostart on a goroutine of its own, the latest
// setting winning: removing the old login item (SMAppService) and writing
// the launch agent can take a while when macOS shows its 「后台活动」 or
// login item notices, and must never hold up the main thread or the
// service's change listeners.
var autostart struct {
	sync.Mutex
	want    *bool
	busy    bool
	applied bool
	last    bool
}

func queueAutostart(exe string, open bool) {
	autostart.Lock()
	autostart.want = &open
	if autostart.busy {
		autostart.Unlock()
		return
	}
	autostart.busy = true
	autostart.Unlock()
	go func() {
		for {
			autostart.Lock()
			want := autostart.want
			autostart.want = nil
			if want == nil {
				autostart.busy = false
				autostart.Unlock()
				return
			}
			skip := autostart.applied && *want == autostart.last
			autostart.Unlock()
			if skip {
				continue
			}
			if applyAutostart(exe, *want) {
				autostart.Lock()
				autostart.applied = true
				autostart.last = *want
				autostart.Unlock()
			}
		}
	}()
}

// applyAutostart (through queueAutostart) makes the login start the service process
// (internal/autostart: a launch agent on macOS, a Run entry on Windows,
// an XDG autostart entry on Linux) when Settings.OpenAtLogin is on. The login item of the
// versions before the split (MyGo's, which opens the app, i.e. the window) is removed the
// first time: the service started at login opens the window itself
// unless Settings.SilentStart (docs/service-split.md S3).
//
// Development builds leave the login alone: the entries are the installed
// app's too. IsPackaged does not tell them all, mygo dev makes a bundle.
func applyAutostart(exe string, open bool) bool {
	if devBuild {
		return true
	}
	migrateLogin.Do(func() {
		dropLegacyLoginItem()
		if mygo.App.OpenAtLogin() {
			if err := mygo.App.SetOpenAtLogin(false); err != nil {
				log.Printf("lanflow: remove the old login item: %v", err)
			} else {
				log.Printf("lanflow: login item moved to the service process")
			}
		}
	})
	if (runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux") && !mygo.App.IsPackaged() {
		return true // a plain executable: no stable path to start at login
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	changed, err := autostartpkg.Apply(exe, open)
	switch {
	case err != nil:
		log.Printf("lanflow: open at login: %v", err)
		return false
	case changed:
		log.Printf("lanflow: open at login: %v (%s)", open, exe)
	}
	return true
}
