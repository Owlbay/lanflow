//go:build !darwin

package perm

// addLocalNetwork: only Apple's systems keep apps off the local network.
func addLocalNetwork(Items) {}
