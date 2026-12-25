//go:build ios || android

package applogo

// System is nil: a phone's launcher has the icon of the app's bundle.
func System(string) []byte { return nil }
