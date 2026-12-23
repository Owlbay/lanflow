//go:build darwin && !ios

package netinfo

import "context"

func ipv6Route(ctx context.Context) V6Route {
	out, err := runCommand(ctx, "netstat", "-rn", "-f", "inet6")
	if err != nil {
		return V6Route{}
	}
	r := parseDarwinV6Routes(out)
	r.Known = true
	return r
}
