package perm

import "context"

// untold is the state of what the system says nothing of.
func untold(context.Context) State { return Unknown }
