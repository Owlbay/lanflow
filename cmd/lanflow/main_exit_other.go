//go:build !windows

package main

func startExitWatcher(func(), func()) func() { return func() {} }
