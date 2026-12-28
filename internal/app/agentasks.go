package app

import (
	"strings"
	"time"
)

// AgentAsk is an agent's request that waits for the user's answer
// (specs/notifications §8), as the service process hands it to the window.
type AgentAsk struct {
	ID      string    `json:"id"`
	Client  string    `json:"client"`
	Agent   string    `json:"agent"`
	Kind    string    `json:"kind"`
	Summary string    `json:"summary"`
	Time    AgentTime `json:"time"`
}

// AgentTime is how long a request still has. Its minute runs once the user can
// see it, and stands still while the system asks for a permission; Cap goes on
// through all that.
type AgentTime struct {
	Left time.Duration `json:"left"` // of All
	All  time.Duration `json:"all"`
	Cap  time.Duration `json:"cap"`  // until it is over whatever happens
	Runs bool          `json:"runs"` // Left does
	Held bool          `json:"held"` // the system asks for a permission
}

// After is t as it is d later, if nothing happens meanwhile.
func (t AgentTime) After(d time.Duration) AgentTime {
	t.Cap = max(0, t.Cap-d)
	if t.Runs {
		t.Left = max(0, min(t.Left-d, t.Cap))
	}
	return t
}

// AgentAskOf is the request that key, a notice's Key, is about; ok is false for
// that of another notice.
func AgentAskOf(key string) (id string, ok bool) {
	id, ok = strings.CutPrefix(key, "agent:")
	return id, ok && id != ""
}
