package netinfo

//lint:file-ignore U1000 some of this file is used on Linux only.

// Pure-Go parsers for Linux /proc/net/route, /proc/net/ipv6_route,
// /etc/resolv.conf, resolvectl, iwgetid and nmcli outputs. Carried without
// a build tag so unit tests run on every host.

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

const (
	linuxRTFUp      = 0x0001
	linuxRTFGateway = 0x0002
	linuxRTFReject  = 0x0200
)

var (
	ipv4Zero     = netip.AddrFrom4([4]byte{0, 0, 0, 0})
	ipv4HalfMask = netip.AddrFrom4([4]byte{128, 0, 0, 0})
	ipv6Zero     = netip.IPv6Unspecified()
	ipv62000     = netip.MustParseAddr("2000::")
	ipv68000     = netip.MustParseAddr("8000::")
)

type linuxRoute struct {
	Iface   string
	Dest    netip.Addr
	Gateway netip.Addr // invalid when on-link / 0.0.0.0
	Mask    netip.Addr
	Flags   uint32
	Metric  uint32
}

// parseHexIPv4 decodes an 8-character hex IPv4 word from /proc/net/route.
// The kernel prints __be32 as an unsigned 32-bit integer in host byte
// order, so NativeEndian.PutUint32 recovers the network-order 4 bytes on
// both little-endian and big-endian Linux machines.
func parseHexIPv4(s string) (netip.Addr, bool) {
	if len(s) != 8 {
		return netip.Addr{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return netip.Addr{}, false
	}
	var b [4]byte
	binary.NativeEndian.PutUint32(b[:], uint32(v))
	return netip.AddrFrom4(b), true
}

// parseProcNetRoute parses /proc/net/route and returns all active (RTF_UP)
// IPv4 routes.
func parseProcNetRoute(data string) []linuxRoute {
	var routes []linuxRoute
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[0] == "Iface" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err != nil || flags&linuxRTFUp == 0 {
			continue
		}
		dest, ok1 := parseHexIPv4(f[1])
		gw, ok2 := parseHexIPv4(f[2])
		mask, ok3 := parseHexIPv4(f[7])
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		metric, err := strconv.ParseUint(f[6], 10, 32)
		if err != nil {
			continue
		}
		r := linuxRoute{
			Iface:  f[0],
			Dest:   dest,
			Mask:   mask,
			Flags:  uint32(flags),
			Metric: uint32(metric),
		}
		if flags&linuxRTFGateway != 0 && gw != ipv4Zero {
			r.Gateway = gw
		}
		routes = append(routes, r)
	}
	return routes
}

