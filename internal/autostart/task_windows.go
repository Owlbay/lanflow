//go:build windows

package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

type schtasksStore struct{}

func schtasksExe() string {
	root, err := windows.GetSystemWindowsDirectory()
	if err != nil || root == "" {
		root = os.Getenv("SystemRoot")
	}
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "schtasks.exe")
}

func runSchtasks(args ...string) ([]byte, error) {
	cmd := exec.Command(schtasksExe(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return cmd.CombinedOutput()
}

func (schtasksStore) Query() ([]byte, bool) {
	out, err := runSchtasks("/Query", "/TN", Label, "/XML")
	return out, err == nil
}

func (schtasksStore) Delete() error {
	out, err := runSchtasks("/Delete", "/TN", Label, "/F")
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("schtasks /Delete: %w: %s", err, msg)
		}
		return fmt.Errorf("schtasks /Delete: %w", err)
	}
	return nil
}
