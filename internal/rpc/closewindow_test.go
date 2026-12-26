package rpc_test

import (
	"context"
	"path/filepath"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/app/remote"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// TestPatchCloseWindow: a patch may have what closing the window does under its
// old name, or both, of which the new one counts. What is stored is what was
// said to change, and undoing it brings back what there was, be it that the user
// had not chosen.
func TestPatchCloseWindow(t *testing.T) {
	const hides, quits = model.CloseHides, model.CloseQuits
	type patch = map[string]any
	for _, c := range []struct {
		name, was string
		patch     patch
		want      string
	}{
		{"old name, quits", hides, patch{"CloseToTray": false}, quits},
		{"old name, hides", quits, patch{"CloseToTray": true}, hides},
		{"quits", hides, patch{"CloseWindow": quits}, quits},
		{"hides", quits, patch{"CloseWindow": hides}, hides},
		{"both, contradicting", hides, patch{"CloseWindow": quits, "CloseToTray": true}, quits},
		{"both, the other way", quits, patch{"CloseWindow": hides, "CloseToTray": false}, hides},
		{"both, the old name alone changing", hides, patch{"CloseWindow": hides, "CloseToTray": false}, hides},
		{"not chosen, old name", "", patch{"CloseToTray": false}, quits},
		{"not chosen, quits", "", patch{"CloseWindow": quits}, quits},
		{"not chosen, hides", "", patch{"CloseWindow": hides}, hides},
		{"to be asked again", quits, patch{"CloseWindow": ""}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := shortDir(t)
			setPipe(t, dir)
			f := fake.NewInstant()
			seed := app.NormalizeSettings(f.Settings())
			seed.SetCloseWindow(c.was)
			if err := f.SaveSettings(seed); err != nil {
				t.Fatal(err)
			}
			srv, err := rpc.Start(dir, rpc.Options{API: &service{Fake: f}, Version: "test", AuditDir: filepath.Join(dir, "logs")})
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Close()
			cl, err := remote.Dial(rpc.WithInteractive(context.Background()), remote.Options{DataDir: dir, Client: "ctl", Version: "test"})
			if err != nil {
				t.Fatal(err)
			}
			defer cl.Close()
			is := func(when, want string) {
				t.Helper()
				if s := f.Settings(); s.CloseWindow != want || s.CloseToTray != (want != quits) {
					t.Errorf("%s: %q, %v, want %q", when, s.CloseWindow, s.CloseToTray, want)
				}
			}
			if _, err := patchCall(cl, c.patch, false); err != nil {
				t.Fatal(err)
			}
			is("patched", c.want)
			if c.want == c.was {
				return // there is nothing to undo
			}
			if _, err := undoCall(cl); err != nil {
				t.Fatal(err)
			}
			is("undone", c.was)
		})
	}
}