// linuxDefaultRoutes returns active 0.0.0.0/0 routes sorted by Metric ascending.
func linuxDefaultRoutes(routes []linuxRoute) []linuxRoute {
	var out []linuxRoute
	for _, r := range routes {
		if r.Dest == ipv4Zero && r.Mask == ipv4Zero {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
	return out
}

// parseLinuxPrimaryRoute picks the lowest-metric physical default route from
// /proc/net/route, falling back to the lowest-metric virtual default route
// if no physical default route exists.
func parseLinuxPrimaryRoute(data string) defaultRoute {
	defs := linuxDefaultRoutes(parseProcNetRoute(data))
	if len(defs) == 0 {
		return defaultRoute{}
	}
	for _, r := range defs {
		if r.Iface != "" && !isVirtualName(r.Iface) {
			dr := defaultRoute{Interface: r.Iface}
			if r.Gateway.IsValid() {
				dr.Gateway = r.Gateway.String()
			}
			return dr
		}
	}
	dr := defaultRoute{Interface: defs[0].Iface}
	if defs[0].Gateway.IsValid() {
		dr.Gateway = defs[0].Gateway.String()
	}
	return dr
}

// isLinuxTUNName reports whether a Linux interface name belongs to a VPN or
// TUN/TAP device (excluding bridges, docker, veth and VM switches so they
// do not trigger false positives in OtherTUN).
func isLinuxTUNName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range []string{
		"tun", "utun", "tap", "wg", "tailscale", "mihomo", "meta", "clash",
		"sing-box", "singbox", "lanflow", "openvpn", "ipsec", "ppp",
		"zt", "zerotier", "nordlynx", "mullvad", "proton",
	} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// parseLinuxTUNRoute reports a VPN/TUN interface in /proc/net/route that
// captures the default route (either 0.0.0.0/0 or split-default 0.0.0.0/1
// / 128.0.0.0/1).
func parseLinuxTUNRoute(data string) (string, bool) {
	for _, r := range parseProcNetRoute(data) {
		if !isLinuxTUNName(r.Iface) {
			continue
		}
		if r.Dest == ipv4Zero && r.Mask == ipv4Zero {
			return r.Iface, true
		}
		if r.Mask == ipv4HalfMask && (r.Dest == ipv4Zero || r.Dest == ipv4HalfMask) {
			return r.Iface, true
		}
	}
	return "", false
}

// parseHexIPv6 decodes a 32-character big-endian hex IPv6 address from
// /proc/net/ipv6_route.
func parseHexIPv6(s string) (netip.Addr, bool) {
	if len(s) != 32 {
		return netip.Addr{}, false
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 16 {
		return netip.Addr{}, false
	}
	var arr [16]byte
	copy(arr[:], b)
	return netip.AddrFrom16(arr), true
}

// parseProcNetIPv6Route parses /proc/net/ipv6_route to find the physical
// IPv6 default route (::/0) and whether a TUN interface owns ::/0 or
// split-default prefixes (::/1, 2000::/3, 8000::/1).
func parseProcNetIPv6Route(data string) V6Route {
	var (
		t       v6Table
		hasPhys bool
		bestMet uint64
	)
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		flags, err := strconv.ParseUint(f[8], 16, 32)
		if err != nil || flags&linuxRTFUp == 0 || flags&linuxRTFReject != 0 {
			continue
		}
		iface := f[9]
		if iface == "" || iface == "lo" {
			continue
		}
		// Ignore source-specific routes (f[3] is source prefix length in hex):
		// e.g. `default from fdfe:dcba:9876::/126 dev Lanflow` is not a global ::/0.
		if f[3] != "00" {
			continue
		}
		dest, ok := parseHexIPv6(f[0])
		if !ok {
			continue
		}
		prefix, err := strconv.ParseUint(f[1], 16, 8)
		if err != nil {
			continue
		}
		isDefault := dest == ipv6Zero && prefix == 0
		isSplit := (dest == ipv6Zero && prefix == 1) ||
			(dest == ipv62000 && prefix == 3) ||
			(dest == ipv68000 && prefix == 1)
		if !isDefault && !isSplit {
			continue
		}
		if isLinuxTUNName(iface) {
			t.tun(iface, int(prefix))
			continue
		}
		if isDefault && isVirtualName(iface) {
			t.other = iface
		} else if isDefault {
			metric, err := strconv.ParseUint(f[5], 16, 64)
			if err != nil {
				continue
			}
			if !hasPhys || metric < bestMet {
				hasPhys = true
				bestMet = metric
				t.r.Interface = iface
			}
		}
	}
	return t.route()
}

// parseResolvConf extracts deduplicated nameserver IPs from /etc/resolv.conf.
func parseResolvConf(data string) []string {
	var out []string
	for _, line := range strings.Split(data, "\n") {
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		ip := cleanDNSAddr(f[1])
		if ip != "" {
			out = append(out, ip)
		}
	}
	return dedup(out)
}

// isSystemdResolvedStub reports whether servers only point to
// systemd-resolved's local stub listener (127.0.0.53 / 127.0.0.54).
func isSystemdResolvedStub(servers []string) bool {
	if len(servers) == 0 {
		return false
	}
	for _, s := range servers {
		if s != "127.0.0.53" && s != "127.0.0.54" {
			return false
		}
	}
	return true
}

// parseResolvectlRouteAllLink parses `resolvectl domain` output and returns
// the interface name of a link that owns the catch-all routing domain `~.`,
// which systemd-resolved prefers for global DNS resolution (e.g. Mihomo's TUN
// link). Returns "" if no link has `~.`.
func parseResolvectlRouteAllLink(out string) string {
	var curIface string
	for _, line := range strings.Split(out, "\n") {
		if head, rest, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			curIface = extractResolvectlIface(strings.TrimSpace(head))
			if curIface != "" && hasRouteAllDomain(rest) {
				return curIface
			}
			continue
		}
		if curIface != "" && hasRouteAllDomain(line) {
			return curIface
		}
	}
	return ""
}

func extractResolvectlIface(head string) string {
	l := strings.IndexByte(head, '(')
	r := strings.IndexByte(head, ')')
	if l >= 0 && r > l+1 {
		return strings.TrimSpace(head[l+1 : r])
	}
	return ""
}

func hasRouteAllDomain(s string) bool {
	for _, tok := range strings.Fields(s) {
		if tok == "~." {
			return true
		}
	}
	return false
}

// parseResolvectlEffectiveDNS returns the DNS servers systemd-resolved uses:
// when a link holds the catch-all `~.` routing domain (such as an active TUN
// link) and has DNS servers listed, those servers win; otherwise it falls back
// to parseResolvectlDNS.
func parseResolvectlEffectiveDNS(dnsOut, domainOut, iface string) []string {
	if routeAll := parseResolvectlRouteAllLink(domainOut); routeAll != "" {
		if servers := parseResolvectlLinkDNS(dnsOut, routeAll); len(servers) > 0 {
			return servers
		}
	}
	return parseResolvectlDNS(dnsOut, iface)
}

func parseResolvectlLinkDNS(out, iface string) []string {
	var servers []string
	for _, line := range strings.Split(out, "\n") {
		head, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if extractResolvectlIface(strings.TrimSpace(head)) != iface {
			continue
		}
		for _, tok := range strings.Fields(rest) {
			if ip := cleanDNSAddr(tok); ip != "" && ip != "127.0.0.53" && ip != "127.0.0.54" {
				servers = append(servers, ip)
			}
		}
	}
	return dedup(servers)
}

// parseResolvectlPhysicalDNS returns upstream DNS servers for a physical
// interface, skipping virtual/TUN links and synthetic TUN/Tailscale resolver
// addresses (198.18.0.0/15, 100.100.100.100) in fallback selection.
func parseResolvectlPhysicalDNS(out, iface string) []string {
	var byIface, global, fallback []string
	for _, line := range strings.Split(out, "\n") {
		head, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		head = strings.TrimSpace(head)
		linkIface := extractResolvectlIface(head)
		var ips []string
		for _, tok := range strings.Fields(rest) {
			ip := cleanDNSAddr(tok)
			if ip == "" || ip == "127.0.0.53" || ip == "127.0.0.54" || isSyntheticResolverIP(ip) {
				continue
			}
			ips = append(ips, ip)
		}
		if len(ips) == 0 {
			continue
		}
		switch {
		case iface != "" && linkIface == iface:
			byIface = append(byIface, ips...)
		case strings.EqualFold(head, "Global"):
			global = append(global, ips...)
		case len(fallback) == 0 && (linkIface == "" || (!isVirtualName(linkIface) && !isLinuxTUNName(linkIface))):
			fallback = append(fallback, ips...)
		}
	}
	if len(byIface) > 0 {
		return dedup(byIface)
	}
	if len(global) > 0 {
		return dedup(global)
	}
	return dedup(fallback)
}

func isSyntheticResolverIP(s string) bool {
	if s == "100.100.100.100" {
		return true
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return false
	}
	a = a.Unmap()
	return a.Is4() && benchmark.Contains(a)
}

// parseResolvectlDNS parses `resolvectl dns` output, preferring the entry
// for iface when provided, then Global, then any link with upstream servers.
func parseResolvectlDNS(out, iface string) []string {
	var byIface, global, fallback []string
	for _, line := range strings.Split(out, "\n") {
		head, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		head = strings.TrimSpace(head)
		var ips []string
		for _, tok := range strings.Fields(rest) {
			if ip := cleanDNSAddr(tok); ip != "" && ip != "127.0.0.53" && ip != "127.0.0.54" {
				ips = append(ips, ip)
			}
		}
		if len(ips) == 0 {
			continue
		}
		switch {
		case iface != "" && strings.Contains(head, "("+iface+")"):
			byIface = append(byIface, ips...)
		case strings.EqualFold(head, "Global"):
			global = append(global, ips...)
		case len(fallback) == 0:
			fallback = append(fallback, ips...)
		}
	}
	if len(byIface) > 0 {
		return dedup(byIface)
	}
	if len(global) > 0 {
		return dedup(global)
	}
	return dedup(fallback)
}

// cleanDNSAddr strips optional systemd-resolved SNI (#host), IPv6 zone
// (%iface) and port suffixes, returning a canonical IP string or "".
func cleanDNSAddr(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.IndexByte(s, '#'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	s = strings.Trim(s, "[]")
	if net.ParseIP(s) == nil {
		return ""
	}
	return s
}

// parseIwgetid parses `iwgetid -r` output (one SSID per line).
func parseIwgetid(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			return s
		}
	}
	return ""
}

