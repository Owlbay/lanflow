package env

import "github.com/egoist/mygo/ui"

// RouteColors color the routes after the main one, which takes the
// theme's accent, wherever routes are drawn: the exit map and the
// connection topology (docs/design.md §3.1: 系统紫、粉、青、橙). The only
// fixed hues of the desktop pages (DESIGN.md §2).
var RouteColors = []ui.Color{ui.Hex("#AF52DE"), ui.Hex("#FF2D55"), ui.Hex("#30B0C7"), ui.Hex("#FF9500")} // design-ok: 路由配色，全局唯一一处定义
