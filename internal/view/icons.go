package view

import (
	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// pageIcons maps sidebar pages to their icon names.
var pageIcons = map[string]string{
	"overview": "overview", "proxies": "proxies", "subs": "subs", "conns": "conns",
	"logs": "logs", "rules": "rules", "net": "net", "stats": "stats", "probe": "probe", "capture": "capture", "aggregate": "layers", "settings": "settings",
}

// Icon returns the SVG of a named icon, nil if unknown.
func Icon(name string) *ui.SVG { return env.Icon(name) }
