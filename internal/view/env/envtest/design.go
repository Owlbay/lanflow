package envtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"reflect"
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
// a font size or weight, a radius, a shadow or how much of a color shows in
// numbers, a gap or a padding off the scale, a color of MyGo's theme, text in a
// color that is not for text, a plain MyGo control (DESIGN.md §8). A line that
// truly needs it says why at its end, in a "design-ok:" comment. The files
// named in except are left out. Each package of pages calls it from its
// design_test.go:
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

const (
	uiPath       = "github.com/egoist/mygo/ui"
	markdownPath = uiPath + "/markdown"
)

// What of packages ui and markdown pages leave to env.
var (
	designColors   = []string{"RGB", "RGBA", "Hex", "Oklch", "LightTheme", "DarkTheme"}
	designControls = []string{"Button", "PrimaryButton", "Switch", "Segmented", "MenuButton", "Modal", "Link", "Checkbox", "Progress"}
)

// designWrappers are the functions that may do one thing the check is against:
// env's controls, which the pages use instead, and what is no color of the
// app's own.
var designWrappers = map[string]string{
	"env.Checkbox":   "ui.Checkbox",
	"env.Link":       "ui.Link",
	"env.Progress":   "ui.Progress",
	"env.Markdown":   "markdown.View",
	"env.made":       "theme color", // tells whose theme one is
	"procicon.InkOf": "ui.Color{}",  // reads a picture's color
}

// designInks are the tokens text may have, and designPaints the other ones:
// of dots, icons and fills. A new token is one of these until it is named
// here. themeColors are those of MyGo's theme.
var (
	designInks = []string{"Text", "Muted", "Nav", "AccentText", "OkText", "WarnText", "BadText",
		"OnAccent", "OnDanger", "OnToast", "MarkText", "Placeholder"}
	designPaints = append(colorFields(reflect.TypeFor[env.TokenSet](), designInks...), colorFields(reflect.TypeFor[env.Tone](), "Text")...)
	themeColors  = colorFields(reflect.TypeFor[ui.Theme]())
)

// colorFields are the names of t's fields that are colors, but for except.
func colorFields(t reflect.Type, except ...string) (names []string) {
	color := reflect.TypeFor[ui.Color]()
	for f := range t.Fields() {
		of := f.Type
		if of.Kind() == reflect.Array {
			of = of.Elem()
		}
		if of == color && !slices.Contains(except, f.Name) {
			names = append(names, f.Name)
		}
	}
	return names
}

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
	src := map[string][]byte{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") || slices.Contains(except, filepath.Base(path)) {
			continue
		}
		if src[path], err = os.ReadFile(path); err != nil {
			return nil, err
		}
	}
	if len(src) == 0 {
		return nil, fmt.Errorf("no Go files to check in %s", dir)
	}
	return designProblemsIn(src)
}

// designProblemsIn checks the files of a package, given by path.
func designProblemsIn(src map[string][]byte) ([]string, error) {
	p := designPackage{
		fset:  token.NewFileSet(),
		names: types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}},
		given: map[any][]ast.Expr{}, theme: map[any]bool{}, themes: map[string]bool{},
	}
	var files []*ast.File
	for _, path := range slices.Sorted(maps.Keys(src)) {
		f, err := parser.ParseFile(p.fset, path, src[path], parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	// Only what the names stand for is asked of it. It says what is wrong with
	// a package without its imports, and goes on.
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	p.pkg, _ = conf.Check("page", p.fset, files, &p.names)
	for _, f := range files {
		p.collect(f)
	}
	for _, f := range files {
		p.check(f)
	}
	return p.bad, nil
}

// noImports finds no package.
type noImports struct{}

func (noImports) Import(path string) (*types.Package, error) {
	return nil, fmt.Errorf("%s is not read", path)
}

// designPackage is a package being checked.
type designPackage struct {
	fset   *token.FileSet
	bad    []string
	pkg    *types.Package
	names  types.Info
	given  map[any][]ast.Expr // the values variables and constants are given, by key
	theme  map[any]bool       // those declared as a theme, by key
	themes map[string]bool    // the fields of structs that hold a theme
}

// key stands for the variable or constant id names: what is declared, or for
// the package's own its name, as files for other systems may declare it again.
func (p *designPackage) key(id *ast.Ident) any {
	obj := p.names.ObjectOf(id)
	if in := p.pkg.Scope().Innermost(id.Pos()); obj == nil && in != nil {
		// Within something of a type that was not read.
		_, obj = in.LookupParent(id.Name, id.Pos())
	}
	if obj == nil || obj.Parent() == p.pkg.Scope() {
		return id.Name
	}
	return obj
}

// collect notes what f declares.
func (p *designPackage) collect(f *ast.File) {
	uiName := importName(f, uiPath)
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) || n.Tok != token.ASSIGN && n.Tok != token.DEFINE {
				break
			}
			for i, lhs := range n.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					p.given[p.key(id)] = append(p.given[p.key(id)], n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if len(n.Values) == len(n.Names) {
					p.given[p.key(id)] = append(p.given[p.key(id)], n.Values[i])
				}
				if isNamed(n.Type, uiName, "Theme") {
					p.theme[p.key(id)] = true
				}
			}
		case *ast.FuncType:
			for _, list := range []*ast.FieldList{n.Params, n.Results} {
				p.themesIn(list, uiName)
			}
		case *ast.FuncDecl:
			p.themesIn(n.Recv, uiName)
		case *ast.StructType:
			for _, field := range n.Fields.List {
				for _, id := range field.Names {
					if isNamed(field.Type, uiName, "Theme") {
						p.themes[id.Name] = true
					}
				}
			}
		}
		return true
	})
}

