package app

import (
	"context"
	"net"
	"net/netip"
	"os"
	"regexp"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// What the leak check (leak.go) needs to know besides its measurements:
// who takes this machine's traffic, which addresses are its own, and
// whether a result still describes the present.

// ---- how long a result holds ----

// leakBasis is what a leak check was made under. A result says nothing
// about another one.
type leakBasis struct {
	tun, sysProxy  bool
	mode           model.Mode
	iface, gateway string // "" when not known: not compared
}

func (s *Service) leakBasisLocked() leakBasis {
	return leakBasis{tun: s.state.st.TUN, sysProxy: s.state.st.SystemProxy, mode: s.state.st.Mode,
		iface: s.state.net.Interface, gateway: s.state.net.Gateway}
}

func (b leakBasis) same(o leakBasis) bool {
	other := func(a, b string) bool { return a != "" && b != "" && a != b }
	return b.tun == o.tun && b.sysProxy == o.sysProxy && b.mode == o.mode && !other(b.iface, o.iface) && !other(b.gateway, o.gateway)
}

// staleLeak voids the leak check in progress, whoever started it, and marks
// the result there is as outdated for reason ("" = the general wording).
// Call it without mu when the network changed or the core was restarted or
// reloaded, before the 检测 runs are ended: their own leak check then says
// why it stopped.
func (s *Service) staleLeak(reason string) {
	if reason == "" {
		reason = i18n.T("网络或设置已变化，请重新检测")
	}
	s.mu.Lock()
	voided := s.endLeakLocked(s.state.leakGen)
	lk := &s.state.leak
	changed := voided
	switch {
	case len(lk.Items) > 0 && lk.Stale == "":
		lk.Stale, changed = reason, true
	case len(lk.Items) == 0 && voided:
		lk.Error = reason
	}
	s.mu.Unlock()
	if changed {
		s.em.emit(TopicNet)
	}
}

// ---- who takes the traffic ----

// routeOwner is who carries this machine's traffic to the Internet.
type routeOwner int

const (
	routeUnknown routeOwner = iota // it could not be told
	routePlain                     // no TUN: it leaves directly
	routeOurs                      // Lanflow's TUN, on a phone its VPN
	routeOther                     // another program's TUN
)

// leakPath is the way traffic takes, as the routing table has it.
type leakPath struct {
	phone  bool // Lanflow's VPN stands where a desktop has the TUN; it is up
	tun    bool // Lanflow's TUN (VPN) is on
	v4, v6 routeOwner
	other  string // the other TUN's interface, "" when there is none
	// v6Known: the IPv6 routing table was read; v6Iface is the interface
	// besides a TUN that has an IPv6 default route, "" when there is none.
	v6Known bool
	v6Iface string
}

// noV6 reports that the routing table has no way out over IPv6.
func (p leakPath) noV6() bool { return p.v6Known && p.v6Iface == "" && p.v6 == routePlain }

// otherTUNNotice words the line above the results, "" without another TUN.
func (p leakPath) otherTUNNotice() string {
	if p.other == "" {
		return ""
	}
	return i18n.Tf("另一个 TUN（%s）正在接管本机流量。请先关闭那个软件的 TUN 再检测。", p.other)
}

// The default route is asked for with an address of each of the networks
// the check talks to (Cloudflare's and Google's), one in each half of the
// address space, since a TUN takes over with several narrower routes.
var routeSamples = []netip.Addr{netip.MustParseAddr("104.16.0.1"), netip.MustParseAddr("142.250.0.1")}

// ifaceExists reports whether the system has an interface of that name; a
// variable so that tests need no such interface.
var ifaceExists = func(name string) bool {
	_, err := net.InterfaceByName(name)
	return err == nil
}

func (s *Service) leakPath(ctx context.Context, tun bool, rt leakRuntime) leakPath {
	if onPhone() {
		// The core is the VPN, and a phone has one VPN at a time, which takes
		// the default routes: IPv6's too when the config has it on.
		p := leakPath{phone: true, tun: true, v4: routeOurs}
		if rt.read && rt.ipv6 {
			p.v6Known, p.v6 = true, routeOurs
		}
		return p
	}
	p := leakPath{tun: tun}
	classify := func(iface string, isTUN bool) routeOwner {
		switch {
		case tun && rt.device != "" && strings.EqualFold(iface, rt.device):
			return routeOurs
		case !isTUN:
			return routePlain
		case tun && (rt.device == "" || !ifaceExists(rt.device)):
			return routeUnknown // ours may have got another name
		}
		p.other = iface
		return routeOther
	}
	p.v4 = s.routeOwner(ctx, routeSamples, classify)
	if !tun && p.v4 != routeOther {
		if name, found := s.d.otherTUN(ctx); found {
			p.v4, p.other = routeOther, name
		}
	}
	if s.d.v6Route != nil {
		if r := s.d.v6Route(ctx); r.Known {
			p.v6Known, p.v6Iface, p.v6 = true, r.Interface, routePlain
			if r.ViaTUN {
				p.v6 = classify(r.TUN, true)
			}
		}
	}
	return p
}

// routeOwner is who carries the traffic to every one of addrs, routeUnknown
// when they differ.
func (s *Service) routeOwner(ctx context.Context, addrs []netip.Addr, classify func(iface string, isTUN bool) routeOwner) routeOwner {
	if s.d.routeTo == nil || len(addrs) == 0 {
		return routeUnknown
	}
	var owner routeOwner
	for i, a := range addrs {
		r, err := s.d.routeTo(ctx, a)
		if err != nil || r.Interface == "" {
			return routeUnknown
		}
		o := classify(r.Interface, r.TUN)
		if i > 0 && o != owner {
			return routeUnknown
		}
		owner = o
	}
	return owner
}

// dnsIntoTUN reports that the system's DNS servers are all reached through
// Lanflow's TUN, where the core answers the queries.
func (s *Service) dnsIntoTUN(ctx context.Context, p leakPath, rt leakRuntime, servers []string) bool {
	if p.phone {
		return true // the VPN names the system's DNS server, inside itself
	}
	if !p.tun || rt.device == "" {
		return false
	}
	var addrs []netip.Addr
	for _, sv := range servers {
		a, err := netip.ParseAddr(strings.TrimSpace(sv))
		if err != nil {
			return false
		}
		addrs = append(addrs, a)
	}
	return s.routeOwner(ctx, addrs, func(iface string, isTUN bool) routeOwner {
		if strings.EqualFold(iface, rt.device) && (isTUN || ifaceExists(rt.device)) {
			return routeOurs
		}
		return routeUnknown
	}) == routeOurs
}

// leakRuntime is what the check reads from the config the core runs.
type leakRuntime struct {
	read   bool
	ipv6   bool
	device string // the TUN interface's name, "" when the core picks it
}

var darwinTUNName = regexp.MustCompile(`^utun\d+$`)

func (s *Service) leakRuntime() leakRuntime {
	var doc struct {
		IPv6 bool `yaml:"ipv6"`
		TUN  struct {
			Device string `yaml:"device"`
		} `yaml:"tun"`
	}
	data, err := os.ReadFile(s.runtime)
	rt := leakRuntime{read: err == nil && yaml.Unmarshal(data, &doc) == nil}
	rt.ipv6, rt.device = doc.IPv6, strings.TrimSpace(doc.TUN.Device)
	if rt.device == "" {
		switch runtime.GOOS {
		case "darwin":
			rt.device = profile.TUNDevice
		case "windows":
			rt.device = profile.WindowsTUNDevice
		case "linux":
			rt.device = profile.LinuxTUNDevice
		default:
			rt.device = "Meta" // Mihomo's own default
		}
	}
	if runtime.GOOS == "darwin" && !darwinTUNName.MatchString(rt.device) {
		rt.device = "" // the core does not use such a name and picks one
	}
	return rt
}

// ---- this machine's addresses ----

// ownAddrs are the addresses this machine is known by on the Internet: the
// public one measured over the physical interface, and the public ones its
// interfaces have.
type ownAddrs struct {
	public netip.Addr   // You(), invalid when unknown
	ifaces []netip.Addr // of every interface
}

func (s *Service) ownAddrs(you string) ownAddrs {
	a, _ := netip.ParseAddr(you)
	o := ownAddrs{public: a.Unmap()}
	if s.d.localAddrs != nil {
		o.ifaces = s.d.localAddrs()
	}
	return o
}

// has reports whether a is this machine's. IPv6 hosts leave from addresses
// that change; the network they are in, a /64, stays.
func (o ownAddrs) has(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	near := func(b netip.Addr) bool {
		if !b.IsValid() || a.Is4() != b.Is4() {
			return false
		}
		return a == b || a.Is6() && netip.PrefixFrom(b, 64).Contains(a)
	}
	if near(o.public) {
		return true
	}
	for _, b := range o.ifaces {
		if near(b) {
			return true
		}
	}
	return false
}

// known reports whether enough is known of this machine's addresses of a's
// family to say that a, which has() does not find, is another's.
func (o ownAddrs) known(a netip.Addr, p leakPath) bool {
	if a.Is4() {
		return o.public.Is4()
	}
	if o.public.Is6() || p.v6Known && p.v6Iface == "" { // no IPv6 but a TUN's
		return true
	}
	for _, b := range o.ifaces {
		if b.Is6() {
			return true
		}
	}
	return false
}
