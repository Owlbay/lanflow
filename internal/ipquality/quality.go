package ipquality

import (
	"slices"

	"lanflow/internal/model"
)

// From these scores on (0–100, higher is riskier) an address is worth a look,
// and is bad. They go for every risk source, though the scales differ: the
// highest score counts, none is made of several.
const (
	RiskSome = 35
	RiskHigh = 70
)

// RiskSources are the sources of scores and marks, in display order.
var RiskSources = []string{model.SourceIPPure, model.SourceIPQuery}

// Quality is what the risk sources and the network lists make of an address.
type Quality int

const (
	QualityUnknown Quality = iota // no source gave a score or a mark
	QualityGood
	QualityFair
	QualityPoor
)

// QualityOf judges a, an address of rep. score is the highest one given and
// source whose it is, "" where there is none. While rep is being made, or once
// it is out of date, nothing is known.
func QualityOf(rep model.IPReport, a model.ExitAddress) (q Quality, score int, source string) {
	if rep.Running || rep.Stale != "" {
		return QualityUnknown, 0, ""
	}
	marked := false
	for _, name := range RiskSources {
		for _, f := range rep.Sources {
			if f.Source != name || f.Status != model.SourceOK || f.IP != a.IP {
				continue
			}
			for _, m := range []*bool{f.VPN, f.Proxy, f.Tor} {
				marked = marked || m != nil && *m
			}
			if f.Score != nil && (source == "" || *f.Score > score) {
				score, source = *f.Score, name
			}
		}
	}
	listed := slices.ContainsFunc(a.Lists, func(h model.ListHit) bool { return h.List == "tor" || h.List == "drop" })
	switch {
	case listed, source != "" && score >= RiskHigh:
		q = QualityPoor
	case marked, source != "" && score >= RiskSome:
		q = QualityFair
	case source != "":
		q = QualityGood
	}
	return q, score, source
}
