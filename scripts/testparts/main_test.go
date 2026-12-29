package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// some are packages as listTests has them: one of many tests, two of which
// have one name (in the package and beside it), and others.
func some() []pkgTests {
	big := pkgTests{path: "m/view", tests: []string{"TestTwice", "TestTwice"}}
	for i := range 40 {
		big.tests = append(big.tests, fmt.Sprintf("Test%02d", i))
	}
	slices.Sort(big.tests)
	return []pkgTests{{path: "m/app", tests: []string{"TestA", "TestB"}}, {path: "m/core", tests: []string{"TestA"}}, big}
}

// TestSplit: every test is in one part, whether costs.txt names it or not, and
// the slow ones are apart.
func TestSplit(t *testing.T) {
	c := costs{"m/app": {race: 60}, "m/view Test03": {race: 90}, "m/view Test04": {race: 80}, "m/view TestGone": {race: 70}}
	for n := 1; n <= 7; n++ {
		var got []string
		for i, p := range split(some(), c, n, 0) {
			got = append(got, p.tests()...)
			if ts := p.tests(); n > 1 && slices.Contains(ts, "m/view Test03") && slices.Contains(ts, "m/view Test04") {
				t.Errorf("part %d/%d has both slow tests", i+1, n)
			}
			for _, pkg := range p.whole {
				if pkg.path == "m/view" {
					t.Errorf("part %d/%d has all of m/view", i+1, n)
				}
			}
		}
		if err := diff(allTests(some()), got); err != nil {
			t.Errorf("%d parts:\n%v", n, err)
		}
	}
}

// TestCheck: the records of all parts pass; without one test, one part, or
// with a test too many they do not.
func TestCheck(t *testing.T) {
	recs := func() (out []record) {
		for i, p := range split(some(), costs{"m/view Test03": {race: 9}}, 3, 0) {
			out = append(out, record{Part: i + 1, Of: 3, All: allTests(some()), Ran: p.tests()})
		}
		return out
	}
	for _, tc := range []struct {
		name, want string
		spoil      func(r []record) []record
	}{
		{"whole", "", func(r []record) []record { return r }},
		{"a test left out", "did not run: m/", func(r []record) []record { r[1].Ran = r[1].Ran[1:]; return r }},
		{"a test twice", "or twice: m/", func(r []record) []record { r[1].Ran = append(r[1].Ran, r[0].Ran[0]); return r }},
		{"a part missing", "no record of part 3/3", func(r []record) []record { return r[:2] }},
		{"a part twice", "part 1/3 is there twice", func(r []record) []record { return append(r, r[0]) }},
		{"a part failed", "part 2/3 failed: no", func(r []record) []record { r[1].Error = "no"; return r }},
		{"of other files", "not of the same tests", func(r []record) []record { r[2].All = r[2].All[1:]; return r }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for i, rec := range tc.spoil(recs()) {
				b, err := json.Marshal(rec)
				if err != nil {
					t.Fatal(err)
				}
				in := filepath.Join(dir, fmt.Sprint("tests-", i)) // as actions/download-artifact lays them out
				if err := os.MkdirAll(in, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(in, fmt.Sprintf("part-%d-of-%d.json", rec.Part, rec.Of)), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := checkRecords(&strings.Builder{}, dir)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("%v, want %q", err, tc.want)
			}
		})
	}
	// A part that failed or left no record is one line, not one for each of its
	// tests; a test that ran twice still shows.
	for _, tc := range []struct {
		name  string
		lines int
		spoil func(r []record) []record
	}{
		{"no record", 1, func(r []record) []record { return r[:2] }},
		{"a record of a failure", 1, func(r []record) []record {
			r[1].Ran, r[1].Error = nil, "exit status 1\nnot every test of the part ran once:\n  did not run: m/app TestA"
			return r
		}},
		{"and a test twice", 2, func(r []record) []record { r[1].Ran = append(r[1].Ran, r[0].Ran[0]); return r[:2] }},
	} {
		if err := together(tc.spoil(recs())); err == nil || strings.Count(err.Error(), "\n")+1 != tc.lines {
			t.Errorf("%s: %v, want %d lines", tc.name, err, tc.lines)
		}
	}
	if err := checkRecords(&strings.Builder{}, t.TempDir()); err == nil {
		t.Error("passes without any record")
	}
}

