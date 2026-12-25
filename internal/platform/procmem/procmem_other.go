//go:build (!darwin || ios) && !windows && (!linux || android)

package procmem

func self() int64 { return 0 }
