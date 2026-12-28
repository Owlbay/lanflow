// Package netinfo reads local network information.
//
// Exported signatures are a stable contract. Implementations: darwin (route get
// default, scutil --dns, net.Interfaces; CoreWLAN for the Wi-Fi name) and
// windows (GetAdaptersAddresses via x/sys/windows; the Windows Runtime for the
// Wi-Fi name).
package netinfo

import (
	"context"
	"errors"

	"lanflow/internal/model"
)

// Get returns the primary interface, LAN IP, gateway and DNS servers. Fields
// it cannot determine are left empty. Must finish in < 3 s. It leaves the SSID
// out: that is WiFiName, which systems count as the user's location.
func Get(ctx context.Context) (model.NetInfo, error) { return get(ctx) }

// WiFiName returns the name of the Wi-Fi network this machine reaches its
// default gateway through, "" when it is known to be no Wi-Fi: a cable, or
// another network. Without a network it is ErrNoNetwork, and ErrNotYet when
// the name cannot be told for now. macOS, Windows 11 24H2
// and later give it only with the location permission (perm.Location), and
// Windows may ask the user for that by itself: call it only with the
// permission given, and only for something the user has set up.
func WiFiName(ctx context.Context) (string, error) { return wifiName(ctx) }

// WiFiNeedsVPN reports whether WiFiName would be ErrNoVPN. It does not read
// the name.
func WiFiNeedsVPN(ctx context.Context) bool { return wifiNeedsVPN(ctx) }

// ErrNoVPN: iOS tells the name only to an app that has a VPN configuration in
// the system, and Lanflow, which has never connected, has none yet.
var ErrNoVPN = errors.New("no VPN configuration yet")

var (
	ErrNoNetwork = errors.New("no network")
	// ErrNotYet: the machine is joining a network, or reaches it through the
	// TUN of another app only. A later look tells.
	ErrNotYet = errors.New("the network cannot be told yet")
)

var errWiFiName = errors.New("the name of the Wi-Fi network cannot be read")

// OtherTUN reports a TUN interface that currently captures the default
// route (split routes such as 1/8…128.0/1 or 0/1, as Mihomo and
// most VPN-style clients install). Call it while Lanflow's own TUN is off:
// a hit means another proxy client's TUN is active, and two TUNs fighting
// over routes and DNS break the network. name is the interface ("utun1500")
// or its address on Windows.
func OtherTUN(ctx context.Context) (name string, ok bool) { return otherTUN(ctx) }

// LANAddress returns the primary IPv4 LAN address, "" if none.
func LANAddress() string { return lanAddress() }
