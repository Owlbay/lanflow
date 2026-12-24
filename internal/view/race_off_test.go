//go:build !race

package view

// raceEnabled is set where the tests run under the race detector, which
// slows a frame several times over.
const raceEnabled = false
