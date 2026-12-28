package split

import (
	"strconv"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
)

// What the queue for the window drops while none is open, the user finds in
// the messages.
func TestDroppedNoticesAreMessages(t *testing.T) {
	f := fake.NewInstant()
	n := NewNotices(f)
	now := time.Now()
	n.now = func() time.Time { return now }
	for i := range 2 * keepNotices {
		f.PushNotice(app.NewNotice(app.EvCoreUpdated, strconv.Itoa(i), ""))
		n.Pull()
	}
	now = now.Add(2 * keepToasts)
	if got := n.TakeNotices(); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	if m := n.Messages(); len(m.Recent) != 2*keepNotices || !m.UnreadRecent() {
		t.Fatalf("%d messages", len(m.Recent))
	}
}
