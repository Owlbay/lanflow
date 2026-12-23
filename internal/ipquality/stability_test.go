package ipquality

import (
	"testing"

	"lanflow/internal/model"
)

func TestSumStability(t *testing.T) {
	ok := func(ip string, ms int) model.StabilitySample {
		return model.StabilitySample{OK: true, IPs: []string{ip}, Millis: ms}
	}
	const (
		a, b   = "203.0.113.1", "203.0.113.2"
		a6, b6 = "2001:db8::1", "2001:db8::2"
	)
	both := func(ips ...string) model.StabilitySample { return model.StabilitySample{OK: true, IPs: ips, Millis: 1} }
	failed := model.StabilitySample{}
	for name, c := range map[string]struct {
		in   []model.StabilitySample
		want Stability
	}{
		"none":              {nil, Stability{}},
		"all failed":        {[]model.StabilitySample{failed, failed, failed}, Stability{}},
		"steady":            {[]model.StabilitySample{ok(a, 30), ok(a, 10), ok(a, 20)}, Stability{Valid: 3, DistinctIPv4: 1, MinMillis: 10, MaxMillis: 30}},
		"one failed":        {[]model.StabilitySample{ok(a, 30), failed, ok(a, 20)}, Stability{Valid: 2, DistinctIPv4: 1, MinMillis: 20, MaxMillis: 30}},
		"first failed":      {[]model.StabilitySample{failed, ok(a, 30), ok(b, 20)}, Stability{Valid: 2, DistinctIPv4: 2, Changes: 1, MinMillis: 20, MaxMillis: 30}},
		"there and back":    {[]model.StabilitySample{ok(a, 1), ok(b, 1), ok(a, 1)}, Stability{Valid: 3, DistinctIPv4: 2, Changes: 2, MinMillis: 1, MaxMillis: 1}},
		"changed while out": {[]model.StabilitySample{ok(a, 1), failed, ok(b, 1)}, Stability{Valid: 2, DistinctIPv4: 2, Changes: 1, MinMillis: 1, MaxMillis: 1}},
		// ipify stands in for Cloudflare in the second round.
		"other family between": {[]model.StabilitySample{ok(a6, 1), ok(a, 1), ok(a6, 1)}, Stability{Valid: 3, DistinctIPv4: 1, DistinctIPv6: 1, MinMillis: 1, MaxMillis: 1}},
		"changed meanwhile":    {[]model.StabilitySample{ok(a6, 1), ok(a, 1), ok(b6, 1)}, Stability{Valid: 3, DistinctIPv4: 1, DistinctIPv6: 2, Changes: 1, MinMillis: 1, MaxMillis: 1}},
		"both in one round":    {[]model.StabilitySample{both(a6, a), both(b6, b), both(b)}, Stability{Valid: 3, DistinctIPv4: 2, DistinctIPv6: 2, Changes: 1, MinMillis: 1, MaxMillis: 1}},
	} {
		if got := SumStability(c.in); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