// parseNmcliWiFi parses `nmcli -t -f ACTIVE,SSID dev wifi` output and returns
// the active Wi-Fi SSID (unescaping nmcli's terse-mode \: and \\ escapes).
func parseNmcliWiFi(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		var rest string
		switch {
		case strings.HasPrefix(line, "yes:"):
			rest = line[len("yes:"):]
		case strings.HasPrefix(line, "是:"):
			rest = line[len("是:"):]
		default:
			continue
		}
		ssid := unescapeNmcli(rest)
		if ssid != "" {
			return ssid
		}
	}
	return ""
}

func unescapeNmcli(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return strings.TrimSpace(b.String())
}

// linuxWireless reports whether iface is a Wi-Fi adapter. A variable so tests
// can substitute a fake.
var linuxWireless = func(iface string) bool {
	_, err := os.Stat("/sys/class/net/" + iface + "/phy80211")
	return err == nil
}

// linuxWiFiSSID asks iwgetid, then nmcli: errWiFiName means that there is
// neither.
func linuxWiFiSSID(ctx context.Context, iface string) (string, error) {
	told := false
	for _, ask := range []struct {
		parse func(string) string
		cmd   []string
	}{
		{parseIwgetid, []string{"iwgetid", iface, "-r"}},
		{parseIwgetid, []string{"iwgetid", "-r"}},
		{parseNmcliWiFi, []string{"nmcli", "-t", "-f", "ACTIVE,SSID", "dev", "wifi"}},
	} {
		out, err := runCommand(ctx, ask.cmd[0], ask.cmd[1:]...)
		if err != nil {
			// iwgetid ends with an error off Wi-Fi, too.
			told = told || !errors.Is(err, exec.ErrNotFound) && ctx.Err() == nil
			continue
		}
		if ssid := ask.parse(out); ssid != "" {
			return ssid, nil
		}
		told = true
	}
	switch {
	case !linuxWireless(iface):
		return "", nil
	case !told:
		return "", errWiFiName
	}
	return "", ErrNotYet
}
