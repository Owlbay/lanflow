//go:build linux && !android

package app

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

const helperLogDir = "/var/log/lanflow-helper"

func osVersion() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "Linux"
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return "Linux"
}

func systemDiagnostics(ctx context.Context) map[string]string {
	run := func(name string, args ...string) string {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		if err != nil {
			return string(out) + "\n(" + err.Error() + ")"
		}
		return string(out)
	}
	resolv, _ := os.ReadFile("/etc/resolv.conf")
	var envProxy strings.Builder
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "no_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"} {
		if v := os.Getenv(k); v != "" {
			envProxy.WriteString(k + "=" + v + "\n")
		}
	}
	return map[string]string{
		"routes.txt":     run("ip", "route", "show") + "\n" + run("ip", "-6", "route", "show"),
		"interfaces.txt": run("ip", "addr", "show"),
		"dns.txt":        string(resolv),
		"proxy.txt":      envProxy.String(),
	}
}
