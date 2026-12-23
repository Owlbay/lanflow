package model

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

func TestWithProviderNodes(t *testing.T) {
	s := ProxySnapshot{MainGroup: "G", Groups: []ProxyGroup{{Name: "G"}}, Proxies: map[string]Proxy{
		"G": {Name: "G", Type: "Selector"}, "A": {Name: "A", Type: "Trojan"}}}
	before := maps.Clone(s.Proxies)
	got := s.WithProviderNodes([]ProxyProvider{
		{Name: "p", VehicleType: "HTTP", Proxies: []string{"A", "B", "G"}},
		{Name: "q", VehicleType: "File", Proxies: []string{"B", "C"}},
		{Name: "default", VehicleType: "Compatible", Proxies: []string{"DIRECT", "LANFLOW-PROBE"}},
	})
	want := maps.Clone(before)
	want["B"], want["C"] = Proxy{Name: "B", Provider: "p"}, Proxy{Name: "C", Provider: "q"}
	if !reflect.DeepEqual(got.Proxies, want) || got.MainGroup != "G" || len(got.Groups) != 1 {
		t.Errorf("%+v", got)
	}
	if !reflect.DeepEqual(s.Proxies, before) {
		t.Errorf("the snapshot was changed: %v", slices.Collect(maps.Keys(s.Proxies)))
	}
	if got := (ProxySnapshot{}).WithProviderNodes([]ProxyProvider{{Proxies: []string{"A"}}}); len(got.Proxies) != 1 {
		t.Errorf("%+v", got)
	}
}
