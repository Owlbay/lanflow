package view

import (
	"context"
	"log"
	"sync"

	"lanflow/internal/platform/tunnel/android"
)

// noticeHost posts nativeNotify's notifications. It is kept, as their
// onClick lives as long as it does.
var noticeHost = sync.OnceValues(android.NewVPN)

// nativeNotify shows systemNotify's notification under Lanflow's own small
// icon: MyGo's takes the app's icon, which the status bar fills into a
// solid block. It reports false when it cannot, which leaves the
// notification to MyGo; a refused permission is only logged, as there.
func nativeNotify(title, body string, onClick func()) bool {
	host, err := noticeHost()
	if err != nil {
		return false
	}
	if onClick == nil {
		onClick = func() {}
	}
	go func() {
		if err := host.Notify(context.Background(), title, body, onClick); err != nil {
			log.Printf("lanflow: notification %q: %v", title, err)
		}
	}()
	return true
}
