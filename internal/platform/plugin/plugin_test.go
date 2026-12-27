package plugin

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type fakeApp struct {
	ready bool
	fns   []func()
}

func (a *fakeApp) IsReady() bool       { return a.ready }
func (a *fakeApp) WhenReady(fn func()) { a.fns = append(a.fns, fn) }

// TestReady: a call waits for the app to run, or for its ctx; once the app
// runs it returns at once, on the main goroutine too, where a callback of
// WhenReady could not run meanwhile.
func TestReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &fakeApp{}
		var got error
		done := false
		go func() { got = ready(t.Context(), a); done = true }()
		synctest.Wait()
		if done {
			t.Fatal("did not wait for the app")
		}
		a.ready = true
		for _, fn := range a.fns {
			fn()
		}
		synctest.Wait()
		if !done || got != nil {
			t.Fatalf("done %v, err %v once the app runs", done, got)
		}
		a.fns = nil
		if err := ready(t.Context(), a); err != nil || len(a.fns) != 0 {
			t.Fatalf("err %v, %d callbacks of an app that runs", err, len(a.fns))
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := ready(ctx, &fakeApp{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err %v of an app that never runs", err)
		}
	})
}

// TestOnlyWay: all native code of plugins on phones is reached through this
// package, and MyGo's permission plugin only after Ready: called before the app
// runs, it ends an iPhone app at every launch, which no test on a computer
// sees.
func TestOnlyWay(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	seen := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); p != root && (strings.HasPrefix(n, ".") || n == "build" || n == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || filepath.Base(filepath.Dir(p)) == "plugin" {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		for _, d := range f.Decls {
			waited := false
			ast.Inspect(d, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, ok := s.X.(*ast.Ident)
				if !ok {
					return true
				}
				switch name := x.Name + "." + s.Sel.Name; name {
				case "plugin.Ready":
					waited = true
				case "mygo.Native":
					t.Errorf("%s: %s: call it through plugin.Call or plugin.On", fset.Position(n.Pos()), name)
				case "permissionflow.Check", "permissionflow.Request", "permissionflow.OpenSettings":
					if !strings.HasSuffix(p, "_ios.go") {
						break // a computer asks the system without the app
					}
					seen++
					if !waited {
						t.Errorf("%s: %s without plugin.Ready before it", fset.Position(n.Pos()), name)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Error("found no call of permissionflow on iOS: the test looks for the wrong names")
	}
}
