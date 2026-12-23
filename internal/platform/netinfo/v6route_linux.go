//go:build linux && !android

package netinfo

import (
	"context"
	"os"
)

const procNetIPv6RoutePath = "/proc/net/ipv6_route"

func ipv6Route(context.Context) V6Route {
	data, err := os.ReadFile(procNetIPv6RoutePath)
	if err != nil {
		return V6Route{}
	}
	r := parseProcNetIPv6Route(string(data))
	r.Known = true
	return r
}
