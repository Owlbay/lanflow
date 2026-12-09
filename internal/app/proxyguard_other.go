//go:build !windows

package app

func newProxyGuard() proxyGuard { return nil }

// RunProxyGuard is a no-op outside Windows.
func RunProxyGuard([]string, func(string) bool) int { return 0 }
