//go:build darwin && !ios

package netinfo

import (
	"context"
	"errors"
	"testing"

	"github.com/ebitengine/purego/objc"
)

// TestWiFiNameWithoutANetwork: no default route is no other network, nor is
// one through a tunnel alone. Neither gets as far as CoreWLAN.
func TestWiFiNameWithoutANetwork(t *testing.T) {
	was := runCommand
	t.Cleanup(func() { runCommand = was })
	for name, c := range map[string]struct {
		route string
		want  error
	}{
		"no route": {"route: writing to routing socket: not in table\n", ErrNoNetwork},
		"a tunnel": {"   route to: default\n  interface: utun7\n", ErrNotYet},
	} {
		runCommand = func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "route" {
				return c.route, nil
			}
			return "", nil
		}
		if got, err := wifiName(context.Background()); got != "" || !errors.Is(err, c.want) {
			t.Errorf("%s: %q, %v, want %v", name, got, err, c.want)
		}
	}
}

// TestCoreWLANHasTheMethods: a selector that is not there ends the process. It
// calls none of them.
func TestCoreWLANHasTheMethods(t *testing.T) {
	if err := loadCoreWLAN(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		class, method string
		of            string // respondsToSelector: asks the class, the other one its instances
	}{
		{"CWWiFiClient", "sharedWiFiClient", "respondsToSelector:"},
		{"CWWiFiClient", "interfaceNames", "respondsToSelector:"},
		{"CWWiFiClient", "interfaceWithName:", "instancesRespondToSelector:"},
		{"CWInterface", "ssid", "instancesRespondToSelector:"},
		{"NSArray", "containsObject:", "instancesRespondToSelector:"},
	} {
		if !objc.Send[bool](objc.ID(objc.GetClass(m.class)), objc.RegisterName(m.of), objc.RegisterName(m.method)) {
			t.Errorf("%s has no %s", m.class, m.method)
		}
	}
}
