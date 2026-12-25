// Package procmem tells how much memory this process takes.
package procmem

// Self is the memory this process takes, in bytes, as the system's own task
// list counts it; 0 where that cannot be told (iOS and Android).
func Self() int64 { return self() }
