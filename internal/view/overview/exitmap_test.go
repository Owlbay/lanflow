package overview

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/model"
)

// TestProxyCommand: bash/zsh on macOS and Linux (a Linux user got the
// PowerShell line before), PowerShell on Windows.
func TestProxyCommand(t *testing.T) {
	const posix = "export https_proxy=http://127.0.0.1:7890 http_proxy=http://127.0.0.1:7890 all_proxy=socks5://127.0.0.1:7890"
	for _, goos := range []string{"darwin", "linux", "freebsd"} {
		if got := ProxyCommand(7890, goos); got != posix {
			t.Errorf("%s command %q", goos, got)
		}
	}
	if got := ProxyCommand(0, "windows"); got != `$env:HTTPS_PROXY="http://127.0.0.1:7890"; $env:HTTP_PROXY="http://127.0.0.1:7890"; $env:ALL_PROXY="socks5://127.0.0.1:7890"` {
		t.Errorf("windows command %q", got)
	}
}

func TestExitGlidesToNewCity(t *testing.T) {
	tokyo := model.Place{Country: "JP", City: "东京", Lat: 35.68, Lon: 139.69}
	hk := model.Place{Country: "HK", City: "香港", Lat: 22.3, Lon: 114.17}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := &flow{}
	if pl, moving := f.place(tokyo, now, false); moving || pl != tokyo {
		t.Fatalf("first place should jump: %v %v", pl, moving)
	}
	// Switching node: halfway through the glide the marker is between the cities.
	pl, moving := f.place(hk, now.Add(time.Second), false)
	if !moving || pl.Lat != tokyo.Lat {
		t.Fatalf("glide should start at the old place: %+v moving=%v", pl, moving)
	}
	pl, moving = f.place(hk, now.Add(time.Second+glideDur/2), false)
	if !moving || pl.Lat <= hk.Lat || pl.Lat >= tokyo.Lat || pl.Lon <= hk.Lon || pl.Lon >= tokyo.Lon {
		t.Errorf("midway place %+v should lie between 香港 and 东京", pl)
	}
	if pl.City != "香港" {
		t.Errorf("label should be the target city, got %q", pl.City)
	}
	pl, moving = f.place(hk, now.Add(time.Second+glideDur), false)
	if moving || pl != hk {
		t.Errorf("after the glide: %+v moving=%v", pl, moving)
	}
	// Reduced motion jumps.
	f = &flow{}
	f.place(tokyo, now, true)
	if pl, moving := f.place(hk, now.Add(time.Second), true); moving || pl != hk {
		t.Errorf("reduced motion should jump: %+v %v", pl, moving)
	}
}

func TestLerpPlaceShortestWay(t *testing.T) {
	a := model.Place{Lat: 35, Lon: 170}
	b := model.Place{Lat: 35, Lon: -170}
	m := lerpPlace(a, b, 0.5)
	if math.Abs(math.Abs(m.Lon)-180) > 0.01 {
		t.Errorf("midpoint across the antimeridian should be at ±180, got %v", m.Lon)
	}
}

func TestExpiryText(t *testing.T) {
	th := &ui.Theme{}
	th.Danger, th.Warning, th.TextMuted = ui.Hex("#FF3B30"), ui.Hex("#FF9500"), ui.Hex("#8E8E93")
	now := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	if s, c := expiryText(now.Add(-time.Hour), now, th); s != "已过期" || c != th.Danger {
		t.Errorf("expired: %q %v", s, c)
	}
	if s, c := expiryText(now.Add(3*24*time.Hour), now, th); s != "到期 2026-11-12" || c != th.Warning {
		t.Errorf("soon: %q %v", s, c)
	}
	if s, c := expiryText(now.Add(90*24*time.Hour), now, th); s != "到期 2027-02-07" || c != th.TextMuted {
		t.Errorf("later: %q %v", s, c)
	}
}

