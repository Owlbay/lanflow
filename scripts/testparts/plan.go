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
	dir   string // where its tests run
	tests []string
	cost  map[string]float64 // of each test, where they are dealt out by test
	plain bool               // without the race detector, whatever the flags say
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
	args := append([]string{"list", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles"}, listFlags(flags)...)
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
		pkg := pkgTests{path: p.ImportPath, dir: p.Dir}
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

// listFlags are those of flags that say which files a package has.
func listFlags(flags []string) (out []string) {
	for _, f := range flags {
		if name := strings.TrimLeft(f, "-"); name == "race" || strings.HasPrefix(name, "race=") || strings.HasPrefix(name, "tags=") {
			out = append(out, f)
		}
	}
	return out
}

// listFiles are the source files of each package here, tests and all, as go
// test with flags builds them for goos; for this system where it is "".
func listFiles(goos string, flags []string) (map[string][]string, error) {
	args := append([]string{"list", "-json=ImportPath,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,SFiles,TestGoFiles,XTestGoFiles"}, listFlags(flags)...)
	cmd := exec.Command("go", append(args, "./...")...)
	cmd.Stderr = os.Stderr
	if goos != "" {
		// Without the C compiler of the other system cgo would be off there,
		// and every package with a file in C would count as another.
		cgo, err := exec.Command("go", "env", "CGO_ENABLED").Output()
		if err != nil {
			return nil, fmt.Errorf("go env: %w", err)
		}
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED="+strings.TrimSpace(string(cgo)))
	}
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list for %q: %w", goos, err)
	}
	out := map[string][]string{}
	for dec := json.NewDecoder(bytes.NewReader(b)); ; {
		var p struct {
			ImportPath                                  string
			GoFiles, CgoFiles, CFiles, CXXFiles, MFiles []string
			HFiles, SFiles, TestGoFiles, XTestGoFiles   []string
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list for %q: %w", goos, err)
		}
		files := slices.Concat(p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.SFiles, p.TestGoFiles, p.XTestGoFiles)
		slices.Sort(files)
		out[p.ImportPath] = files
	}
}

// makeSame marks as running without the race detector the packages whose
// files are the same here and there, another system where they run with it:
// the detector would see the same code twice. A package with a file of its
// own for either system keeps it, as does one that is not there at all.
func makeSame(pkgs []pkgTests, here, there map[string][]string) {
	for i, pkg := range pkgs {
		if files, ok := there[pkg.path]; ok && slices.Equal(files, here[pkg.path]) {
			pkgs[i].plain = true
		}
	}
}

// makePlain marks the packages that run without the race detector: those of
// roots, separated by commas, and below them, or all where flags do not ask for
// it.
func makePlain(pkgs []pkgTests, roots string, flags []string) error {
	if !raced(flags) {
		for i := range pkgs {
			pkgs[i].plain = true
		}
	}
	if roots == "" {
		return nil
	}
	for root := range strings.SplitSeq(roots, ",") {
		found := false
		for i, pkg := range pkgs {
			if pkg.path == root || strings.HasPrefix(pkg.path, root+"/") {
				pkgs[i].plain, found = true, true
			}
		}
		if !found { // it was moved: they would run with the detector, unnoticed but for the time
			return fmt.Errorf("-plain %s: no tests there", root)
		}
	}
	return nil
}

// raced reports whether flags of go test ask for the race detector.
func raced(flags []string) bool {
	on := false
	for _, f := range flags {
		switch strings.TrimLeft(f, "-") {
		case "race", "race=true":
			on = true
		case "race=false":
			on = false
		}
	}
	return on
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
type costs map[string]cost

// cost is in seconds, with the race detector and without; plain is 0 where it
// is not known.
type cost struct{ race, plain float64 }

// of is the cost of pkg, or of a test of it.
func (c cost) of(pkg pkgTests) float64 {
	switch {
	case !pkg.plain:
		return c.race
	case c.plain > 0:
		return c.plain
	}
	return c.race * plainCost
}

const (
	usualPackage = 5
	usualTest    = 1
	plainCost    = 0.1 // of the cost, without the race detector
	jobCost      = 60  // about what one process of a package dealt out by test gets
)

func parseCosts(s string) (out costs, err error) {
	out = costs{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		var sec cost
		race, plain, both := strings.Cut(f[0], "/")
		sec.race, err = strconv.ParseFloat(race, 64)
		if err == nil && both {
			sec.plain, err = strconv.ParseFloat(plain, 64)
		}
		if err != nil || len(f) > 3 || len(f) < 2 {
			return nil, fmt.Errorf("costs.txt:%d: not \"seconds[/seconds] package [test]\": %s", n, sc.Text())
		}
		out[strings.Join(f[1:], " ")] = sec
	}
	return out, sc.Err()
}

// byTest are the packages of which c names tests.
func (c costs) byTest() map[string]bool {
	out := map[string]bool{}
	for key := range c {
		if pkg, _, ok := strings.Cut(key, " "); ok {
			out[pkg] = true
		}
	}
	return out
}

// ofTests are the costs of the tests of pkg. Those that c does not name share
// the cost of the package.
func (c costs) ofTests(pkg pkgTests) map[string]float64 {
	out := map[string]float64{}
	var others []string
	for _, t := range uniq(pkg.tests) {
		if sec, ok := c[pkg.path+" "+t]; ok {
			out[t] = sec.of(pkg)
		} else {
			others = append(others, t)
		}
	}
	each := cost{race: usualTest}.of(pkg)
	if sec, ok := c[pkg.path]; ok {
		each = sec.of(pkg) / float64(max(1, len(others)))
	}
	for _, t := range others {
		out[t] = each
	}
	return out
}

// ofWhole is the cost of all of pkg.
func (c costs) ofWhole(pkg pkgTests) float64 {
	sec, ok := c[pkg.path]
	if !ok {
		sec.race = usualPackage
	}
	return sec.of(pkg)
}

// split deals pkgs out to n parts: the packages of which c has tests test by
// test, the others whole; whichever costs most first, to the part with the
// least. The first part gets less seconds of tests less than the others.
func split(pkgs []pkgTests, c costs, n int, less float64) []part {
	byTest := c.byTest()
	parts := make([]part, n)
	var items []item
	for i, pkg := range pkgs {
		if !byTest[pkg.path] {
			items = append(items, item{pkg: i, cost: c.ofWhole(pkg)})
			continue
		}
		cost := c.ofTests(pkg)
		for _, t := range uniq(pkg.tests) {
			items = append(items, item{pkg: i, test: t, cost: cost[t]})
		}
	}
	for i, items := range deal(items, n, less) {
		some := map[int][]string{}
		for _, it := range items {
			if it.test == "" {
				parts[i].whole = append(parts[i].whole, pkgs[it.pkg])
				continue
			}
			some[it.pkg] = append(some[it.pkg], it.test)
		}
		for _, p := range slices.Sorted(maps.Keys(some)) {
			pkg := pkgs[p].only(some[p])
			pkg.cost = c.ofTests(pkgs[p])
			parts[i].some = append(parts[i].some, pkg)
		}
	}
	return parts
}

// only is pkg with the tests of these names; of one name in two files, both.
func (pkg pkgTests) only(names []string) pkgTests {
	var tests []string
	for _, t := range pkg.tests {
		if slices.Contains(names, t) {
			tests = append(tests, t)
		}
	}
	pkg.tests = tests
	return pkg
}

// jobs are what the part runs a process for each, the costliest first: a
// package it has whole, or some tests of one it does not.
func (p part) jobs(c costs) []job {
	var out []job
	for _, pkg := range p.whole {
		out = append(out, job{pkgTests: pkg, cost: c.ofWhole(pkg)})
	}
	for _, pkg := range p.some {
		var items []item
		var sum float64
		for _, t := range uniq(pkg.tests) {
			items = append(items, item{test: t, cost: pkg.cost[t]})
			sum += pkg.cost[t]
		}
		for _, its := range deal(items, min(len(items), int(sum/jobCost)+1), 0) {
			j := job{some: true}
			var names []string
			for _, it := range its {
				names = append(names, it.test)
				j.cost += it.cost
			}
			j.pkgTests = pkg.only(names)
			out = append(out, j)
		}
	}
	slices.SortStableFunc(out, func(a, b job) int { return cmp.Compare(b.cost, a.cost) })
	return out
}

type job struct {
	pkgTests
	some bool // not all tests of the package
	cost float64
}

type item struct {
	pkg  int
	test string // or "" for the whole package
	cost float64
}

// deal gives each item, the costliest first, to the part with the least.
// The first part counts as having less seconds already.
func deal(items []item, n int, less float64) [][]item {
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.cost, a.cost) })
	out, sum := make([][]item, n), make([]float64, n)
	sum[0] = less
	for _, it := range items {
		i := slices.Index(sum, slices.Min(sum))
		out[i] = append(out[i], it)
		sum[i] += it.cost
	}
	return out
}
