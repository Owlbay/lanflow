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
	// How many such calls the files hold that are still to be changed. The next
	// batch of specs/notifications/tasks/T09 empties it.
	todo := map[string]int{
		"agents.go":                     1,
		"host.go":                       1,
		"messages.go":                   1,
		"shell.go":                      2,
		"tray.go":                       1,
		"tray_panel_controls.go":        1,
		"env/localnetwork.go":           1,
		"env/notify_switches.go":        1,
		"env/permission.go":             2,
		"env/permission_confirmed.go":   1,
		"env/startcore.go":              1,
		"overview/page.go":              8,
		"overview/welcome.go":           1,
		"proxies/chains.go":             4,
		"proxies/manual_dialog.go":      1,
		"proxies/page.go":               8,
		"settings/advanced.go":          2,
		"settings/atrust.go":            1,
		"settings/backup.go":            3,
		"settings/configsync.go":        1,
		"settings/databundle.go":        4,
		"settings/databundle_phone.go":  3,
		"settings/dns.go":               1,
		"settings/kernel.go":            2,
		"settings/override.go":          5,
		"settings/override_editor.go":   1,
		"settings/page.go":              1,
		"settings/proxy_tun.go":         1,
		"settings/sniffer.go":           1,
		"settings/tailscale_builtin.go": 3,
		"subs/aggregate.go":             1,
		"subs/dialogs.go":               2,
		"subs/page.go":                  4,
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
		if len(at) > todo[path] {
			t.Errorf("%s: %d titles made of an error, %d expected; use env.Failed or env.Try: %v", path, len(at), todo[path], at)
		}
	}
	for path, n := range todo {
		if len(found[path]) < n {
			t.Errorf("%s: %d titles made of an error left, not %d: lower the number in the list", path, len(found[path]), n)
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
