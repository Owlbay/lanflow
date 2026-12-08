//go:build (!darwin || ios) && !windows && (!linux || android)

package netinfo

import "context"

func otherTUN(context.Context) (string, bool) { return "", false }
