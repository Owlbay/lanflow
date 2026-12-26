package view

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoErrorAsTitle: what failed is said in a title of its own, with the
// error's text behind 查看详情 (env.Failed, env.Try; specs/notifications,
// appendix). A call that titles a notification with an error's text is found
// here: a toast given err.Error(), and Run of a job that may fail, which does
// the same.
func TestNoErrorAsTitle(t *testing.T) {
	// Those that stay: a call per reason, by file.
	stay := map[string][]string{
		// What names the host on the local network that did not answer is said
		// whole, with a button to the system's settings; the rest is
		// errorToast's, which knows what the system's permissions are missing.
		"env/localnetwork.go": {"Env.ToastError itself, for what is not on the local network"},
		// The jobs given to Env.Run, which does the work of Shell.run, never
		// fail by now; what one still answers is not to get lost.
		"shell.go": {"Shell.run, of the local network", "Shell.run, of the rest"},
	}
	found := map[string][]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == "envtest": // stands in for the shell
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, pos := range errorTitles(fset, f) {
			p := fset.Position(pos)
			found[filepath.ToSlash(path)] = append(found[filepath.ToSlash(path)], p.String())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, at := range found {
		if len(at) > len(stay[path]) {
			t.Errorf("%s: %d titles made of an error, but for %q; use env.Failed or env.Try: %v", path, len(at), stay[path], at)
		}
	}
	for path, why := range stay {
		if len(found[path]) < len(why) {
			t.Errorf("%s: %d titles made of an error left of %q: take it off the list", path, len(found[path]), why)
		}
	}
}

func errorTitles(fset *token.FileSet, f *ast.File) (at []token.Pos) {
	text := func(n ast.Node) string {
		var b bytes.Buffer
		_ = printer.Fprint(&b, fset, n)
		return b.String()
	}
	hasError := func(e ast.Expr) (found bool) {
		ast.Inspect(e, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok && len(c.Args) == 0 {
				if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Error" {
					found = true
				}
			}
			return !found
		})
		return found
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			if k, ok := n.Key.(*ast.Ident); ok && k.Name == "Title" && hasError(n.Value) {
				at = append(at, n.Pos())
			}
		case *ast.CallExpr:
			s, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || len(n.Args) == 0 {
				return true
			}
			on := text(s.X)
			switch s.Sel.Name {
			case "Toast", "ToastDetail", "errorToast", "failed":
				if hasError(n.Args[0]) {
					at = append(at, n.Pos())
				}
			case "ToastError": // but for the local network, which Failed hands it
				if file := fset.Position(n.Pos()).Filename; filepath.ToSlash(file) != "env/outcome.go" {
					at = append(at, n.Pos())
				}
			case "Run", "run": // Env.Run and Shell.run title a failure with its text
				env := on == "e" || on == "s" && s.Sel.Name == "run" || strings.HasSuffix(on, ".e") || strings.HasSuffix(on, ".env")
				if env && len(n.Args) == 2 && !neverFails(n.Args[0]) {
					at = append(at, n.Pos())
				}
			}
		}
		return true
	})
	return at
}

// neverFails reports whether job is a function literal that only returns nil.
func neverFails(job ast.Expr) bool {
	fn, ok := job.(*ast.FuncLit)
	if !ok {
		return false
	}
	never := true
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(n.Results) != 1 {
				never = false
			} else if id, ok := n.Results[0].(*ast.Ident); !ok || id.Name != "nil" {
				never = false
			}
		}
		return never
	})
	return never
}
