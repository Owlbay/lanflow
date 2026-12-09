package model

import "time"

// Override sources (Override.Source).
const (
	OverrideLocal = "local" // text written or imported from a file
	OverrideURL   = "url"   // text downloaded from URL, refreshed by API.UpdateOverrideEntry
)

// Override types (Override.Type). An empty Type means OverrideYAML, so
// lists written before scripts existed keep working.
const (
	OverrideYAML = "yaml" // merged into the document as YAML (the default)
	OverrideJS   = "js"   // run as a JavaScript script: main(config, profileName) returns the config
)

// Override is one entry of the ordered override list (docs/design.md
// §6.9). Composition applies, in list order, the enabled overrides a
// subscription selects (Subscription.Overrides) and every enabled global
// one, after the subscription and before Lanflow's own settings.
//
// Two IDs are special, for configurations written by older versions: the
// entry "global" is the former single global override, and an entry whose
// ID is a subscription's ID is that subscription's former override.
type Override struct {
	ID      string
	Name    string
	Enabled bool
	Global  bool   // applies to every subscription
	Source  string // OverrideLocal or OverrideURL
	URL     string // for Source == OverrideURL
	// Type is OverrideYAML (empty means this too) or OverrideJS.
	Type string `json:",omitempty"`
	// Text is the YAML override, or the script when Type is OverrideJS.
	Text      string
	UpdatedAt time.Time
}

// IsScript reports whether the entry holds a JavaScript override.
func (o Override) IsScript() bool { return o.Type == OverrideJS }
