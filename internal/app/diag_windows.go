//go:build windows

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/oemtext"
)

var helperLogDir = filepath.Join(programDataDir(), "Lanflow Helper")

func programDataDir() string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0); err == nil && d != "" {
		return d
	}
	if p := os.Getenv("ProgramData"); p != "" {
		return p
	}
	return `C:\ProgramData`
}

func osVersion() string {
	maj, min, build := windows.RtlGetNtVersionNumbers()
	return fmt.Sprintf("Windows %d.%d.%d", maj, min, build)
}

// systemDiagnostics runs read-only commands describing the network.
func systemDiagnostics(ctx context.Context) map[string]string {
	run := func(name string, args ...string) string {
		cmd := exec.CommandContext(ctx, sys32Exe(name), args...)
		hideWindow(cmd)
		out, err := cmd.CombinedOutput()
		text := oemtext.ToUTF8(out)
		if err != nil {
			return text + "\n(" + err.Error() + ")"
		}
		return text
	}
	return map[string]string{
		"routes.txt":     run("route.exe", "print", "-4") + "\n" + run("route.exe", "print", "-6"),
		"interfaces.txt": run("ipconfig.exe", "/all"),
		"proxy.txt":      run("reg.exe", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`) + "\n" + run("reg.exe", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings\Connections`),
		"winhttp.txt":    run("netsh.exe", "winhttp", "show", "proxy"),
		"helper.txt":     run("sc.exe", "query", "LanflowHelper"),
	}
}
