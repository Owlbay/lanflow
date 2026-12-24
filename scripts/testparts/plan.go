package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pkgTests are the tests of a package, or some of them, in order.
type pkgTests struct {
	path  string
	tests []string
}

// part is what one part runs.
type part struct {
	whole []pkgTests
	some  []pkgTests // of a package whose other tests are in other parts
}

func (p part) tests() []string { return allTests(slices.Concat(p.whole, p.some)) }

// allTests are the tests of pkgs as "package Test", in order.
func allTests(pkgs []pkgTests) []string {
	var out []string
	for _, pkg := range pkgs {
		for _, t := range pkg.tests {
			out = append(out, pkg.path+" "+t)
		}
	}
	slices.Sort(out)
	return out
}

func uniq(s []string) []string { return slices.Compact(slices.Clone(s)) }

// listTests are the packages with tests that go test with flags has here.
func listTests(flags []string) ([]pkgTests, error) {
	args := []string{"list", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles"}
	for _, f := range flags { // which files are in may depend on them
		if name := strings.TrimLeft(f, "-"); name == "race" || strings.HasPrefix(name, "race=") || strings.HasPrefix(name, "tags=") {
			args = append(args, f)
		}
	}
	cmd := exec.Command("go", append(args, "./...")...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var pkgs []pkgTests
	for dec := json.NewDecoder(bytes.NewReader(b)); ; {
		var p struct {
			ImportPath, Dir           string
			TestGoFiles, XTestGoFiles []string
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		pkg := pkgTests{path: p.ImportPath}
		for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
			src, err := os.ReadFile(filepath.Join(p.Dir, name))
			if err != nil {
				return nil, err
			}
			tests, err := testsIn(name, src)
			if err != nil {
				return nil, err
			}
			pkg.tests = append(pkg.tests, tests...)
		}
		if len(pkg.tests) > 0 {
			slices.Sort(pkg.tests)
			pkgs = append(pkgs, pkg)
		}
	}
	if len(pkgs) == 0 {
		return nil, errors.New("no tests here")
	}
	slices.SortFunc(pkgs, func(a, b pkgTests) int { return cmp.Compare(a.path, b.path) })
	return pkgs, nil
}

// testsIn are the tests, examples and fuzz tests that go test runs of a file.
// One that this gets wrong fails its part, as what ran is not what was to.
func testsIn(name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var tests []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.Params.NumFields() != 1 {
			continue
		}
		star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		var arg string // T of *testing.T
		switch x := star.X.(type) {
		case *ast.SelectorExpr:
			arg = x.Sel.Name
		case *ast.Ident:
			arg = x.Name
		}
		if arg == "T" && isTest(fn.Name.Name, "Test") || arg == "F" && isTest(fn.Name.Name, "Fuzz") {
			tests = append(tests, fn.Name.Name)
		}
	}
	for _, ex := range doc.Examples(f) {
		if ex.Output != "" || ex.EmptyOutput {
			tests = append(tests, "Example"+ex.Name)
		}
	}
	return tests, nil
}

// isTest is go test's rule: no small letter after the prefix.
func isTest(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLower(r)
}

// costs are about how many seconds packages and tests take ("package" and
// "package Test"). It only makes the parts take about as long as one another.
type costs map[string]float64

const (
	usualPackage = 5
	usualTest    = 1
)

func parseCosts(s string) (costs, error) {
	out := costs{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		sec, err := strconv.ParseFloat(f[0], 64)
		if err != nil || len(f) > 3 || len(f) < 2 {
			return nil, fmt.Errorf("costs.txt:%d: not \"seconds package [test]\": %s", n, sc.Text())
		}
		out[strings.Join(f[1:], " ")] = sec
	}
	return out, sc.Err()
}

func (c costs) of(key string, usual float64) float64 {
	if sec, ok := c[key]; ok {
		return sec
	}
	return usual
}

// split deals pkgs out to n parts: the packages of which c has tests test by
// test, the others whole. Both kinds are each dealt evenly, as a part runs
// them side by side.
func split(pkgs []pkgTests, c costs, n int) []part {
	byTest := map[string]bool{}
	for key := range c {
		if pkg, _, ok := strings.Cut(key, " "); ok {
			byTest[pkg] = true
		}
	}
	parts := make([]part, n)
	var whole, tests []item
	for i, pkg := range pkgs {
		if !byTest[pkg.path] {
			whole = append(whole, item{pkg: i, cost: c.of(pkg.path, usualPackage)})
			continue
		}
		for _, t := range uniq(pkg.tests) {
			tests = append(tests, item{pkg: i, test: t, cost: c.of(pkg.path+" "+t, usualTest)})
		}
	}
	for i, items := range deal(whole, n) {
		for _, it := range items {
			parts[i].whole = append(parts[i].whole, pkgs[it.pkg])
		}
	}
	for i, items := range deal(tests, n) {
		some := map[int][]string{}
		for _, it := range items {
			for _, t := range pkgs[it.pkg].tests { // of one name in two files, both
				if t == it.test {
					some[it.pkg] = append(some[it.pkg], t)
				}
			}
		}
		for _, p := range slices.Sorted(maps.Keys(some)) {
			slices.Sort(some[p])
			parts[i].some = append(parts[i].some, pkgTests{pkgs[p].path, some[p]})
		}
	}
	return parts
}

type item struct {
	pkg  int
	test string
	cost float64
}

// deal gives each item, the costliest first, to the part with the least.
func deal(items []item, n int) [][]item {
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.cost, a.cost) })
	out, sum := make([][]item, n), make([]float64, n)
	for _, it := range items {
		i := slices.Index(sum, slices.Min(sum))
		out[i] = append(out[i], it)
		sum[i] += it.cost
	}
	return out
}