func TestTestsIn(t *testing.T) {
	got, err := testsIn("x_test.go", []byte(`package x
import "testing"
func TestA(t *testing.T) {}
func Test(t *testing.T) {}
func Test_b(tt *testing.T) {}
func Testing(t *testing.T) {}
func TestMain(m *testing.M) {}
func TestHelper(t *testing.T, n int) {}
func (s suite) TestMethod(t *testing.T) {}
func BenchmarkA(b *testing.B) {}
func FuzzA(f *testing.F) {}
func ExampleRun() {
	// Output: 1
}
func ExampleNot() {}
`))
	if want := []string{"TestA", "Test", "Test_b", "FuzzA", "ExampleRun"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%q (%v), want %q", got, err, want)
	}
}

// TestReport: a test that fails shows its output, one that passes does not;
// both ran.
func TestReport(t *testing.T) {
	var out, log strings.Builder
	r := newReport(&out, &log)
	p := r.process()
	for _, e := range []event{
		{Action: "output", Package: "m/a", Test: "TestGood", Output: "    a_test.go:1: fine\n"},
		{Action: "pass", Package: "m/a", Test: "TestGood"},
		{Action: "output", Package: "m/a", Test: "TestBad", Output: "=== RUN   TestBad\n"},
		{Action: "output", Package: "m/a", Test: "TestBad/sub", Output: "    a_test.go:2: wrong\n"},
		{Action: "fail", Package: "m/a", Test: "TestBad/sub"},
		{Action: "fail", Package: "m/a", Test: "TestBad"},
		{Action: "output", Package: "m/a", Test: "TestHangs", Output: "panic: test timed out\n"},
		{Action: "output", Package: "m/a", Output: "FAIL\tm/a\t1s\n"},
		{Action: "fail", Package: "m/a"},
	} {
		p.add(e)
	}
	if got, want := out.String(), "    a_test.go:2: wrong\npanic: test timed out\nFAIL\tm/a\t1s\n"; got != want {
		t.Errorf("prints %q, want %q", got, want)
	}
	if want := []string{"m/a TestGood", "m/a TestBad"}; !slices.Equal(r.ran, want) {
		t.Errorf("ran %q, want %q", r.ran, want)
	}
	if !strings.Contains(log.String(), "fine") {
		t.Errorf("the log has %q", log.String())
	}
}

// TestJobs: the processes of a part have its tests once, a package it has whole
// in one of them, and the costliest comes first.
func TestJobs(t *testing.T) {
	c := costs{"m/app": {race: 90}, "m/view": {race: 80}, "m/view Test03": {race: 100}}
	for i, p := range split(some(), c, 2, 0) {
		var got []string
		jobs := p.jobs(c)
		for k, j := range jobs {
			got = append(got, allTests([]pkgTests{j.pkgTests})...)
			if k > 0 && j.cost > jobs[k-1].cost {
				t.Errorf("part %d: %v (%v s) comes after one of %v s", i+1, j.tests, j.cost, jobs[k-1].cost)
			}
			if j.some != (j.path == "m/view") {
				t.Errorf("part %d: %s has some of its tests: %v", i+1, j.path, j.some)
			}
		}
		if err := diff(p.tests(), got); err != nil {
			t.Errorf("part %d:\n%v", i+1, err)
		}
	}
	if n := len(split(some(), c, 1, 0)[0].jobs(c)); n < 5 { // app, core and at least three of view
		t.Errorf("%d processes", n)
	}
}

// TestLess: the first part gets fewer tests, and none is lost.
func TestLess(t *testing.T) {
	parts := split(some(), costs{"m/view Test03": {race: 1}}, 3, 9)
	var got []string
	cost := make([]float64, 3)
	for i, p := range parts {
		got = append(got, p.tests()...)
		for _, j := range p.jobs(costs{"m/view Test03": {race: 1}}) {
			cost[i] += j.cost
		}
	}
	if err := diff(allTests(some()), got); err != nil {
		t.Error(err)
	}
	if d := cost[1] - cost[0]; d < 7 || d > 11 {
		t.Errorf("the parts cost %v", cost)
	}
}

