//go:build linux && !android

package sysproxy

import (
	"context"
	"os/exec"
)

func set(host string, port int, bypass []string) error {
	return linuxSet(context.Background(), currentLinuxDesktop(), runCommand, exec.LookPath, host, port, bypass)
}

func clear() error {
	return linuxClear(context.Background(), currentLinuxDesktop(), runCommand, exec.LookPath)
}

func setPAC(url string) error {
	return linuxSetPAC(context.Background(), currentLinuxDesktop(), runCommand, exec.LookPath, url)
}

func get() (State, error) {
	return linuxGet(context.Background(), currentLinuxDesktop(), runCommand, exec.LookPath)
}
