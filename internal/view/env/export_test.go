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

// AsAndroid has the fields as Android's keyboards need them while fn runs.
func AsAndroid(on bool, fn func()) {
	was := android
	defer func() { android = was }()
	android = on
	fn()
}

// WithoutFlags is Shown on a system that draws the flags draws tells.
func WithoutFlags(s string, draws func(flag string) bool) string { return withoutFlags(s, draws) }

// ShownMost is how many texts Shown keeps at most, ShownKept how many it does.
const ShownMost = shownMost

func ShownKept() int {
	shownMu.Lock()
	defer shownMu.Unlock()
	return len(shown)
}
