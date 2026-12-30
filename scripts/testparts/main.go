// Command testparts runs the tests of the module in parts, for CI to run them
// at the same time on several machines, and checks that each test ran once:
//
//	go run ./scripts/testparts -part 1/4 [-out DIR] [-less SECONDS] [-plain PACKAGES] [-same OS] [flags of go test]
//	go run ./scripts/testparts -check DIR
//
// The tests are read from the source files, so a new one is in a part without
// being named anywhere. A package is in one part whole, but for those of which
// costs.txt names tests: their tests are spread over all parts, and in a part
// over several processes. The parts are the same on every machine with the
// same files.
//
// A part fails where a test fails, and where one of its tests did not run or
// one that is not in it did. With -out it leaves its whole output there and,
// as a record, what it ran; -check fails unless the records of all parts
// together have every test once.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed costs.txt
var costsFile string

func main() {
	part := flag.String("part", "", "the part to run, as `1/4`")
	less := flag.Float64("less", 0, "give part 1 this many `seconds` of tests less, for what else its machine does; the same for all parts")
	plain := flag.String("plain", "", "run the tests of `packages`, separated by commas, and of those below them without the race detector")
	same := flag.String("same", "", "run without the race detector the packages that have the same files as on `os`, where they run with it")
	out := flag.String("out", "", "the `directory` for the output and the record of the part")
	check := flag.String("check", "", "check the records of all parts in `directory`")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: testparts -part 1/4 [-out dir] [-less seconds] [-plain packages] [-same os] [flags of go test]\n       testparts -check dir")
		flag.PrintDefaults()
	}
	// What is not a flag of ours is go test's.
	var own, tests []string
	for args := os.Args[1:]; len(args) > 0; args = args[1:] {
		if name := strings.TrimLeft(args[0], "-"); flag.Lookup(name) != nil && len(args) > 1 {
			own, args = append(own, args[0], args[1]), args[1:]
		} else if name, _, _ := strings.Cut(name, "="); flag.Lookup(name) != nil || name == "h" || name == "help" {
			own = append(own, args[0])
		} else {
			tests = append(tests, args[0])
		}
	}
	_ = flag.CommandLine.Parse(own) // exits on an error

	var err error
	switch {
	case *check != "" && *part == "":
		err = checkRecords(os.Stdout, *check)
	case *part != "" && *check == "":
		err = runPart(*part, *out, *plain, *same, *less, tests)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "testparts:", err)
		os.Exit(1)
	}
}

// record is what a part had to run and ran, by "package Test".
type record struct {
	Part, Of int
	All      []string // the tests of all parts
	Ran      []string // those that ended in this one: passed, failed or skipped
	Error    string   // why the part failed, or ""
}

func runPart(part, out, plain, same string, less float64, flags []string) error {
	var n, of int
	if _, err := fmt.Sscanf(part, "%d/%d", &n, &of); err != nil || n < 1 || n > of || part != fmt.Sprintf("%d/%d", n, of) {
		return fmt.Errorf("-part %q is not as 1/4", part)
	}
	pkgs, err := listTests(flags)
	if err != nil {
		return err
	}
	costs, err := parseCosts(costsFile)
	if err != nil {
		return err
	}
	if err := makePlain(pkgs, plain, flags); err != nil {
		return err
	}
	if same != "" && raced(flags) {
		if same == runtime.GOOS {
			return fmt.Errorf("-same %s: that is this system", same)
		}
		here, err := listFiles("", flags)
		if err != nil {
			return err
		}
		there, err := listFiles(same, flags)
		if err != nil {
			return err
		}
		makeSame(pkgs, here, there)
	}
	mine := split(pkgs, costs, of, less)[n-1]

	log := io.Discard
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(out, "go-test.log"))
		if err != nil {
			return err
		}
		defer f.Close()
		log = f
	}
	r := newReport(os.Stdout, log)
	started := time.Now()
	fmt.Printf("part %d of %d: %d of %d tests\n", n, of, len(mine.tests()), len(allTests(pkgs)))
	err = mine.run(r, costs, flags)
	missed := diff(mine.tests(), r.ran)
	if missed != nil {
		err = errors.Join(err, fmt.Errorf("not every test of the part ran once:\n%w", missed))
	}
	fmt.Printf("part %d of %d: %d tests ran in %s\n", n, of, len(r.ran), time.Since(started).Round(time.Second))
	if out == "" {
		return err
	}
	rec := record{Part: n, Of: of, All: allTests(pkgs), Ran: r.ran}
	if err != nil {
		rec.Error = err.Error()
	}
	b, jerr := json.MarshalIndent(rec, "", " ")
	if jerr != nil {
		return errors.Join(err, jerr)
	}
	return errors.Join(err, os.WriteFile(filepath.Join(out, fmt.Sprintf("part-%d-of-%d.json", n, of)), b, 0o644))
}

