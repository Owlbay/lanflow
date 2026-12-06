//go:build mygo_noinspector

package main

import "lanflow/internal/app"

func fakeBackend() app.API { return nil }
