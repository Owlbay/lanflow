// The launch-time check for a new version of the app.

package view

import (
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/settings"
)

// CheckUpdatesAtLaunch checks for a new version of the app once a day,
// when the build can update itself and the setting allows (docs/design.md
// §9 应用自动更新). A found version is recorded in the check's stamp file
// and announced with a card that opens the update notes dialog; the
// sidebar's NEW badge stays until it is installed. The check itself runs
// off the UI thread. A check that finds no newer version, this one or a
// later manual one, forgets the version the stamp file recorded (the
// settings page's SetOnUpToDate, set where getPage creates it).
func (s *Shell) CheckUpdatesAtLaunch() {
	if s.api.Settings().DisableUpdateCheck {
		return
	}
	page, _ := s.pageIfCreated(env.Settings).(*settings.Page)
	if page == nil {
		// Avoid eagerly constructing the heavy settings.Page at launch when
		// updates are disabled or the daily check is not yet due.
		if !settings.DefaultUpdatesEnabled() || !s.updateCheckDue(time.Now()) {
			return
		}
		page, _ = s.getPage(env.Settings).(*settings.Page)
		if page == nil {
			return
		}
	} else if !page.UpdatesEnabled() || !s.updateCheckDue(time.Now()) {
		return
	}
	page.CheckAppUpdate(true, func(version string) {
		// Called with the page's lock held: no reading of its state here.
		s.recordUpdateFound(version)
		n := app.NewNotice(app.EvAppUpdate, i18n.Tf("Lanflow 有新版本 %s", version), "")
		n.At = time.Now()
		s.goDo(func() {
			if err := s.api.KeepMessage(n); err != nil {
				log.Printf("lanflow: keep the message of the update: %v", err)
			}
		})
		s.mu.Lock()
		s.notices = app.StandingNotices(append(s.notices, n))
		s.mu.Unlock()
		s.Redraw()
	})
}

// SetRelaunch replaces how the settings page restarts the app into an
// installed update (default mygo.App.Relaunch). The window process of the
// split ends the service, its core and decryption process first.
func (s *Shell) SetRelaunch(fn func()) {
	s.relaunchFn = fn
	if page, ok := s.pageIfCreated(env.Settings).(*settings.Page); ok {
		page.SetRelaunch(fn)
	}
}

// SetRelaunchElevated sets the callback used on Windows to relaunch Lanflow
// with administrator privileges.
func (s *Shell) SetRelaunchElevated(fn func()) {
	s.relaunchElevatedFn = fn
	if page, ok := s.pageIfCreated(env.Settings).(*settings.Page); ok {
		page.SetRelaunchElevated(fn)
	}
}

// updateCheckInterval is how often the launch-time update check runs.
const updateCheckInterval = 24 * time.Hour

// currentAppVersion is the running app's version (tests replace it).
var currentAppVersion = settings.AppVersion

// The update-check stamp file: the last check's time (RFC3339) on its
// first line and, once a check found a newer version, "found <version>"
// on the second (specs/update-notes-dialog §6). A file of the first line
// alone, as earlier versions wrote, reads as no version found.
const updateFoundPrefix = "found "

// updateStampMu serializes the stamp file's read-modify-writes: the launch
// check's updateCheckDue runs on the UI thread, while recordUpdateFound and
// forgetUpdateFound run on the check's background goroutine.
var updateStampMu sync.Mutex

// readUpdateStamp returns the last check's time (zero when unknown) and
// the version it found ("" when none).
func (s *Shell) readUpdateStamp() (last time.Time, found string) {
	data, err := os.ReadFile(s.updateStamp)
	if err != nil {
		return time.Time{}, ""
	}
	lines := strings.Split(string(data), "\n")
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(lines[0])); err == nil {
		last = t
	}
	if len(lines) > 1 {
		if v, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), updateFoundPrefix); ok {
			found = strings.TrimSpace(v)
		}
	}
	return last, found
}

// writeUpdateStamp writes the stamp file: last, and found when not "".
func (s *Shell) writeUpdateStamp(last time.Time, found string) {
	data := last.Format(time.RFC3339) + "\n"
	if found != "" {
		data += updateFoundPrefix + found + "\n"
	}
	if err := os.WriteFile(s.updateStamp, []byte(data), 0o600); err != nil {
		log.Printf("lanflow: update check marker: %v", err)
	}
}

// recordUpdateFound records version as found by the last check, keeping
// its time. Safe from any goroutine.
func (s *Shell) recordUpdateFound(version string) {
	if s.updateStamp == "" {
		return
	}
	updateStampMu.Lock()
	defer updateStampMu.Unlock()
	last, _ := s.readUpdateStamp()
	if last.IsZero() {
		last = time.Now()
	}
	s.writeUpdateStamp(last, version)
}

// forgetUpdateFound drops the found version from the stamp file, keeping
// the last check's time: a check succeeded without a newer version (the
// settings page's SetOnUpToDate). A failed check never calls it, so being
// offline keeps the record. Safe from any goroutine.
func (s *Shell) forgetUpdateFound() {
	if s.updateStamp == "" {
		return
	}
	updateStampMu.Lock()
	defer updateStampMu.Unlock()
	last, found := s.readUpdateStamp()
	if found == "" {
		return
	}
	s.writeUpdateStamp(last, "")
}

// updateCheckDue reports whether the daily check is due at now, and
// records now as the last check when it is. It is due a day after the
// last check, and at every launch while a version found before is newer
// than the one running (it was not installed yet: its NEW badge comes
// back). Without a stamp file every launch checks.
func (s *Shell) updateCheckDue(now time.Time) bool {
	if s.updateStamp == "" {
		return true
	}
	updateStampMu.Lock()
	defer updateStampMu.Unlock()
	last, found := s.readUpdateStamp()
	if !last.IsZero() && !versionNewer(found, currentAppVersion()) {
		if d := now.Sub(last); d >= 0 && d < updateCheckInterval {
			return false
		}
	}
	s.writeUpdateStamp(now, found)
	return true
}

// versionNewer reports whether version a is newer than b: major.minor.patch
// compared as numbers, a leading v ignored, and a release newer than its
// pre-releases (0.2.0 > 0.2.0-rc.1). "" is never newer.
func versionNewer(a, b string) bool {
	if strings.TrimSpace(a) == "" {
		return false
	}
	na, pa := versionParts(a)
	nb, pb := versionParts(b)
	for i := range na {
		if na[i] != nb[i] {
			return na[i] > nb[i]
		}
	}
	return !pa && pb
}

// versionParts returns a version's major, minor and patch, and whether it
// is a pre-release.
func versionParts(v string) (nums [3]int, pre bool) {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, pre = v[:i], true
	}
	for i, part := range strings.SplitN(v, ".", 3) {
		if n, err := strconv.Atoi(part); err == nil && n >= 0 {
			nums[i] = n
		}
	}
	return nums, pre
}
