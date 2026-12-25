package ipquality

import (
	"testing"

	"lanflow/internal/model"
)

func TestQualityOf(t *testing.T) {
	const ip = "203.0.113.9"
	fact := func(source string, score int) model.SourceFact {
		return model.SourceFact{Source: source, Status: model.SourceOK, IP: ip, Score: new(score)}
	}
	marked := model.SourceFact{Source: model.SourceIPQuery, Status: model.SourceOK, IP: ip, VPN: new(true)}
	other := fact(model.SourceIPPure, 90)
	other.IP = "203.0.113.10"
	failed := fact(model.SourceIPPure, 90)
	failed.Status = model.SourceTimeout
	for _, tc := range []struct {
		name   string
		rep    model.IPReport
		list   string
		want   Quality
		score  int
		source string
	}{
		{name: "nothing asked"},
		{name: "low", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, 0)}}, want: QualityGood, source: model.SourceIPPure},
		{name: "the highest counts", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, 8), fact(model.SourceIPQuery, RiskSome)}},
			want: QualityFair, score: RiskSome, source: model.SourceIPQuery},
		{name: "high", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, RiskHigh)}}, want: QualityPoor, score: RiskHigh, source: model.SourceIPPure},
		{name: "a mark without a score", rep: model.IPReport{Sources: []model.SourceFact{marked}}, want: QualityFair},
		{name: "a mark beside a low score", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, 5), marked}}, want: QualityFair, score: 5, source: model.SourceIPPure},
		{name: "on a list", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, 5)}}, list: "drop", want: QualityPoor, score: 5, source: model.SourceIPPure},
		{name: "a harmless list", rep: model.IPReport{Sources: []model.SourceFact{fact(model.SourceIPPure, 5)}}, list: "aws", want: QualityGood, score: 5, source: model.SourceIPPure},
		{name: "about another address", rep: model.IPReport{Sources: []model.SourceFact{other}}},
		{name: "no answer", rep: model.IPReport{Sources: []model.SourceFact{failed}}},
		{name: "running", rep: model.IPReport{Running: true, Sources: []model.SourceFact{fact(model.SourceIPPure, 5)}}},
		{name: "stale", rep: model.IPReport{Stale: "x", Sources: []model.SourceFact{fact(model.SourceIPPure, 5)}}},
	} {
		a := model.ExitAddress{IP: ip}
		if tc.list != "" {
			a.Lists = []model.ListHit{{List: tc.list}}
		}
		if q, score, source := QualityOf(tc.rep, a); q != tc.want || score != tc.score || source != tc.source {
			t.Errorf("%s: %v, %d of %q; want %v, %d of %q", tc.name, q, score, source, tc.want, tc.score, tc.source)
		}
	}
}
