//go:build (!darwin || ios) && !windows && (!linux || android)

package netinfo

import (
	"context"
	"net/netip"
)

func routeTo(context.Context, netip.Addr) (Route, error) { return Route{}, errNoRouteLookup }
