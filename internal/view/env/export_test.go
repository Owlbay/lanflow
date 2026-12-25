package env

// EachAccent runs fn with each accent as the current one.
func EachAccent(fn func(id string)) {
	was := palettes.Load()
	defer palettes.Store(was)
	for _, p := range was.all {
		palettes.Store(&paletteTable{all: was.all, now: p})
		fn(p.id)
	}
}

// LevelSource is the SVG of a level icon.
var LevelSource = levelSource
