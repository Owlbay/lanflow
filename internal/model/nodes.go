package model

import (
	"maps"
	"strings"
)

// WithProviderNodes returns s with the nodes of provs among its Proxies: the
// core lists those under its proxy providers only, and in s just their names
// as members of groups. Of these nodes no more than the name and the provider
// is known. A name that s has already keeps its entry, as the core resolves
// it: a node of the configuration comes before a provider's. s is unchanged.
func (s ProxySnapshot) WithProviderNodes(provs []ProxyProvider) ProxySnapshot {
	copied := false
	for _, pv := range provs {
		// The core also shows as providers what the configuration itself and
		// its groups list, groups and Lanflow's own outbounds included.
		if strings.EqualFold(pv.VehicleType, "Compatible") {
			continue
		}
		for _, n := range pv.Proxies {
			if _, ok := s.Proxies[n]; ok {
				continue
			}
			if !copied {
				s.Proxies, copied = maps.Clone(s.Proxies), true
				if s.Proxies == nil {
					s.Proxies = map[string]Proxy{}
				}
			}
			s.Proxies[n] = Proxy{Name: n, Provider: pv.Name}
		}
	}
	return s
}

// BuiltinProxy reports whether name is one of the core's own outbounds, no
// node: COMPATIBLE stands in a group whose providers have no node (yet).
func BuiltinProxy(name string) bool {
	switch name {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE":
		return true
	}
	return false
}
