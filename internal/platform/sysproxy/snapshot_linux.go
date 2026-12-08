//go:build linux && !android

package sysproxy

import (
	"context"
	"os/exec"
)

func snapshot() (Saved, error) {
	return linuxSnapshot(context.Background(), currentLinuxDesktop(), runCommand, exec.LookPath)
}

func restore(s Saved) error {
	return linuxRestore(context.Background(), runCommand, exec.LookPath, s)
}

func releaseDialUp(Saved, string, int, string) error { return nil }
