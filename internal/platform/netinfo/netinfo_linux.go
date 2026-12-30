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
// systemd-resolved's stub is in use) for DNS.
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
			domainOut, _ := runCommand(ctx, "resolvectl", "domain")
			if resolved := parseResolvectlEffectiveDNS(out, domainOut, iface); len(resolved) > 0 {
				return resolved
			}
		}
	}
	return servers
}

func linuxPhysicalDNS(ctx context.Context, iface string) []string {
	var servers []string
	if data, err := os.ReadFile(resolvConfPath); err == nil {
		servers = parseResolvConf(string(data))
	}
	if len(servers) == 0 || isSystemdResolvedStub(servers) {
		if out, err := runCommand(ctx, "resolvectl", "dns"); err == nil {
			if resolved := parseResolvectlPhysicalDNS(out, iface); len(resolved) > 0 {
				return resolved
			}
		}
	}
	return servers
}

func wifiNeedsVPN(context.Context) bool { return false }

// wifiName is the network of the default route's interface.
func wifiName(parent context.Context) (string, error) {
	ctx, cancel := withBudget(parent)
	defer cancel()
	data, err := os.ReadFile(procNetRoutePath)
	if err != nil {
		return "", err
	}
	iface := parseLinuxPrimaryRoute(string(data)).Interface
	if iface == "" {
		return "", ErrNoNetwork
	}
	if isVirtualName(iface) {
		return "", ErrNotYet
	}
	return linuxWiFiSSID(ctx, iface)
}