// values are what the variable or constant id is given, nil for what is not
// told, as a parameter.
func (p *designPackage) values(id *ast.Ident) []ast.Expr { return p.given[p.key(id)] }

// themesIn notes which parameters or results in list are themes.
func (p *designPackage) themesIn(list *ast.FieldList, uiName string) {
	if list == nil {
		return
	}
	for _, field := range list.List {
		for _, id := range field.Names {
			if isNamed(field.Type, uiName, "Theme") {
				p.theme[p.key(id)] = true
			}
		}
	}
}

func (p *designPackage) check(f *ast.File) {
	allowed := map[int]bool{}
	for _, g := range f.Comments {
		for _, cm := range g.List {
			_, why, ok := strings.Cut(cm.Text, "design-ok:")
			if !ok {
				continue
			}
			at := p.fset.Position(cm.Pos())
			if strings.TrimSpace(why) == "" {
				p.bad = append(p.bad, fmt.Sprintf("%s:%d: design-ok without a reason", at.Filename, at.Line))
			}
			allowed[at.Line] = true
		}
	}
	reported := map[string]bool{}
	report := func(pos token.Pos, format string, args ...any) {
		at := p.fset.Position(pos)
		s := fmt.Sprintf("%s:%d: %s", at.Filename, at.Line, fmt.Sprintf(format, args...))
		if !allowed[at.Line] && !reported[s] {
			p.bad, reported[s] = append(p.bad, s), true
		}
	}
	uiName, mdName := importName(f, uiPath), importName(f, markdownPath)
	for _, decl := range f.Decls {
		may := ""
		if fn, ok := decl.(*ast.FuncDecl); ok {
			may = designWrappers[f.Name.Name+"."+fn.Name.Name]
		}
		d := designDecl{designPackage: p, ui: uiName, md: mdName, skip: map[ast.Node]bool{}, icons: map[ast.Node]bool{},
			report: func(what string, pos token.Pos, format string, args ...any) {
				if what == "" || what != may {
					report(pos, format, args...)
				}
			}}
		ast.Inspect(decl, d.node)
	}
}

// designDecl checks a declaration.
type designDecl struct {
	*designPackage
	ui, md string // the packages' names in the file, "" where it has them not
	skip   map[ast.Node]bool
	icons  map[ast.Node]bool // the calls of TextColor on what only holds an icon
	// report is given what a wrapper of env may do, "" for what none may.
	report func(what string, pos token.Pos, format string, args ...any)
}

