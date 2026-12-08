//go:build !mygo_noinspector

package main

import (
	"os"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
)

func fakeBackend() app.API {
	if os.Getenv("LANFLOW_FAKE") == "1" {
		return fake.New()
	}
	return nil
}
