package perm

// loginItemState is the permission by what the system says of Lanflow's
// entry for the login: without one there is nothing to allow.
func loginItemState(present, off bool) State {
	switch {
	case !present:
		return NotNeeded
	case off:
		return Blocked
	}
	return Allowed
}