func (d *designDecl) node(n ast.Node) bool {
	if d.skip[n] {
		return true
	}
	switch n := n.(type) {
	case *ast.AssignStmt:
		for _, lhs := range n.Lhs {
			d.skip[lhs] = true // a theme's color may be set
		}
	case *ast.SelectorExpr:
		name := n.Sel.Name
		switch {
		case name == "TryAccent":
			d.report("", n.Pos(), "TryAccent: it is for tests")
		case isNamed(n, d.ui, designColors...):
			d.report("", n.Pos(), "ui.%s: take the color from env.Tokens", name)
		case isNamed(n, d.ui, designControls...):
			d.report("ui."+name, n.Pos(), "ui.%s: use env's control", name)
		case isNamed(n, d.md, "View"):
			d.report("markdown.View", n.Pos(), "markdown.View: use env.Markdown")
		case slices.Contains(themeColors, name) && d.isTheme(n.X, 0):
			d.report("theme color", n.Pos(), "%s of MyGo's theme: take the color from env.Tokens", name)
		}
	case *ast.CompositeLit:
		// Of a list the elements may leave out their type.
		var of ast.Expr
		switch t := n.Type.(type) {
		case *ast.ArrayType:
			of = t.Elt
		case *ast.MapType:
			of = t.Value
		}
		for _, el := range n.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				el = kv.Value
			}
			if lit, ok := el.(*ast.CompositeLit); ok && lit.Type == nil && of != nil {
				d.literal(lit, of)
			}
		}
		d.literal(n, n.Type)
	case *ast.CallExpr:
		if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "TryAccent" {
			d.report("", n.Pos(), "TryAccent: it is for tests")
		}
		if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
			d.call(n, sel)
		}
	}
	return true
}

// literal checks lit, which is of type t.
func (d *designDecl) literal(lit *ast.CompositeLit, t ast.Expr) {
	switch {
	case isNamed(t, d.ui, "Color"):
		d.report("ui.Color{}", lit.Pos(), "ui.Color{}: take the color from env.Tokens (none is ui.Transparent)")
	case isNamed(t, d.ui, "Span"):
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Color" {
					d.ink(kv.Value, 0)
				}
			}
		}
	}
}

// call checks a call of the method or function sel.
func (d *designDecl) call(n *ast.CallExpr, sel *ast.SelectorExpr) {
	name := sel.Sel.Name
	gap := name == "Gap" || name == "GapX" || name == "GapY"
	pad := strings.HasPrefix(name, "Padding") || strings.HasPrefix(name, "Margin")
	switch {
	case name == "Children" && len(n.Args) == 1 && drawsIcon(n.Args[0]):
		for call := range chain(sel.X) {
			d.icons[call] = true
		}
	case name == "TextColor" && len(n.Args) == 1 && !d.icons[n] && !d.isDrawing(sel.X):
		d.ink(n.Args[0], 0)
	case name == "Text" && len(n.Args) == 5, name == "TextLayout" && len(n.Args) == 4: // the Painter's
		d.ink(n.Args[len(n.Args)-1], 0)
	}
	for i, arg := range n.Args {
		switch {
		case slices.Contains(designNumbers, name):
			if lit := literalIn(arg); lit != nil {
				d.report("", lit.Pos(), ".%s(%s): take it from env's tokens", name, lit.Value)
			}
		case (name == "Alpha" || name == "Opacity") && len(n.Args) == 1, (name == "Mix" || name == "MixOklab") && i == 1:
			if e, v := d.share(arg, 0); e != nil {
				d.report("", e.Pos(), ".%s(%v): take it from env's tokens", name, v)
			}
		case gap || pad:
			v, ok := constant(arg)
			if v < 0 { // a negative margin
				v = -v
			}
			if ok && !slices.Contains(designGaps, v) && !(pad && slices.Contains(designPads, v)) {
				d.report("", arg.Pos(), ".%s(%v): off the scale", name, v)
			}
		}
	}
}

// designDepth is how many variables the check follows, one to the next.
const designDepth = 4

// share finds the number written out in e, how much of a color shows, or in a
// constant or a variable e names. 0 and 1, none and all of it, are no numbers.
func (d *designDecl) share(e ast.Expr, depth int) (at ast.Expr, v float64) {
	if v, ok := constant(e); ok {
		if v == 0 || v == 1 {
			return nil, 0
		}
		return e, v
	}
	switch e := e.(type) {
	case *ast.Ident:
		if depth < designDepth {
			for _, given := range d.values(e) {
				// A variable that is calculated, as one that eases, is not one.
				if _, ok := constant(given); !ok {
					if _, ok := given.(*ast.Ident); !ok {
						continue
					}
				}
				if at, v = d.share(given, depth+1); at != nil {
					return at, v
				}
			}
		}
	case *ast.ParenExpr:
		return d.share(e.X, depth)
	case *ast.BinaryExpr:
		if at, v = d.share(e.X, depth); at == nil && e.Op != token.QUO {
			at, v = d.share(e.Y, depth)
		}
		return at, v
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && (isConversion(e) || id.Name == "min" || id.Name == "max") {
			for _, arg := range e.Args {
				if at, v = d.share(arg, depth); at != nil {
					return at, v
				}
			}
		}
	}
	return nil, 0
}

