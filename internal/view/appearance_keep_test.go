package view

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
)

// TestKeepAppearance: keeping an appearance never waits, and what is written
// last is what was set last, whatever came while a write was under way and
// whether or not it worked.
func TestKeepAppearance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var wrote []string
		gate := make(chan error)
		k := appearanceKeeper{write: func(v string) error {
			wrote = append(wrote, v)
			return <-gate
		}}
		k.keep("dark")
		synctest.Wait()
		k.keep("light")
		k.keep("system")
		k.keep("light")
		gate <- errors.New("no")
		gate <- nil
		synctest.Wait()
		if want := []string{"dark", "light"}; !slices.Equal(wrote, want) {
			t.Fatalf("wrote %v, want %v", wrote, want)
		}

		// Set back while the other value is being written.
		k.keep("dark")
		synctest.Wait()
		k.keep("light")
		gate <- nil
		gate <- nil
		synctest.Wait()
		if want := []string{"dark", "light", "dark", "light"}; !slices.Equal(wrote, want) {
			t.Fatalf("wrote %v, want %v", wrote, want)
		}
	})
}
