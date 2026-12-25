//go:build !mygo_noinspector

package main

import (
	"context"
	"os"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/rpc"
	"lanflow/internal/split"
)

// Development builds: go run, go build and mygo dev (mygo build sets the
// tag).

const devBuild = true

func fakeMode() bool { return os.Getenv("LANFLOW_FAKE") == "1" }

func fakeBackend() app.API {
	if fakeMode() {
		return fake.New()
	}
	return nil
}

// useFakeEndpoint gives the fake backend a local interface of its own
// (unless LANFLOW_SOCKET names one), so that it runs beside the real
// service. The processes started from here inherit it.
func useFakeEndpoint() {
	if fakeMode() && os.Getenv("LANFLOW_SOCKET") == "" {
		_ = os.Setenv("LANFLOW_SOCKET", rpc.FakeEndpoint())
	}
}

// keepOthers: only fakes serve the fake endpoint, and one may replace
// another; anywhere else a service may be the Lanflow in use.
func keepOthers() bool {
	return !fakeMode() || os.Getenv("LANFLOW_SOCKET") != rpc.FakeEndpoint()
}

// otherCopyRuns returns an error for the user when another copy of Lanflow
// runs: a development build then exits before it touches anything. Its
// single-instance lock is not the installed app's (mygo dev adds .dev to
// the identifier), and creating the service already stops leftover
// processes, so neither the lock nor the taken socket would be in time.
func otherCopyRuns(dataDir string) error {
	if !keepOthers() {
		return nil
	}
	ctx, version := context.Background(), mygo.App.Version()
	if err := split.OtherCopy(ctx, dataDir, version); err != nil || fakeMode() {
		return err
	}
	return split.OtherCopyOfData(ctx, dataDir, version)
}
