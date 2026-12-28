//go:build !darwin && !windows && (!linux || android)

package netinfo

import "context"

func wifiNeedsVPN(context.Context) bool { return false }

// wifiName: on Android it takes the precise location all the time, which
// Lanflow does not ask for (specs/permission-on-use/spec.md §3.6).
func wifiName(context.Context) (string, error) { return "", errWiFiName }
