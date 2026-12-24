package view

import (
	"os"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env/envtest"
)

// savesFeedback writes a report without one having been made; failing, half
// of it.
type savesFeedback struct {
	*fake.Fake
	fail bool
}

func (a *savesFeedback) SaveFeedback(_, path string) error {
	if err := os.WriteFile(path, []byte("report"), 0o600); err != nil {
		return err
	}
	if a.fail {
		return envtest.ErrBad
	}
	return nil
}

// TestSharedFeedbackDropped: the report a phone shares is gone with the next
// file shared.
func TestSharedFeedbackDropped(t *testing.T) {
	f, s, _ := newTest(t)
	api := &savesFeedback{Fake: f}
	s.api = api
	envtest.CheckShared(t, s.env, envtest.ShareCheck{Name: "lanflow-feedback-*.zip", Run: func(fail bool) {
		api.fail = fail
		s.saveFeedback("1")
		s.mu.Lock()
		jobs := s.pending
		s.pending = nil
		s.mu.Unlock()
		for _, job := range jobs { // a frame would make it a computer's again
			job()
		}
	}})
}
