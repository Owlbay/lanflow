package perm

import (
	"context"
	"slices"
	"sync"
)

// Fake is a system with every permission, for tests: it shows nothing and
// asks nobody.
type Fake struct {
	// Answer is the user in front of the prompt for id; nil allows. It may
	// block, as a user does.
	Answer func(ctx context.Context, id ID) (State, error)

	mu       sync.Mutex
	states   map[ID]State
	requests []ID
	queries  []ID
	opened   []ID
	showing  int
	most     int
}

// NewFake is a system on which every permission is at s.
func NewFake(s State) *Fake {
	f := &Fake{states: map[ID]State{}}
	for _, id := range All {
		f.states[id] = s
	}
	return f
}

// Items are the fake's permissions.
func (f *Fake) Items() Items {
	m := Items{}
	for _, id := range All {
		m[id] = fakeItem{f, id}
	}
	return m
}

// Do is op on this system: it prompts whatever the state, and Answer has the
// answer (under the name of op; Allowed does it). It is in Requests too.
func (f *Fake) Do(ctx context.Context, op Op) error {
	switch s, err := f.prompt(ctx, ID(op)); {
	case err != nil:
		return err
	case s != Allowed:
		return ErrCanceled
	}
	return nil
}

// Set changes id as the user does in the system settings.
func (f *Fake) Set(id ID, s State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[id] = s
}

// Requests are the prompts shown so far, in order.
func (f *Fake) Requests() []ID { return f.list(&f.requests) }

// Queries are the permissions looked at so far, in order.
func (f *Fake) Queries() []ID { return f.list(&f.queries) }

// Opened are the pages of the system settings opened so far, in order.
func (f *Fake) Opened() []ID { return f.list(&f.opened) }

func (f *Fake) list(l *[]ID) []ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(*l)
}

// MostAtOnce is how many prompts were on the screen at the same time at most.
func (f *Fake) MostAtOnce() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.most
}

type fakeItem struct {
	f  *Fake
	id ID
}

func (i fakeItem) Query(context.Context) State {
	i.f.mu.Lock()
	defer i.f.mu.Unlock()
	i.f.queries = append(i.f.queries, i.id)
	return i.f.states[i.id]
}

func (i fakeItem) Request(ctx context.Context) (State, error) {
	s, err := i.f.prompt(ctx, i.id)
	if err == nil && s != Dismissed {
		i.f.Set(i.id, s)
	}
	return s, err
}

func (f *Fake) prompt(ctx context.Context, id ID) (State, error) {
	f.mu.Lock()
	f.requests = append(f.requests, id)
	f.showing++
	f.most = max(f.most, f.showing)
	f.mu.Unlock()
	s, err := Allowed, error(nil)
	if f.Answer != nil {
		s, err = f.Answer(ctx, id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.showing--
	return s, err
}

func (i fakeItem) OpenSettings(context.Context) error {
	i.f.mu.Lock()
	defer i.f.mu.Unlock()
	i.f.opened = append(i.f.opened, i.id)
	return nil
}