// TestPlain: the packages asked for and those below them are marked, not one
// whose name only begins the same, and cost less; all are where nothing runs
// with the race detector.
func TestPlain(t *testing.T) {
	list := func() []pkgTests {
		var out []pkgTests
		for _, path := range []string{"m/app", "m/app/remote", "m/view", "m/view/env", "m/viewer"} {
			out = append(out, pkgTests{path: path, tests: []string{"TestA"}})
		}
		return out
	}
	race := []string{"-race", "-shuffle=on"}
	for _, tc := range []struct {
		roots string
		flags []string
		want  []bool
	}{
		{"", race, []bool{false, false, false, false, false}},
		{"m/view", race, []bool{false, false, true, true, false}},
		{"m/view,m/app", race, []bool{true, true, true, true, false}},
		{"m/view", []string{"-shuffle=on"}, []bool{true, true, true, true, true}},
		{"", []string{"-race=false"}, []bool{true, true, true, true, true}},
	} {
		pkgs := list()
		if err := makePlain(pkgs, tc.roots, tc.flags); err != nil {
			t.Fatal(err)
		}
		for i, pkg := range pkgs {
			if pkg.plain != tc.want[i] {
				t.Errorf("%q, %q: %s is marked %v", tc.roots, tc.flags, pkg.path, pkg.plain)
			}
		}
	}

	pkgs := list()
	if err := makePlain(pkgs, "m/view,m/gone", race); err == nil {
		t.Error("takes a package that is not there")
	}
	pkgs = list()
	if err := makePlain(pkgs, "m/view,m/app", race); err != nil {
		t.Fatal(err)
	}
	c, err := parseCosts("50 m/view TestA\n50/20 m/view/env\n50/20 m/viewer\n0/20 m/app TestA\n")
	if err != nil {
		t.Fatal(err)
	}
	if a, b, w, p := c.ofTests(pkgs[2])["TestA"], c.ofWhole(pkgs[3]), c.ofWhole(pkgs[4]), c.ofTests(pkgs[0])["TestA"]; a != 50*plainCost || b != 20 || w != 50 || p != 20 {
		t.Errorf("cost %v, %v, %v and %v", a, b, w, p)
	}
	for _, j := range split(pkgs, c, 1, 0)[0].jobs(c) {
		if j.plain != (j.path != "m/viewer") {
			t.Errorf("%s runs with plain %v", j.path, j.plain)
		}
	}
}

// TestSame: only a package with the same files on the other system loses the
// race detector.
func TestSame(t *testing.T) {
	var pkgs []pkgTests
	for _, path := range []string{"m/model", "m/tray", "m/mac", "m/view"} {
		pkgs = append(pkgs, pkgTests{path: path, tests: []string{"TestA"}})
	}
	pkgs[3].plain = true // by -plain
	here := map[string][]string{
		"m/model": {"a.go", "a_test.go"},
		"m/tray":  {"tray.go", "tray_darwin.go"},
		"m/mac":   {"mac.go"},
		"m/view":  {"view.go", "view_darwin.go"},
	}
	there := map[string][]string{
		"m/model": {"a.go", "a_test.go"},
		"m/tray":  {"tray.go", "tray_linux.go"},
		"m/view":  {"view.go"},
	}
	makeSame(pkgs, here, there)
	var got []bool
	for _, pkg := range pkgs {
		got = append(got, pkg.plain)
	}
	if want := []bool{true, false, false, true}; !slices.Equal(got, want) {
		t.Errorf("without the race detector: %v, want %v", got, want)
	}
}

// TestListFiles: of this module, a package without a file for one system has
// the same files on another, and some package has not.
func TestListFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list twice")
	}
	t.Chdir(filepath.Join("..", "..")) // the module, where the command runs
	other := "linux"
	if runtime.GOOS == other {
		other = "darwin"
	}
	// Without -race, which go list refuses where cgo is off, as on Windows.
	here, err := listFiles("", nil)
	if err != nil {
		t.Fatal(err)
	}
	there, err := listFiles(other, nil)
	if err != nil {
		t.Fatal(err)
	}
	const self = "lanflow/scripts/testparts"
	if !slices.Contains(here[self], "main_test.go") || !slices.Equal(here[self], there[self]) {
		t.Errorf("%s has %q here and %q on %s", self, here[self], there[self], other)
	}
	differ := 0
	for path, files := range here {
		if !slices.Equal(files, there[path]) {
			differ++
		}
	}
	if differ == 0 || differ == len(here) {
		t.Errorf("%d of %d packages have other files on %s", differ, len(here), other)
	}
}

func TestSplitFlags(t *testing.T) {
	build, test := splitFlags([]string{"-race", "-shuffle=on", "-tags", "x", "-timeout", "20m", "-v"})
	if want := []string{"-race", "-tags", "x"}; !slices.Equal(build, want) {
		t.Errorf("build with %q, want %q", build, want)
	}
	if want := []string{"-test.v=test2json", "-test.paniconexit0", "-test.timeout=10m", "-test.shuffle=on", "-test.timeout=20m"}; !slices.Equal(test, want) {
		t.Errorf("test with %q, want %q", test, want)
	}
}

// TestCosts: costs.txt is well formed.
func TestCosts(t *testing.T) {
	if _, err := parseCosts(costsFile); err != nil {
		t.Error(err)
	}
	for _, line := range []string{"TestX 3\n", "3/ m/a\n", "3 m/a TestX 4\n"} {
		if _, err := parseCosts(line); err == nil {
			t.Errorf("takes %q", line)
		}
	}
}
