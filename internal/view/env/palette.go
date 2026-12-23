package env

import "github.com/egoist/mygo/ui"

// RouteColors are the light appearance's colors of the routes after the main
// one. Only for the exit map and the connection topology until they take
// their colors from RouteColorsFor, which knows the appearance.
var RouteColors = append([]ui.Color{lightTokens.Up}, routeHues[:]...)
