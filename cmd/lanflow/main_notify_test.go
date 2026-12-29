package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/platform/notify"
)

// TestShortcutIsTheInstallers: the shortcut that gets the application ID is the
// one MyGo's installer makes, named after the app, which its uninstaller
// deletes; and the installer registers the scheme a click comes by.
func TestShortcutIsTheInstallers(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Name       string         `json:"name"`
		URLSchemes []string       `json:"urlSchemes"`
		Windows    map[string]any `json:"windows"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Name+".lnk" != notify.ShortcutName {
		t.Errorf("the installer makes %s.lnk, not %s", m.Name, notify.ShortcutName)
	}
	for key := range m.Windows {
		if key != "installerInclude" {
			t.Errorf("windows.%s: does the shortcut still have the app's name?", key)
		}
	}
	scheme, _, _ := strings.Cut(notify.Link("conn"), ":")
	if !slices.Contains(m.URLSchemes, scheme) {
		t.Errorf("%s: is not registered", scheme)
	}
}
