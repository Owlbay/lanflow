package proxies

import (
	"testing"

	"lanflow/internal/model"
)

// TestNodeCountry: a node's flag is that of the country it was measured to
// exit in, else of the one its name says.
func TestNodeCountry(t *testing.T) {
	px := model.ProxySnapshot{Proxies: map[string]model.Proxy{
		"台湾 01": {ExitCountry: "HK"}, "美国 04": {}, "Relay-7 专线": {ExitCountry: "JP"},
	}}
	for name, want := range map[string]string{
		"台湾 01": "HK", "美国 04": "US", "Relay-7 专线": "JP", "Relay-8 专线": "", "🇸🇬 新加坡 02": "SG",
	} {
		if got := nodeCountry(name, px); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
