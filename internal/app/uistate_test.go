package app

import (
	"sync/atomic"
	"testing"
	"time"

	"lanflow/internal/model"
)

// A new theme is told as a change of the settings, which the tray's panel in
// the other process follows, and is kept; what else a page remembers is not
// told.
func TestThemeIsTold(t *testing.T) {
	h := newHarness(t, nil)
	var told atomic.Int32
	defer h.s.OnChange(func(topic Topic) {
		if topic == TopicSettings {
			told.Add(1)
		}
	})()
	set := func(fn func(*model.UIState)) {
		t.Helper()
		if err := h.s.UpdateUIState(fn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond) // topics are gathered for a moment
	}
	set(func(u *model.UIState) { u.LogLevel = "debug" })
	if n := told.Load(); n != 0 {
		t.Errorf("a log level is told %d times", n)
	}
	want := model.Theme{Accent: "teal", TextScale: 1.2, Font: "serif", Logo: "red"}
	set(func(u *model.UIState) { u.Theme = want })
	if told.Load() == 0 {
		t.Error("a new theme is not told")
	}
	disk, err := loadSettings(h.dir)
	if err != nil || disk.UI.Theme != want {
		t.Errorf("stored %+v, %v", disk.UI.Theme, err)
	}
}
