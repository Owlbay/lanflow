//go:build !darwin

package perm

func wantsLocalNetwork() bool { return false }
