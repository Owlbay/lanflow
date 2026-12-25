package perm

import "context"

// settingsItem is a permission the system has no prompt for: only the system
// settings change it.
type settingsItem struct {
	query func(context.Context) State
	open  func(context.Context) error
}

func (s settingsItem) Query(ctx context.Context) State { return s.query(ctx) }

// Request says how it stands: there is nothing to prompt with.
func (s settingsItem) Request(ctx context.Context) (State, error) { return s.query(ctx), nil }

func (s settingsItem) OpenSettings(ctx context.Context) error { return s.open(ctx) }

// untold is the state of what the system says nothing of.
func untold(context.Context) State { return Unknown }

// installState is how installing apps stands on Android, by
// PackageManager.canRequestPackageInstalls and the error of asking it.
func installState(may bool, err error) State {
	switch {
	case err != nil:
		return Unknown
	case may:
		return Allowed
	}
	return Blocked
}