// ink checks e, the color of a text.
func (d *designDecl) ink(e ast.Expr, depth int) {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		if slices.Contains(designPaints, e.Sel.Name) && !d.isTheme(e.X, 0) {
			d.report("", e.Pos(), "text in %s: it is for dots, icons and fills, take a token for text", e.Sel.Name)
		}
	case *ast.IndexExpr:
		d.ink(e.X, depth)
	case *ast.ParenExpr:
		d.ink(e.X, depth)
	case *ast.CallExpr: // k.Accent.Alpha(a)
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && slices.Contains([]string{"Alpha", "Mix", "MixOklab", "Over"}, sel.Sel.Name) {
			d.ink(sel.X, depth)
		}
	case *ast.Ident:
		if depth < designDepth {
			for _, given := range d.values(e) {
				d.ink(given, depth+1)
			}
		}
	}
}

// isTheme reports whether e is a theme of MyGo's.
func (d *designDecl) isTheme(e ast.Expr, depth int) bool {
	switch e := e.(type) {
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		return ok && (sel.Sel.Name == "Theme" && len(e.Args) == 0 || isNamed(sel, d.ui, "LightTheme", "DarkTheme"))
	case *ast.SelectorExpr:
		return d.themes[e.Sel.Name]
	case *ast.ParenExpr:
		return d.isTheme(e.X, depth)
	case *ast.StarExpr:
		return d.isTheme(e.X, depth)
	case *ast.UnaryExpr:
		return d.isTheme(e.X, depth)
	case *ast.Ident:
		if d.theme[d.key(e)] {
			return true
		}
		if depth < designDepth {
			for _, given := range d.values(e) {
				if d.isTheme(given, depth+1) {
					return true
				}
			}
		}
	}
	return false
}

// isDrawing reports whether the chain of calls e begins with an icon or a bar,
// whose TextColor is no text's.
func (d *designDecl) isDrawing(e ast.Expr) bool {
	for call := range chain(e) {
		switch fn := call.Fun.(type) {
		case *ast.SelectorExpr:
			if isNamed(fn, d.ui, "Icon", "Progress") || isNamed(fn, "env", "Progress") {
				return true
			}
		}
	}
	return false
}

// drawsIcon reports whether e is a function that draws an icon and no more.
func drawsIcon(e ast.Expr) bool {
	fn, ok := e.(*ast.FuncLit)
	if !ok || len(fn.Body.List) != 1 {
		return false
	}
	st, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := st.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name == "Icon"
	case *ast.Ident:
		return fn.Name == "drawIcon"
	}
	return false
}

// chain yields the calls e is made of, from the last: c() and a.b() of
// a.b().c().
func chain(e ast.Expr) func(yield func(*ast.CallExpr) bool) {
	return func(yield func(*ast.CallExpr) bool) {
		for {
			call, ok := e.(*ast.CallExpr)
			if !ok || !yield(call) {
				return
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return
			}
			e = sel.X
		}
	}
}

// importName is what f calls the package at path, "" where it does not have it.
func importName(f *ast.File, path string) string {
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == path {
			if im.Name != nil {
				return im.Name.Name
			}
			return path[strings.LastIndex(path, "/")+1:]
		}
	}
	return ""
}

// isNamed reports whether e, or what it points to, is one of names of the
// package called pkg.
func isNamed(e ast.Expr, pkg string, names ...string) bool {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || pkg == "" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == pkg && slices.Contains(names, sel.Sel.Name)
}

// literalIn returns the number written out in e, a value or a calculation:
// 13, float32(13), 12*k, min(13, k), but not h/2, which only halves what it
// is given, nor a bare 0, which is none.
func literalIn(e ast.Expr) *ast.BasicLit {
	switch e := e.(type) {
	case *ast.BasicLit:
		if v, ok := constant(e); ok && v != 0 {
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
