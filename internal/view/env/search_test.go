package env_test

import (
	"image"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// searchPage is a search field over rows that make the page scroll.
func searchPage(t *testing.T, query *string) (*ui.Tester, *phoneSystem) {
	t.Helper()
	tt := frame(env.FormPhone, false, ui.Preferences{}, func(c *ui.Context) {
		ui.Scroll(c).Fill().Padding(20).Children(func() {
			env.SearchBox(c, query, "搜索主机")
			ui.Box(c).Height(2000).Shrink(0)
		})
	})
	return tt, systemOf(t, tt)
}

func rest(tt *ui.Tester) {
	for range 3 {
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
	}
}

// traitsOf is what tt's keyboard is told of the text, by name, and how often
// MyGo asked for it to show.
func traitsOf(t *testing.T, tt *ui.Tester) (traits map[string]int64, shows uint64) {
	t.Helper()
	ime := hidden(t, tt, "ime")
	v := ime.FieldByName("Traits")
	traits = map[string]int64{}
	for i := range v.NumField() {
		switch f := v.Field(i); {
		case f.CanInt():
			traits[v.Type().Field(i).Name] = f.Int()
		case f.CanUint():
			traits[v.Type().Field(i).Name] = int64(f.Uint())
		}
	}
	return traits, ime.FieldByName("ShowKeyboard").Uint()
}

// TestAndroidSearchLetters: the keyboard gives a search the letters one by one
// on Android, and is left as it is elsewhere.
func TestAndroidSearchLetters(t *testing.T) {
	for _, android := range []bool{false, true} {
		env.AsAndroid(android, func() {
			query := ""
			tt, _ := searchPage(t, &query)
			if err := tt.Click("搜索主机"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			got, _ := traitsOf(t, tt)
			// platform.AutocorrectOff and CapitalizeNone, as env.AddressKeys sets them.
			if plain := got["Autocorrect"] == 0 && got["Capitalize"] == 0; plain == android {
				t.Errorf("android %v: %v", android, got)
			}
			if android && (got["Autocorrect"] != 2 || got["Capitalize"] != 1 || got["Keyboard"] != 0) {
				t.Errorf("the keyboard is told %v", got)
			}
		})
	}
}

// TestAndroidSearchKeyboardBack: a quick tap on a search field that has had the
// focus brings the keyboard back that was put away, and leaves one that is up.
// Android shows it when MyGo asks or the traits change (SurfaceWindow.kt).
func TestAndroidSearchKeyboardBack(t *testing.T) {
	env.AsAndroid(true, func() {
		for _, value := range []string{"", "git"} {
			query := value
			tt, _ := searchPage(t, &query)
			r, _ := tt.Access("搜索主机")
			for name, x := range map[string]float32{"text": r.Bounds.X + r.Bounds.W/2, "icon": r.Bounds.X + 20} {
				tap := func() {
					tt.Advance(time.Second)
					tt.FingerDown(x, r.Bounds.Y+r.Bounds.H/2)
					tt.FingerUp(x, r.Bounds.Y+r.Bounds.H/2)
					rest(tt)
				}
				tap()
				if up, _ := tt.TextInputActive(); !up {
					t.Fatalf("%q, %s: the first tap brings no keyboard", value, name)
				}
				tt.SetInsets(0, 0, 160, 0) // it is up
				rest(tt)
				was, shows := traitsOf(t, tt)
				tap()
				if now, n := traitsOf(t, tt); !reflect.DeepEqual(now, was) || n != shows {
					t.Errorf("%q, %s: a tap restarts the keyboard that is up: %v, was %v", value, name, now, was)
				}
				tt.SetInsets(0, 0, 0, 0) // the user put it away
				rest(tt)
				for i := range 3 {
					was, shows := traitsOf(t, tt)
					tap()
					now, n := traitsOf(t, tt)
					if reflect.DeepEqual(now, was) && n == shows {
						t.Errorf("%q, %s: tap %d does not bring the keyboard back", value, name, i+1)
					}
					if now["Autocorrect"] != was["Autocorrect"] || now["Capitalize"] != was["Capitalize"] {
						t.Errorf("%q, %s: another keyboard, %v for %v", value, name, now, was)
					}
				}
			}
			if query != value {
				t.Errorf("the taps change %q to %q", value, query)
			}
		}
	})
}

// TestAndroidSearchLook: it looks as the search field of the other systems, with
// a text that is too long as well, and on every ground.
func TestAndroidSearchLook(t *testing.T) {
	for _, p := range []ui.Preferences{{}, {HighContrast: true}} {
		for _, dark := range []bool{false, true} {
			for _, value := range []string{"", "git", strings.Repeat("github.com ", 9)} {
				for _, focus := range []bool{false, true} {
					var shots []*image.RGBA
					for _, android := range []bool{false, true} {
						env.AsAndroid(android, func() {
							query := value
							tt := frame(env.FormPhone, dark, p, func(c *ui.Context) {
								ui.Column(c).Padding(20).Children(func() {
									f := env.SearchBox(c, &query, "搜索主机")
									if focus {
										f.AutoFocus()
									}
								})
							})
							tt.Frame()
							if r, _ := tt.Access("搜索主机"); r.Focused != focus {
								t.Fatalf("focus %v: %+v", focus, r)
							}
							shots = append(shots, tt.Image())
						})
					}
					off, first := 0, image.Point{}
					for i := range shots[0].Pix {
						if d := int(shots[0].Pix[i]) - int(shots[1].Pix[i]); d > 40 || d < -40 {
							if off++; off == 1 {
								first = image.Pt(i%shots[0].Stride/4, i/shots[0].Stride)
							}
						}
					}
					if off > 60 { // the icon alone is over 140; text and caret are a fraction of a pixel lower
						t.Errorf("%+v dark %v %q focus %v: %d differ, the first at %v", p, dark, value, focus, off, first)
					}
				}
			}
		}
	}
}

// TestAndroidSearchClears: what clears the field is where the field is, and
// nowhere once that has scrolled away.
func TestAndroidSearchClears(t *testing.T) {
	env.AsAndroid(true, func() {
		for _, scrolled := range []float32{0, 30, 60, 100} { // the field is at 60 to 104, under a bar of 40
			query, above := "git", 0
			tt := frame(env.FormPhone, false, ui.Preferences{}, func(c *ui.Context) {
				ui.Column(c).Fill().Children(func() {
					if ui.Box(c).Height(40).FillWidth().Clicked() {
						above++
					}
					ui.Scroll(c).Grow(1).Basis(0).Padding(20).Children(func() {
						env.SearchBox(c, &query, "搜索主机")
						ui.Box(c).Height(2000).Shrink(0)
					})
				})
			})
			tt.Scroll(200, 200, 0, scrolled)
			rest(tt)
			tap := func(y float32) {
				tt.ClickAt(380-22, y)
				rest(tt)
			}
			if tap(38); above != 1 || query != "git" {
				t.Errorf("scrolled by %v: the bar got %d clicks, the field has %q", scrolled, above, query)
			}
			if tap(150); query != "git" {
				t.Errorf("scrolled by %v: cleared from below", scrolled)
			}
			if tap(62); (query == "") != (scrolled < 40) {
				t.Errorf("scrolled by %v: the field has %q", scrolled, query)
			}
		}
	})
}
