package perm

import (
	"context"
	"time"

	"lanflow/internal/platform/notify"
)

// What the system of a phone, or Windows, says of the notifications; apart
// from the calls to it, so that every system tests it.

const (
	// notificationsPoll is how often the settings are looked at while the
	// prompt is there: the user may allow it there instead.
	notificationsPoll = time.Second
	// notificationsGiveUp is when no answer means that the user leaves the
	// prompt alone, as macOS's, a banner that goes to the notification center:
	// others wait for this one. What they answer later, the next look sees.
	notificationsGiveUp = 2 * time.Minute
)

// toastState is how notifications stand on Windows by the policy that forbids
// them and the user's switch; nil is a value that is not there.
func toastState(forbidden, enabled *uint64) State {
	switch {
	case forbidden != nil && *forbidden != 0:
		return Restricted
	case enabled != nil && *enabled == 0:
		return Blocked
	}
	return NotNeeded
}

// toastSetting is toastState with what Windows says of Lanflow alone.
func toastSetting(set notify.Switch) State {
	switch set {
	case notify.OffForApp, notify.OffForUser:
		return Blocked
	case notify.OffByPolicy:
		return Restricted
	}
	return NotNeeded
}

// androidAccess is what Android tells of the notifications.
type androidAccess struct {
	asks    bool // a permission since Android 13; before, only the switch in its settings
	granted bool
	enabled bool // the switch
	// rationale is shouldShowRequestPermissionRationale: the user said no
	// once, and Android asks once more. It is false before that as well as
	// after the second no.
	rationale bool
	// refused is what we remember of the first no, to tell these two apart.
	refused bool
}

func (a androidAccess) state() State {
	switch {
	case a.enabled && (a.granted || !a.asks):
		return Allowed
	case a.granted || !a.asks:
		return Blocked
	case a.rationale:
		return Denied
	case a.refused:
		return Blocked
	}
	return NotAsked
}

// remember is what refused is to be from now on.
func (a androidAccess) remember() bool {
	return !a.granted && (a.refused || a.rationale)
}

// androidNoPrompt is within what time Android answers for a user it does not
// ask any more; nobody reads and closes a prompt as fast.
const androidNoPrompt = 400 * time.Millisecond

// androidAnswer is what came of asking, which took so long: Android says "not
// granted" of a prompt the user closed as of one they said no to. refused is
// to be remembered.
func androidAnswer(before, after androidAccess, took time.Duration) (st State, refused bool) {
	st, refused = after.state(), before.remember() || after.remember()
	switch {
	case after.granted:
		return st, false
	case after.rationale && before.rationale:
		return Dismissed, true // the second no would have ended it
	case after.rationale:
		return Denied, true
	case refused:
		return Blocked, true
	case took < androidNoPrompt:
		// It was refused for good when nobody remembered it: an earlier
		// version of Lanflow asked.
		return Blocked, true
	}
	return Dismissed, false
}

// androidSystem is Android, as far as notifications go.
type androidSystem interface {
	access(ctx context.Context) (androidAccess, error)
	// request has it ask the user; answered is false when the prompt went
	// without them. It returns when ctx ends, the prompt may stay.
	request(ctx context.Context) (answered bool, err error)
	setRefused(ctx context.Context, on bool) error
}

// askAndroid has a ask the user. Not until ctx ends: the prompt cannot be
// taken back. But it does end, though Android may never tell of an answer, as
// when the task goes with the prompt and the VPN keeps the process: then
// nobody said no, and nothing is remembered.
func askAndroid(ctx context.Context, a androidSystem, poll, giveUp time.Duration) (State, error) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	look := func() (androidAccess, error) {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return a.access(c)
	}
	was, err := look()
	if err != nil {
		return Unknown, err
	}
	type reply struct {
		answered bool
		took     time.Duration
		err      error
	}
	replies := make(chan reply, 1)
	began := time.Now()
	go func() {
		answered, err := a.request(ctx)
		replies <- reply{answered, time.Since(began), err}
	}()
	tick, over := time.NewTicker(poll), time.NewTimer(giveUp)
	defer tick.Stop()
	defer over.Stop()
	for {
		select {
		case r := <-replies:
			if r.err != nil {
				return Unknown, r.err
			}
			if !r.answered {
				return NotAsked, nil
			}
			is, err := look()
			if err != nil {
				return Unknown, err
			}
			st, refused := androidAnswer(was, is, r.took)
			keepRefused(ctx, a, is, refused)
			return st, nil
		case <-tick.C:
			if is, err := look(); err == nil && is.state() == Allowed {
				keepRefused(ctx, a, is, false)
				return Allowed, nil
			}
		case <-over.C:
			return NotAsked, nil
		}
	}
}

func keepRefused(ctx context.Context, a androidSystem, is androidAccess, refused bool) {
	if refused != is.refused {
		_ = a.setRefused(ctx, refused) // the next look may do it
	}
}
