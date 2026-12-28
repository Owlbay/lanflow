package winrt

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// keepers are the functions with go:uintptrescapes that the packages below
// call: LazyProc.Call and SyscallN, and those of this package.
var keepers = []string{"Call", "Object", "SyscallN", "call"}

// TestAddressesStay: an address goes to Windows as uintptr(unsafe.Pointer(…))
// written in the call itself. go:uintptrescapes keeps what it points to alive
// and off the stack, which moves, for no other way of passing it: not for a
// variable, nor for a slice that is built first.
func TestAddressesStay(t *testing.T) {
	seen := 0
	for _, dir := range []string{".", "../netinfo", "../notify", "../perm"} {
		files, err := filepath.Glob(filepath.Join(dir, "*_windows.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", dir, len(files), err)
		}
		for _, name := range files {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			for _, at := range strayAddresses(file, &seen) {
				t.Errorf("%s: an address that is no argument of %s", fset.Position(at), strings.Join(keepers, ", "))
			}
			if dir == "." {
				for _, name := range unmarkedKeepers(file) {
					t.Errorf("%s has no go:uintptrescapes", name)
				}
			}
		}
	}
	if seen < 20 {
		t.Errorf("only %d addresses found", seen)
	}
}

// TestStrayAddresses: it finds what it is there for.
func TestStrayAddresses(t *testing.T) {
	for body, stray := range map[string]int{
		`p.Call(1, uintptr(unsafe.Pointer(&x)))`:                          0,
		`defer p.Call(uintptr(unsafe.Pointer(x)))`:                        0,
		`o.Call(1, append(args, uintptr(unsafe.Pointer(&x)))...)`:         1,
		`a := uintptr(unsafe.Pointer(&x)); p.Call(a)`:                     1,
		`p.Call([]uintptr{uintptr(unsafe.Pointer(&x))}...)`:               1,
		`helper(uintptr(unsafe.Pointer(&x)))`:                             1,
		`p.Call(uintptr(unsafe.Pointer(&x)), uintptr(1)); _ = uintptr(2)`: 0,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nfunc f() {\n"+body+"\n}", 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		if got := strayAddresses(file, &seen); len(got) != stray || seen != 1 {
			t.Errorf("%s: %d stray of %d, want %d", body, len(got), seen, stray)
		}
	}
}

func strayAddresses(file *ast.File, seen *int) (out []token.Pos) {
	direct := map[ast.Expr]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if slices.Contains(keepers, calleeName(call)) {
			for _, arg := range call.Args { // visited after the call
				direct[arg] = true
			}
		}
		if isAddress(call) {
			*seen++
			if !direct[call] {
				out = append(out, call.Pos())
			}
		}
		return true
	})
	return out
}

// isAddress reports whether call is uintptr(unsafe.Pointer(…)).
func isAddress(call *ast.CallExpr) bool {
	if fn, ok := call.Fun.(*ast.Ident); !ok || fn.Name != "uintptr" || len(call.Args) != 1 {
		return false
	}
	inner, ok := call.Args[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := inner.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Pointer" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "unsafe"
}

func calleeName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return fn.Sel.Name
	}
	return ""
}

func unmarkedKeepers(file *ast.File) (out []string) {
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || !slices.Contains(keepers, fn.Name.Name) {
			continue
		}
		marked := fn.Doc != nil && slices.ContainsFunc(fn.Doc.List, func(c *ast.Comment) bool { return c.Text == "//go:uintptrescapes" })
		if !marked {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}
