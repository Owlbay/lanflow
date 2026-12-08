//go:build (!darwin || ios) && !windows && (!linux || android)

package netinfo

import "context"

func ipv6Route(context.Context) V6Route { return V6Route{} }
