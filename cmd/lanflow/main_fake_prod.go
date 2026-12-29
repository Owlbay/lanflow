//go:build mygo_noinspector

package main

import "lanflow/internal/app"

// The released app has no fake backend, and replaces the service of
// another version or copy (split.Connect).

const devBuild = false

func fakeMode() bool             { return false }
func fakeBackend() app.API       { return nil }
func useFakeEndpoint()           {}
func keepOthers() bool           { return false }
func otherCopyRuns(string) error { return nil }
