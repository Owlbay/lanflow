//go:build (!darwin || ios) && !windows

package perm

// addLocation: iOS tells the name of the Wi-Fi network to an app with a VPN
// configuration, Linux to everybody, and on Android Lanflow does without it.
func addLocation(Items) {}