// run builds the tests of the part, all in one go for each to be compiled and
// linked once, and runs them in as many processes at a time as there are
// processors: with more, tests that wait for something may give up. The
// costliest go first, so that no processor is left with a long one at the end.
func (p part) run(r *report, c costs, flags []string) error {
	build, test := splitFlags(flags)
	dir, err := os.MkdirTemp("", "testparts-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	started := time.Now()
	bins := map[string]string{}
	for _, plain := range []bool{false, true} {
		var pkgs []pkgTests
		for _, pkg := range slices.Concat(p.whole, p.some) {
			if pkg.plain == plain {
				pkgs = append(pkgs, pkg)
			}
		}
		flags, sub := build, filepath.Join(dir, "asked")
		if plain {
			flags, sub = append(slices.Clone(build), "-race=false"), filepath.Join(dir, "plain")
		}
		if err := buildTests(sub, flags, pkgs, bins); err != nil {
			return err
		}
	}
	fmt.Printf("built in %s\n", time.Since(started).Round(time.Second))

	jobs := p.jobs(c)
	errs := make([]error, len(jobs))
	next := make(chan int)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range next {
				errs[i] = runTests(r, bins[jobs[i].path], jobs[i], test)
			}
		})
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	return errors.Join(errs...)
}

// checkRecords fails unless the records in dir, or in directories in it, are
// those of all parts of one run, all of them passed and together had every
// test once.
func checkRecords(w io.Writer, dir string) error {
	var files []string
	for _, pattern := range []string{"part-*-of-*.json", filepath.Join("*", "part-*-of-*.json")} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return err
		}
		files = append(files, found...)
	}
	if len(files) == 0 {
		return fmt.Errorf("no record of a part in %s", dir)
	}
	var recs []record
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		var rec record
		if err := json.Unmarshal(b, &rec); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		recs = append(recs, rec)
	}
	err := together(recs)
	if err == nil {
		fmt.Fprintf(w, "%d parts ran each of the %d tests once\n", len(recs), len(recs[0].All))
	}
	return err
}

func together(recs []record) error {
	var errs []error
	seen := map[int]bool{}
	var ran []string
	first := recs[0]
	for _, rec := range recs {
		if rec.Of != first.Of || !slices.Equal(rec.All, first.All) {
			errs = append(errs, fmt.Errorf("part %d/%d and part %d/%d are not of the same tests", first.Part, first.Of, rec.Part, rec.Of))
		}
		if seen[rec.Part] {
			errs = append(errs, fmt.Errorf("part %d/%d is there twice", rec.Part, rec.Of))
		}
		seen[rec.Part] = true
		if rec.Error != "" {
			why, _, _ := strings.Cut(rec.Error, "\n") // the rest is in its job
			errs = append(errs, fmt.Errorf("part %d/%d failed: %s", rec.Part, rec.Of, why))
		}
		ran = append(ran, rec.Ran...)
	}
	short := false // whether tests are missing for a reason that is told
	for n := 1; n <= first.Of; n++ {
		if !seen[n] {
			errs = append(errs, fmt.Errorf("there is no record of part %d/%d: it failed or was cut off, see its job", n, first.Of))
			short = true
		}
	}
	for _, rec := range recs {
		short = short || rec.Error != ""
	}
	if short {
		// What did not run is mostly that part's: a line for each of its
		// tests would hide the one that says so.
		return errors.Join(append(errs, diff(nil, extra(first.All, ran)))...)
	}
	return errors.Join(append(errs, diff(first.All, ran))...)
}

// extra are those of got that want does not have, or not as often.
func extra(want, got []string) (out []string) {
	count := map[string]int{}
	for _, t := range want {
		count[t]++
	}
	for _, t := range got {
		if count[t]--; count[t] < 0 {
			out = append(out, t)
		}
	}
	return out
}

// diff tells which of want are not in got as often, and the other way round;
// nil if they are the same.
func diff(want, got []string) error {
	count := map[string]int{}
	for _, t := range want {
		count[t]++
	}
	for _, t := range got {
		count[t]--
	}
	var lines []error
	for _, t := range slices.Sorted(maps.Keys(count)) {
		switch n := count[t]; {
		case n > 0:
			lines = append(lines, fmt.Errorf("  did not run: %s", t))
		case n < 0:
			lines = append(lines, fmt.Errorf("  ran, though it was not to, or twice: %s", t))
		}
	}
	return errors.Join(lines...)
}
