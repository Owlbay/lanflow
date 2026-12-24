package envtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
)

// Themed wraps the view of a page built without the shell, so that it has
// the app's theme and sizes, as in the shell.
func Themed(form env.Form, view func(c *ui.Context)) func(c *ui.Context) {
	return func(c *ui.Context) {
		env.ApplyTheme(c, form)
		view(c)
	}
}

// CheckDesign fails t where the Go files in dir (its tests and the packages
// below it aside) write what belongs to env's tokens and controls: a color,
// a font size or weight, a radius or a shadow in numbers, a gap or a padding
// off the scale, a plain MyGo control (DESIGN.md §8). A line that truly needs
// it says why at its end, in a "design-ok:" comment. The files named in except
// are left out. Each package of pages calls it from its design_test.go:
//
//	func TestDesign(t *testing.T) { envtest.CheckDesign(t, ".") }
func CheckDesign(t testing.TB, dir string, except ...string) {
	t.Helper()
	bad, err := designProblems(dir, except...)
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Errorf("against DESIGN.md (or say why in a design-ok: comment):\n%s", strings.Join(bad, "\n"))
	}
}

const uiPath = "github.com/egoist/mygo/ui"

// designColors and designControls are the functions of package ui that pages
// leave to env.
var (
	designColors   = []string{"RGB", "RGBA", "Hex"}
	designControls = []string{"Button", "PrimaryButton", "Switch", "Segmented", "MenuButton", "Modal"}
)

// designNumbers are the methods that take no number written out.
var designNumbers = []string{"FontSize", "FontWeight", "Shadow", "InsetShadow", "Radius"}

// The steps of gaps, and what paddings and margins may take besides for
// empty states and whole pages.
var (
	designGaps = []float64{0, 1, 2, 4, 6, 8, 10, 12, 14, 16, 20, 24, 32}
	designPads = []float64{40, 48, 64}
)

func designProblems(dir string, except ...string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var bad []string
	checked := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") || slices.Contains(except, filepath.Base(path)) {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		found, err := designProblemsIn(path, src)
		if err != nil {
			return nil, err
		}
		bad = append(bad, found...)
		checked++
	}
	if checked == 0 {
		return nil, fmt.Errorf("no Go files to check in %s", dir)
	}
	return bad, nil
}

func designProblemsIn(path string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var bad []string
	allowed := map[int]bool{}
	for _, g := range f.Comments {
		for _, cm := range g.List {
			_, why, ok := strings.Cut(cm.Text, "design-ok:")
			if !ok {
				continue
			}
			line := fset.Position(cm.Pos()).Line
			if strings.TrimSpace(why) == "" {
				bad = append(bad, fmt.Sprintf("%s:%d: design-ok without a reason", path, line))
			}
			allowed[line] = true
		}
	}
	report := func(pos token.Pos, format string, args ...any) {
		if line := fset.Position(pos).Line; !allowed[line] {
			bad = append(bad, fmt.Sprintf("%s:%d: %s", path, line, fmt.Sprintf(format, args...)))
		}
	}

	uiName := ""
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == uiPath {
			uiName = "ui"
			if im.Name != nil {
				uiName = im.Name.Name
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); !ok || uiName == "" || x.Name != uiName {
				break
			}
			switch {
			case slices.Contains(designColors, n.Sel.Name):
				report(n.Pos(), "ui.%s: take the color from env.Tokens", n.Sel.Name)
			case slices.Contains(designControls, n.Sel.Name):
				report(n.Pos(), "ui.%s: use env's control", n.Sel.Name)
			}
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			name := sel.Sel.Name
			gap := name == "Gap" || name == "GapX" || name == "GapY"
			pad := strings.HasPrefix(name, "Padding") || strings.HasPrefix(name, "Margin")
			for _, arg := range n.Args {
				switch {
				case slices.Contains(designNumbers, name):
					if lit := literalIn(arg); lit != nil {
						report(lit.Pos(), ".%s(%s): take it from env's tokens", name, lit.Value)
					}
				case gap || pad:
					v, ok := constant(arg)
					if v < 0 { // a negative margin
						v = -v
					}
					if ok && !slices.Contains(designGaps, v) && !(pad && slices.Contains(designPads, v)) {
						report(arg.Pos(), ".%s(%v): off the scale", name, v)
					}
				}
			}
		}
		return true
	})
	return bad, nil
}

// literalIn returns the number written out in e, a value or a calculation:
// 13, float32(13), 12*k, min(13, k), but not h/2, which only halves what it
// is given.
func literalIn(e ast.Expr) *ast.BasicLit {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT || e.Kind == token.FLOAT {
			return e
		}
	case *ast.ParenExpr:
		return literalIn(e.X)
	case *ast.UnaryExpr:
		return literalIn(e.X)
	case *ast.BinaryExpr:
		if lit := literalIn(e.X); lit != nil {
			return lit
		}
		if e.Op != token.QUO {
			return literalIn(e.Y)
		}
	case *ast.CallExpr:
		if isConversion(e) {
			return literalIn(e.Args[0])
		}
		if id, ok := e.Fun.(*ast.Ident); ok && (id.Name == "min" || id.Name == "max") {
			for _, arg := range e.Args {
				if lit := literalIn(arg); lit != nil {
					return lit
				}
			}
		}
	}
	return nil
}

// constant evaluates e when it is made of numbers alone.
func constant(e ast.Expr) (float64, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		v, err := strconv.ParseFloat(e.Value, 64)
		return v, err == nil
	case *ast.ParenExpr:
		return constant(e.X)
	case *ast.UnaryExpr:
		if v, ok := constant(e.X); ok && e.Op == token.SUB {
			return -v, true
		}
	case *ast.BinaryExpr:
		a, okA := constant(e.X)
		b, okB := constant(e.Y)
		if !okA || !okB {
			return 0, false
		}
		switch e.Op {
		case token.ADD:
			return a + b, true
		case token.SUB:
			return a - b, true
		case token.MUL:
			return a * b, true
		case token.QUO:
			return a / b, b != 0
		}
	case *ast.CallExpr:
		if isConversion(e) {
			return constant(e.Args[0])
		}
	}
	return 0, false
}

func isConversion(e *ast.CallExpr) bool {
	id, ok := e.Fun.(*ast.Ident)
	return ok && len(e.Args) == 1 && slices.Contains([]string{"float32", "float64", "int"}, id.Name)
}
