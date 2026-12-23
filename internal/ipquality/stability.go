package ipquality

import (
	"net/netip"
	"slices"

	"lanflow/internal/model"
)

// Stability is what the rounds of a ProbeStability observed.
type Stability struct {
	Valid int // rounds that got an address
	// DistinctIPv4 and DistinctIPv6 count the addresses seen; one of each is
	// an exit with both, not a change.
	DistinctIPv4, DistinctIPv6 int
	// Changes counts the valid rounds that saw another address than the last
	// round that saw one of the same family: neither a failed round nor
	// ipify answering with IPv4 between two IPv6 rounds is a change.
	Changes              int
	MinMillis, MaxMillis int // of the valid rounds, 0 without one
}

// SumStability sums up samples, which are in the order they were made.
func SumStability(samples []model.StabilitySample) Stability {
	var out Stability
	last := map[int][]string{} // by family
	seen := map[string]bool{}
	for _, s := range samples {
		if !s.OK {
			continue
		}
		changed := false
		for family, ips := range families(s.IPs) {
			changed = changed || last[family] != nil && !slices.Equal(ips, last[family])
			last[family] = ips
			for _, ip := range ips {
				if seen[ip] {
					continue
				}
				seen[ip] = true
				if family == 6 {
					out.DistinctIPv6++
				} else {
					out.DistinctIPv4++
				}
			}
		}
		if changed {
			out.Changes++
		}
		if out.Valid == 0 || s.Millis < out.MinMillis {
			out.MinMillis = s.Millis
		}
		out.MaxMillis = max(out.MaxMillis, s.Millis)
		out.Valid++
	}
	return out
}

// families splits ips into those of IPv4 (4) and IPv6 (6).
func families(ips []string) map[int][]string {
	out := map[int][]string{}
	for _, ip := range ips {
		a, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		family := 6
		if a.Unmap().Is4() {
			family = 4
		}
		out[family] = append(out[family], ip)
	}
	return out
}
