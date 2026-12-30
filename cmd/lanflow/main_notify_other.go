//go:build !windows

package main

// useNotifications is for Windows, where a program has to make itself known.
func useNotifications() {}
