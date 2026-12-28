package fake_test

import (
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
)

// The messages behave as the service's, for the tests of the interface.
func TestMessages(t *testing.T) {
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f := fake.New()
	lost := app.NewNotice(app.EvProxyLost, "代理", "")
	f.PushNotice(lost)
	f.PushNotice(lost)
	m := f.Messages()
	if len(m.Pending) != 1 || m.Pending[0].Count != 2 {
		t.Fatalf("messages %+v", m)
	}
	ok(f.IgnoreMessage(m.Pending[0].ID))
	f.PushNotice(lost)
	if m := f.Messages(); len(m.Pending) != 0 {
		t.Fatalf("ignored, and there again: %+v", m)
	}
	over := app.NewNotice(app.EvProxyLost, "", "")
	over.Resolved = true
	f.PushNotice(over)
	f.PushNotice(lost)
	if m := f.Messages(); len(m.Pending) != 1 || m.Pending[0].Count != 1 {
		t.Fatalf("began anew: %+v", m)
	}

	if err := f.UseSubscription("s2"); err == nil {
		t.Fatal("used")
	}
	if m := f.Messages(); len(m.Pending) != 2 || m.Pending[0].Event != app.EvSubInvalid {
		t.Fatalf("messages %+v", m)
	}
	if ns := f.TakeNotices(); len(ns) == 0 || ns[len(ns)-1].Form != app.FormDialog {
		t.Fatalf("told %+v", ns)
	}

	// Who marks them as read on every change comes to rest.
	told := 0
	f.OnChange(func(tp app.Topic) {
		if tp == app.TopicMessages && told < 100 {
			told++
			ok(f.ReadMessages(f.Messages().Through))
		}
	})
	f.PushNotice(app.NewNotice(app.EvCoexist, "兼容", ""))
	if told > 2 || f.Messages().UnreadRecent() {
		t.Fatalf("told %d times", told)
	}
}
