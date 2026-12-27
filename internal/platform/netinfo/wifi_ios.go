//go:build ios

package netinfo

import (
	"context"
	"fmt"
	"net"

	"lanflow/internal/platform/plugin"
)

// Both go through the plugin of the system VPN
// (tunnel/iosvpn/ios/LanflowTunnelPlugin.swift): iOS tells the name to an app
// that has a VPN configuration and the entitlement
// com.apple.developer.networking.wifi-info, with no question to the user.

func wifiNeedsVPN(ctx context.Context) bool {
	var r struct {
		Status string `json:"status"`
	}
	err := plugin.Call(ctx, "lanflowtunnel", "status", nil, &r)
	return err == nil && r.Status == "invalid"
}

func wifiName(ctx context.Context) (string, error) {
	var r struct {
		VPN  bool   `json:"vpn"`
		SSID string `json:"ssid"`
	}
	if err := plugin.Call(ctx, "lanflowtunnel", "wifi", nil, &r); err != nil {
		return "", fmt.Errorf("%w: %w", errWiFiName, err)
	}
	if !r.VPN {
		return "", ErrNoVPN
	}
	if r.SSID == "" {
		return "", phoneOffWiFi(addressed())
	}
	return r.SSID, nil
}

// addressed are the interfaces that have an address of a network.
func addressed() []string {
	ifaces, _ := net.Interfaces()
	var out []string
	for _, ifi := range ifaces {
		if v4, v6 := interfaceAddrs(ifi.Name); ifi.Flags&net.FlagUp != 0 && (v4 != "" || v6 != "") {
			out = append(out, ifi.Name)
		}
	}
	return out
}
