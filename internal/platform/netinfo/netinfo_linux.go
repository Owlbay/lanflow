//go:build linux && !android

package netinfo

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

func prepareCommand(*exec.Cmd) {}

const (
	procNetRoutePath = "/proc/net/route"
	resolvConfPath   = "/etc/resolv.conf"
)

// get gathers the Linux network view: /proc/net/route for default gateway
// and primary interface (pure Go), /etc/resolv.conf (plus resolvectl when
// systemd-resolved's stub is in use) for DNS, and iwgetid/nmcli for Wi-Fi SSID.
func get(parent context.Context) (model.NetInfo, error) {
	ctx, cancel := withBudget(parent)
	defer cancel()

	var info model.NetInfo
	var iface string
	if data, err := os.ReadFile(procNetRoutePath); err == nil {
		route := parseLinuxPrimaryRoute(string(data))
		iface = route.Interface
		info.Interface = route.Interface
		info.Gateway = route.Gateway
	}

	if iface != "" {
		info.LANIP, info.IPv6 = interfaceAddrs(iface)
	}
	if info.LANIP == "" {
		info.LANIP = lanAddress()
		if info.Interface == "" && info.LANIP != "" {
			if ifaces, err := net.Interfaces(); err == nil {
				for _, ifi := range ifaces {
					v4, v6 := interfaceAddrs(ifi.Name)
					if v4 == info.LANIP {
						iface = ifi.Name
						info.Interface = ifi.Name
						info.IPv6 = v6
						break
					}
				}
			}
		}
	}

	info.DNS = linuxDNS(ctx, iface)
	if iface != "" && !isVirtualName(iface) {
		info.SSID = linuxWiFiSSID(ctx, iface)
	}

	if info.Interface == "" && info.LANIP == "" {
		if ctx.Err() != nil {
			return info, errors.New(i18n.T("读取本机网络信息超时"))
		}
		return info, errors.New(i18n.T("未检测到可用的网络连接"))
	}
	return info, nil
}

func linuxDNS(ctx context.Context, iface string) []string {
	var servers []string
	if data, err := os.ReadFile(resolvConfPath); err == nil {
		servers = parseResolvConf(string(data))
	}
	if len(servers) == 0 || isSystemdResolvedStub(servers) {
		if out, err := runCommand(ctx, "resolvectl", "dns"); err == nil {
			if resolved := parseResolvectlDNS(out, iface); len(resolved) > 0 {
				return resolved
			}
		}
	}
	return servers
}

func linuxWiFiSSID(ctx context.Context, iface string) string {
	if out, err := runCommand(ctx, "iwgetid", iface, "-r"); err == nil {
		if ssid := parseIwgetid(out); ssid != "" {
			return ssid
		}
	}
	if out, err := runCommand(ctx, "iwgetid", "-r"); err == nil {
		if ssid := parseIwgetid(out); ssid != "" {
			return ssid
		}
	}
	if out, err := runCommand(ctx, "nmcli", "-t", "-f", "ACTIVE,SSID", "dev", "wifi"); err == nil {
		if ssid := parseNmcliWiFi(out); ssid != "" {
			return ssid
		}
	}
	return ""
}
