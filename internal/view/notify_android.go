package view

import (
	"context"
	"sync"
	"sync/atomic"

	"lanflow/internal/platform/tunnel/android"
)

// Android's notifications are Lanflow's own: MyGo's take the app's icon, which
// the status bar fills into a solid block.
//
// notifications/T12 gives these three the notification's key: another with the
// same Key takes its place, nativeRemove takes it away, and a tap that starts
// the app is told as well. Until then each is one of its own, stays until the
// user takes it away, and a tap is told while the process that showed it lives.

// noticeHost is kept, as the clicks live as long as it does.
var noticeHost = sync.OnceValues(android.NewVPN)

var nativeClicked atomic.Pointer[func(id string)]

// nativeShow gives n to the system and waits until that has it; done is false
// when it cannot, which leaves n to MyGo.
func nativeShow(n sysNote) (done bool, err error) {
	host, err := noticeHost()
	if err != nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), showWait)
	defer cancel()
	return true, host.Notify(ctx, n.Title, n.Body, func() {
		if n.Click != nil {
			n.Click()
		} else if fn := nativeClicked.Load(); fn != nil && n.Key != "" {
			(*fn)(n.Key)
		}
	})
}

// nativeRemove takes away the notification key.
func nativeRemove(string) (done bool) { return true }

// nativeOnClick has fn told of a tap on a notification with a Key.
func nativeOnClick(fn func(id string)) { nativeClicked.Store(&fn) }
