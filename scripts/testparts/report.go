package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// event is a line of test2json.
type event struct {
	Action, Package, Test, Output string
}

// report prints what go test would without -v: the output of the tests that
// fail and a line for each process of tests. All of the output goes to the log.
type report struct {
	mu  sync.Mutex
	out io.Writer
	log io.Writer
	ran []string // "package Test" of the tests that ended
}

func newReport(out, log io.Writer) *report { return &report{out: out, log: log} }

// process is what a report has of one process. Several run tests of one
// package at a time.
type process struct {
	*report
	held map[string][]string // the output of the tests not ended, by package and top-level test
}

func (r *report) process() *process { return &process{r, map[string][]string{}} }

// end is the line for the process: what it ran and how long it took.
func (r *process) end(what string, took time.Duration, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := "ok  "
	if err != nil {
		result = "FAIL"
	}
	line := fmt.Sprintf("%s\t%s\t%.3fs\n", result, what, took.Seconds())
	_, _ = io.WriteString(r.out, line)
	_, _ = io.WriteString(r.log, line)
}

func (r *process) add(e event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.Output != "" {
		_, _ = io.WriteString(r.log, e.Output)
	}
	top, sub, _ := strings.Cut(e.Test, "/")
	key := e.Package + " " + top
	switch e.Action {
	case "output":
		if frame := strings.TrimLeft(e.Output, " "); strings.HasPrefix(frame, "=== ") || e.Output == "PASS\n" {
			return
		}
		r.held[key] = append(r.held[key], e.Output)
	case "pass", "skip", "fail":
		if top != "" {
			if sub != "" {
				return
			}
			r.ran = append(r.ran, key)
			if e.Action == "fail" {
				r.print(key)
			}
			delete(r.held, key)
			return
		}
		if e.Action != "fail" {
			delete(r.held, key)
			return
		}
		for _, k := range slices.Sorted(maps.Keys(r.held)) {
			if k != key && strings.HasPrefix(k, key) { // what ran as it broke off
				r.print(k)
				delete(r.held, k)
			}
		}
		r.print(key)
		delete(r.held, key)
	}
}

func (r *process) print(key string) {
	for _, s := range r.held[key] {
		_, _ = io.WriteString(r.out, s)
	}
}

// testFlags are the flags of go test that are for the tests, not for their
// build.
var testFlags = []string{"count", "cpu", "failfast", "fullpath", "parallel", "short", "shuffle", "timeout", "v"}

// splitFlags are the flags of go test that build the tests, and those for the
// tests as a test binary takes them.
func splitFlags(flags []string) (build, test []string) {
	test = []string{"-test.v=test2json", "-test.paniconexit0", "-test.timeout=10m"} // as go test does
	forTests := false
	for _, f := range flags {
		if !strings.HasPrefix(f, "-") { // the value of the flag before
			if forTests {
				test[len(test)-1] += "=" + f
			} else {
				build = append(build, f)
			}
			continue
		}
		name := strings.TrimLeft(f, "-")
		key, _, _ := strings.Cut(name, "=")
		if forTests = slices.Contains(testFlags, key); !forTests {
			build = append(build, f)
		} else if key != "v" { // all is in the log as it is
			test = append(test, "-test."+name)
		}
	}
	return build, test
}

// buildTests builds the test binaries of pkgs in dir, by package.
func buildTests(dir string, flags []string, pkgs []pkgTests) (map[string]string, error) {
	bins := map[string]string{}
	// Binaries have the last element of the package's path for a name, and go
	// test refuses two of one name: a second one is built in a further go.
	var batches [][]string
	used := map[string]int{}
	for _, pkg := range pkgs {
		name := path.Base(pkg.path)
		n := used[name]
		used[name]++
		if n == len(batches) {
			batches = append(batches, nil)
		}
		batches[n] = append(batches[n], pkg.path)
		bins[pkg.path] = filepath.Join(dir, fmt.Sprint(n), name+".test")
		if runtime.GOOS == "windows" {
			bins[pkg.path] += ".exe"
		}
	}
	for n, paths := range batches {
		out := filepath.Join(dir, fmt.Sprint(n))
		if err := os.Mkdir(out, 0o755); err != nil {
			return nil, err
		}
		args := slices.Concat([]string{"test", "-c", "-ldflags=-s -w", "-o", out + string(filepath.Separator)}, flags, paths)
		cmd := exec.Command("go", args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("building the tests: %w", err)
		}
	}
	return bins, nil
}

// runTests runs the tests of j in bin, its test binary, and reports them.
func runTests(r *report, bin string, j job, flags []string) error {
	args := slices.Concat([]string{"tool", "test2json", "-p", j.path, bin}, flags)
	what := j.path
	if j.some {
		names := uniq(j.tests)
		args = append(args, "-test.run=^("+strings.Join(names, "|")+")$")
		what += fmt.Sprintf(" (%d tests)", len(names))
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = j.dir
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	p := r.process()
	sc := bufio.NewReader(pipe)
	for {
		line, err := sc.ReadBytes('\n')
		if len(line) > 0 {
			var e event
			if json.Unmarshal(line, &e) != nil {
				e = event{Action: "output", Package: j.path, Output: string(line)}
			}
			p.add(e)
		}
		if err != nil {
			break
		}
	}
	err = cmd.Wait()
	p.end(what, time.Since(started), err)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