// TestPathNoteStyling: only a contradiction is an orange warning; a relay
// or chain note of a measured exit is muted information, and a path note
// of a name-guessed exit is not shown (docs/design.md §5.1 名不副实提示,
// docs/exit-map.md §4A).
func TestPathNoteStyling(t *testing.T) {
	th := ui.LightTheme()
	note, col := pathNote(model.ExitInfo{Source: model.LocateProbe, Path: model.PathSuspicious, PathNote: "名称为台湾，实测出口在香港"}, th)
	if note != "名称为台湾，实测出口在香港" || col != th.Warning {
		t.Errorf("suspicious: %q %v", note, col)
	}
	note, col = pathNote(model.ExitInfo{Source: model.LocateProbe, Path: model.PathRelay, PathNote: "入口 上海 中国电信 → 落地 洛杉矶"}, th)
	if note != "经中转 · 入口 上海 中国电信 → 落地 洛杉矶" || col != th.TextMuted {
		t.Errorf("relay: %q %v", note, col)
	}
	note, col = pathNote(model.ExitInfo{Source: model.LocateProbe, Path: model.PathChain, PathNote: "3 跳链式代理"}, th)
	if note != "3 跳链式代理" || col != th.TextMuted {
		t.Errorf("chain: %q %v", note, col)
	}
	if note, _ = pathNote(model.ExitInfo{Source: model.LocateName, Path: model.PathRelay, PathNote: "入口 上海 → 落地 香港"}, th); note != "" {
		t.Errorf("name-guessed relay shown: %q", note)
	}
	if note, _ = pathNote(model.ExitInfo{Source: model.LocateProbe, Path: model.PathDirect}, th); note != "" {
		t.Errorf("empty note shown: %q", note)
	}
}

// TestFitMemo: the framing is computed again only when its inputs change.
func TestFitMemo(t *testing.T) {
	var m fitMemo
	you := model.Place{City: "上海", Lat: 31.2, Lon: 121.5}
	exits := []model.Place{{City: "东京", Lat: 35.7, Lon: 139.7}}
	a := m.fit(you, exits, nil, 400, 300)
	exits[0].Lat = 0 // the memo keeps its own copy
	exits[0].Lat = 35.7
	if b := m.fit(you, exits, nil, 400, 300); b != a {
		t.Fatalf("same inputs, new framing: %+v vs %+v", a, b)
	}
	if want := fitGlobe(you, exits, nil, 400, 300); a != want {
		t.Fatalf("memo %+v, fitGlobe %+v", a, want)
	}
	exits = append(exits, model.Place{City: "香港", Lat: 22.3, Lon: 114.2})
	if c := m.fit(you, exits, nil, 400, 300); c == a || c != fitGlobe(you, exits, nil, 400, 300) {
		t.Fatalf("a new exit must frame again: %+v", c)
	}
}

func TestMergeRoutesBySharedNode(t *testing.T) {
	la := model.Place{Country: "US", City: "洛杉矶", Lat: 34.05, Lon: -118.24}
	guess := model.ExitInfo{Node: "dmit", Place: &la, Source: model.LocateName}
	probed := model.ExitInfo{Node: "dmit", Place: &la, Source: model.LocateProbe}
	rs := mergeRoutes([]model.ExitRoute{
		{Group: "漏网之鱼", Node: "dmit", Exit: guess, Speed: 10, Connections: 2},
		{Group: "DIRECT", Node: "DIRECT", Speed: 5, Connections: 18},
		{Group: "节点选择", Node: "dmit", Exit: probed, Speed: 20, Connections: 1, Main: true},
		{Group: "谷歌服务", Node: "dmit", Exit: guess, Speed: 30, Connections: 4},
		{Group: "未解析", Node: ""},
		{Group: "也未解析", Node: ""},
	})
	if len(rs) != 4 {
		t.Fatalf("want 4 routes (dmit, DIRECT, two unresolved), got %d: %+v", len(rs), rs)
	}
	m := rs[0]
	if m.Group != "节点选择" || !m.Main {
		t.Errorf("main group should name the merged route and lead: %+v", m)
	}
	if len(m.Groups) != 3 || m.Groups[0] != "漏网之鱼" || m.Groups[2] != "谷歌服务" {
		t.Errorf("groups %v", m.Groups)
	}
	if m.Speed != 60 || m.Connections != 7 {
		t.Errorf("sums speed=%d conns=%d", m.Speed, m.Connections)
	}
	if m.Exit.Source != model.LocateProbe {
		t.Error("a measured exit wins over a guessed one")
	}
	if m.connsQuery() != "dmit" || rs[1].connsQuery() != "DIRECT" {
		t.Errorf("conns query %q %q", m.connsQuery(), rs[1].connsQuery())
	}
	if rs[1].merged() || rs[2].merged() {
		t.Error("single groups are not merged")
	}
}
