// Package notify shows the real notifications of Windows, which stay in its
// notification center (specs/notifications §7), in place of the balloons of
// the tray. Windows takes them from a program that a shortcut in the Start menu
// names by an application ID; ours is the installer's, which gets the ID as
// Lanflow starts (Use) and goes with the uninstaller. Lanflow makes none.
//
// What does not take Windows itself is in this file, for every system to test.
package notify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Note is a notification. Another one with its Key takes its place.
type Note struct {
	Key, Title, Body string
	Silent           bool
}

// Switch is whether Windows shows the notifications of an app; the values are
// those of its NotificationSetting.
type Switch int32

const (
	On          Switch = 0
	OffForApp   Switch = 1 // the app's own switch, 系统 › 通知
	OffForUser  Switch = 2 // the switch for all of them
	OffByPolicy Switch = 3
)

// Windows opens a link as the user clicks a notification, which works after
// Lanflow has quit, too. Any web page can have the same link opened. So all it
// carries is the notification's key, and that only chooses among the places in
// the window a notification can lead to (view.Shell.OpenLink).
const (
	linkScheme = "lanflow"
	linkHost   = "notice"
	linkKey    = "key"
	maxKey     = 200
)

// Link is what a click on the notification key opens.
func Link(key string) string {
	return (&url.URL{Scheme: linkScheme, Host: linkHost, RawQuery: url.Values{linkKey: {key}}.Encode()}).String()
}

// LinkKey is the key a link of Link is about. ok is false for any other link,
// also for one that says more than that.
func LinkKey(link string) (key string, ok bool) {
	u, err := url.Parse(link)
	if err != nil || !strings.EqualFold(u.Scheme, linkScheme) || !strings.EqualFold(u.Host, linkHost) ||
		u.User != nil || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return "", false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 1 || len(q[linkKey]) != 1 {
		return "", false
	}
	key = q[linkKey][0]
	return key, key != "" && len(key) <= maxKey && utf8.ValidString(key)
}

// group is what the notifications are filed under, beside their tag.
const group = "lanflow"

// tag is key as Windows takes it: 16 characters are all there may be before
// Windows 10 1703.
func tag(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// Windows refuses more than 5 KB, and shows a few lines at most.
const (
	maxTitle = 120
	maxBody  = 400
)

// content is n in the XML of Windows. It has no buttons yet.
func content(n Note) string {
	var b strings.Builder
	esc := func(s string) { _ = xml.EscapeText(&b, []byte(s)) } // a Builder takes everything
	b.WriteString(`<toast activationType="protocol" launch="`)
	esc(Link(n.Key))
	b.WriteString(`"><visual><binding template="ToastGeneric"><text>`)
	esc(clip(n.Title, maxTitle))
	b.WriteString(`</text>`)
	if n.Body != "" {
		b.WriteString(`<text>`)
		esc(clip(n.Body, maxBody))
		b.WriteString(`</text>`)
	}
	b.WriteString(`</binding></visual>`)
	if n.Silent {
		b.WriteString(`<audio silent="true"/>`)
	}
	b.WriteString(`</toast>`)
	return b.String()
}

// clip is s in at most n characters.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// ShortcutName is the installer's shortcut in the Start menu, which its
// uninstaller deletes by this name.
const ShortcutName = "Lanflow.lnk"

// startShortcut is where that is, in the user's folder of programs.
func startShortcut(programs string) string { return filepath.Join(programs, ShortcutName) }

// taskbarShortcuts are the programs the user pinned to the taskbar. A window
// joins the button of its pin when both have the same application ID.
func taskbarShortcuts(roaming string) (paths []string) {
	dir := filepath.Join(roaming, "Microsoft", "Internet Explorer", "Quick Launch", "User Pinned", "TaskBar")
	entries, _ := os.ReadDir(dir) // none pinned
	for _, e := range entries {
		if strings.EqualFold(filepath.Ext(e.Name()), ".lnk") && !e.IsDir() {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths
}

// sameFile reports whether target, where a shortcut leads, is the program exe.
// Another copy of Lanflow is not: its shortcut is left alone.
//
// Only one of the same name is looked at: the others may be on a share that
// does not answer, and Lanflow would wait for it to start.
func sameFile(target, exe string) bool {
	if target == "" || !strings.EqualFold(filepath.Base(target), filepath.Base(exe)) {
		return false
	}
	a, err := os.Stat(target)
	if err != nil {
		return false
	}
	b, err := os.Stat(exe)
	return err == nil && os.SameFile(a, b)
}

// turn is held by who calls the system: one that never answers has the others
// give up in time, instead of a thread for each of them.
var turn = make(chan struct{}, 1)

var (
	errBusy = errors.New("the system still has an earlier call") // fn was not called
	errLate = errors.New("the system did not answer in time")    // it may do so yet
)

// askOn has run call fn, and does not wait for that longer than ctx.
func askOn[T any](ctx context.Context, run func(func() error) error, fn func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	select {
	case turn <- struct{}{}:
	case <-ctx.Done():
		return *new(T), errBusy
	}
	answers := make(chan answer, 1)
	go func() {
		defer func() { <-turn }()
		var a answer
		a.err = run(func() (err error) {
			a.v, err = fn()
			return err
		})
		answers <- a
	}()
	select {
	case a := <-answers:
		return a.v, a.err
	case <-ctx.Done():
		return *new(T), errLate
	}
}
