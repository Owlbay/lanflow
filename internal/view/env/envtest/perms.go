package envtest

import (
	"slices"
	"sync"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/platform/perm"
)

// Perms is the fake with a system that shows its prompts for as long as the
// test wants, and tells what was asked of it. SetPermission of the fake says
// how the permissions stand.
type Perms struct {
	*fake.Fake
	// Answer is the user at the prompt for id, or for op; nil has the fake
	// allow it. It may block, as a user does.
	Answer func(id app.Permission, op app.PermissionOp) error

	mu      sync.Mutex
	calls   []string
	waiting map[app.Permission]bool
	agreed  bool
	changed []func(app.Topic)
}

// NewPerms is a Perms with nothing asked yet.
func NewPerms() *Perms { return PermsOver(fake.NewInstant()) }

// PermsOver is NewPerms over f.
func PermsOver(f *fake.Fake) *Perms { return &Perms{Fake: f, waiting: map[app.Permission]bool{}} }

// Calls are the calls so far and forgets them: "recheck", or what was asked
// with its subject, as "request vpn", "op remove-helper", "switch v1.19.34",
// "cancel vpn" and "settings vpn".
func (p *Perms) Calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	calls := p.calls
	p.calls = nil
	return calls
}

func (p *Perms) call(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, s)
}

// SetWaiting has the system's prompt for id come up, or go.
func (p *Perms) SetWaiting(id app.Permission, on bool) {
	p.mu.Lock()
	p.waiting[id] = on
	changed := slices.Clone(p.changed)
	p.mu.Unlock()
	for _, fn := range changed {
		fn(app.TopicPerms)
	}
}

// SetAgreed has the user known to have agreed to what is waited for, or not.
func (p *Perms) SetAgreed(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.agreed = on
}

// OnChange implements app.API.
func (p *Perms) OnChange(fn func(app.Topic)) func() {
	p.mu.Lock()
	p.changed = append(p.changed, fn)
	p.mu.Unlock()
	return p.Fake.OnChange(fn)
}

// Permissions implements app.API.
func (p *Perms) Permissions() []app.PermissionStatus {
	out := p.Fake.Permissions()
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range out {
		out[i].Waiting = p.waiting[out[i].ID]
		out[i].Agreed = out[i].Waiting && p.agreed
	}
	return out
}

// RecheckPermissions implements app.API.
func (p *Perms) RecheckPermissions() { p.call("recheck") }

// RequestPermissions implements app.API.
func (p *Perms) RequestPermissions(ids []app.Permission) error {
	for _, id := range ids {
		p.call("request " + string(id))
		if p.Answer != nil {
			if err := p.Answer(id, ""); err != nil {
				return err
			}
		}
	}
	return p.Fake.RequestPermissions(ids)
}

// RunPermissionOp implements app.API.
func (p *Perms) RunPermissionOp(op app.PermissionOp) error {
	p.call("op " + string(op))
	if p.Answer != nil {
		if err := p.Answer(op.Permission(), op); err != nil {
			return err
		}
	}
	return p.Fake.RunPermissionOp(op)
}

// SwitchCore implements app.API.
func (p *Perms) SwitchCore(version string) error {
	p.call("switch " + version)
	if p.Answer != nil {
		if err := p.Answer(perm.Helper, perm.RegisterCore); err != nil {
			return err
		}
	}
	return p.Fake.SwitchCore(version)
}

// CancelPermission implements app.API.
func (p *Perms) CancelPermission(id app.Permission) error {
	p.call("cancel " + string(id))
	return nil
}

// OpenPermissionSettings implements app.API.
func (p *Perms) OpenPermissionSettings(id app.Permission) error {
	p.call("settings " + string(id))
	return nil
}
