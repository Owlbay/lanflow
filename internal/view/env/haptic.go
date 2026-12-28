package env

import (
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// HapticKind is what a phone's or a tablet's touch feedback tells
// (specs/ui-redesign §7).
type HapticKind uint8

const (
	HapticSuccess HapticKind = iota // connected
	HapticError                     // could not connect
	HapticSelect                    // a segment or a node chosen, a sheet pulled past where it closes
	HapticWarning                   // a toast says that something failed, or needs doing
	HapticLight                     // a deletion taken back
)

// hapticApart is how long after an error's or a warning's feedback another
// warning is left out: a connection that fails is felt once, not again as its
// toast comes, and so are two toasts at once.
const hapticApart = time.Second

var haptics = struct {
	sync.Mutex
	off  bool
	play func(HapticKind)
	bad  time.Time // when an error or a warning was last played
}{play: playHaptic}

// Haptic plays k, unless the user turned the feedback off (SetHaptics). Call
// it for what the user did, not for what happens by itself, as a
// reconnection; only a toast's HapticWarning comes unasked. Computers play
// nothing. Safe from any goroutine.
func Haptic(k HapticKind) {
	haptics.Lock()
	off, play := haptics.off, haptics.play
	if !off && (k == HapticError || k == HapticWarning) {
		now := time.Now()
		off = k == HapticWarning && now.Sub(haptics.bad) < hapticApart
		if !off {
			haptics.bad = now
		}
	}
	haptics.Unlock()
	if !off {
		play(k)
	}
}

// SetHaptics turns the feedback on, as it is at first, or off.
func SetHaptics(on bool) {
	haptics.Lock()
	haptics.off = !on
	haptics.Unlock()
}

// CatchHaptics has fn take what Haptic would play, for a test, until the
// function it returns is called.
func CatchHaptics(fn func(HapticKind)) (restore func()) {
	haptics.Lock()
	defer haptics.Unlock()
	old := haptics.play
	haptics.play, haptics.bad = fn, time.Time{}
	return func() {
		haptics.Lock()
		haptics.play = old
		haptics.Unlock()
	}
}

func playHaptic(k HapticKind) {
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		return
	}
	switch k {
	case HapticSuccess:
		mygo.Haptics.Success()
	case HapticError:
		mygo.Haptics.Error()
	case HapticSelect:
		mygo.Haptics.Selection()
	case HapticWarning:
		mygo.Haptics.Warning()
	case HapticLight:
		mygo.Haptics.Light()
	}
}
