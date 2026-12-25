package fake

import (
	"slices"
	"sync"
	"time"

	"lanflow/internal/app"
)

// messages is the service's own store, in memory, and what the service knows
// of the notices that stand.
type messages struct {
	app.MessageStore
	mu    sync.Mutex
	stand []app.Notice
}

// raise is what the service does with a notice for the messages: the same one
// again goes on since it began, and counts up. A test that gives Since says
// itself what it is. It reports whether the messages changed.
func (m *messages) raise(n app.Notice) (changed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n.At.IsZero() {
		n.At = time.Now()
	}
	i := slices.IndexFunc(m.stand, n.Same)
	if n.Since.IsZero() {
		n.Since, n.Count = n.At, max(n.Count, 1)
		if i >= 0 {
			n.Since, n.Count = m.stand[i].Since, m.stand[i].Count+1
		}
	}
	if i >= 0 {
		m.stand = slices.Delete(m.stand, i, i+1)
	}
	if !n.Resolved && n.Until() != app.UntilNever {
		m.stand = append(m.stand, n)
	}
	changed, _ = m.Add(n)
	return changed
}

func (f *Fake) Messages() app.Messages { return f.msgs.Messages(time.Now()) }

func (f *Fake) ReadMessages(through uint64) error { return f.toldMessages(f.msgs.Read(through)) }

func (f *Fake) IgnoreMessage(id uint64) error { return f.toldMessages(f.msgs.Ignore(id)) }

func (f *Fake) ClearMessages(through uint64) error { return f.toldMessages(f.msgs.Clear(through)) }

func (f *Fake) RestoreMessages() error { return f.toldMessages(f.msgs.Restore(time.Now())) }

func (f *Fake) KeepMessage(n app.Notice) error {
	return f.toldMessages(f.msgs.Keep(n, time.Now()), nil)
}

// toldMessages is as the service's: without a change nothing is told.
func (f *Fake) toldMessages(changed bool, err error) error {
	if changed {
		f.emit(app.TopicMessages)
	}
	return err
}
