//go:build linux && !android

package netinfo

import (
	"context"
	"os"
)

func otherTUN(context.Context) (string, bool) {
	data, err := os.ReadFile(procNetRoutePath)
	if err != nil {
		return "", false
	}
	return parseLinuxTUNRoute(string(data))
}
