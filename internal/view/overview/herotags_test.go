package overview

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// checkedAPI is mapAPI after a check of the exits in reports.
type checkedAPI struct {
	*mapAPI
	reports map[string]model.IPReport
}

func (a *checkedAPI) Probe() model.ProbeState { return model.ProbeState{IP: a.reports} }

// TestExitTags: the kind comes from the check of 检测 or else from the ASN
// database, the quality from the check alone, and only one of this address;
// what is not known has no tag.
func TestExitTags(t *testing.T) {
	const ip = "203.0.113.9"
	report := func(ip, kind string, score int) model.IPReport {
		return model.IPReport{Addresses: []model.ExitAddress{{IP: ip, Kind: kind}},
			Sources: []model.SourceFact{{Source: model.SourceIPPure, Status: model.SourceOK, IP: ip, Score: &score}}}
	}
	stale, running := report(ip, model.IPKindResidential, 5), report(ip, model.IPKindResidential, 5)
	stale.Stale, running.Running = "x", true
	for _, tc := range []struct {
		name string
		isp  string
		rep  model.IPReport
		want []string
	}{
		{"never checked", "Vultr", model.IPReport{}, []string{"机房"}},
		{"a network nobody knows", "Example", model.IPReport{}, nil},
		{"good", "Example", report(ip, model.IPKindResidential, 5), []string{"住宅", "优"}},
		{"fair", "Vultr", report(ip, model.IPKindDatacenter, 42), []string{"机房", "一般"}},
		{"poor", "Example", report(ip, model.IPKindMobile, 90), []string{"移动网络", "差"}},
		{"disputed", "Vultr", report(ip, model.IPKindConflict, 5), []string{"优"}},
		{"another address", "Vultr", report("203.0.113.10", model.IPKindResidential, 5), []string{"机房"}},
		{"stale", "Vultr", stale, []string{"机房"}},
		{"being checked", "Vultr", running, []string{"机房"}},
	} {
		e, _ := testEnv(fake.NewInstant())
		e.API = &checkedAPI{&mapAPI{API: e.API}, map[string]model.IPReport{"东京 03": tc.rep}}
		rt := route{ExitRoute: measured("节点选择", "东京 03", atTokyo, true)}
		rt.Exit.Exit = model.EndpointInfo{IP: ip, ISP: tc.isp}
		var got []string
		for _, tag := range New(e).exitTags(&rt) {
			got = append(got, tag.text)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		rt.Exit.Source = model.LocateName
		if tags := New(e).exitTags(&rt); len(tags) > 0 {
			t.Errorf("%s: a guessed exit has %v", tc.name, tags)
		}
	}
}

// TestHeroShowsTags: the card has the tags once the exit was checked, and none
// when it is not connected.
func TestHeroShowsTags(t *testing.T) {
	api, _, _, _, tt := newConn(t, env.FormDesktop)
	if err := api.ProbeIP("东京 03", true); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("一般") {
		t.Errorf("no quality: %q", tt.Texts())
	}
	api.status = func(st *model.Status) { st.Core = model.CoreStopped }
	tt.Frame()
	if tt.HasText("一般") || tt.HasText("机房") {
		t.Errorf("not connected: %q", tt.Texts())
	}
}

// TestRouteRowsShowFlags: a route has its country's flag, and the code where
// there is no flag or no place.
func TestRouteRowsShowFlags(t *testing.T) {
	_, api, _, view := exitsPage(env.FormDesktop)
	api.exits = append(api.exits, measured("AI", "某处 01", model.Place{Country: "ZZ", City: "某处"}, false))
	tt := ui.NewTester(view, 492, 480)
	tt.Frame()
	for _, name := range []string{"日本", "香港"} {
		if r, ok := tt.Find(name); !ok || r.W != 28 || r.H != 28 {
			t.Errorf("the flag of %s: %+v (%v), %q", name, r, ok, tt.Texts())
		}
	}
	if tt.HasText("JP") || tt.HasText("HK") || !tt.HasText("ZZ") {
		t.Errorf("codes: %q", tt.Texts())
	}
}
