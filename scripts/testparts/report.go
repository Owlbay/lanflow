package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
)

// event is a line of go test -json.
type event struct {
	Action, Package, Test, Output, ImportPath string
}

// report prints what go test would without -v: the output of the tests that
// fail and a line for each package. All of the output goes to the log.
type report struct {
	mu  sync.Mutex
	out io.Writer
	log io.Writer
	ran []string // "package Test" of the tests that ended

	held map[string][]string // the output of the tests not ended, by package and top-level test
}

func newReport(out, log io.Writer) *report {
	return &report{out: out, log: log, held: map[string][]string{}}
}

func (r *report) add(e event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.Output != "" {
		_, _ = io.WriteString(r.log, e.Output)
	}
	top, sub, _ := strings.Cut(e.Test, "/")
	key := e.Package + " " + top
	switch e.Action {
	case "build-output":
		_, _ = io.WriteString(r.out, e.Output)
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
			for _, s := range r.held[key] {
				if strings.HasPrefix(s, "ok ") {
					_, _ = io.WriteString(r.out, s)
				}
			}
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

func (r *report) print(key string) {
	for _, s := range r.held[key] {
		_, _ = io.WriteString(r.out, s)
	}
}

// goTest runs go test with args and reports it.
func goTest(r *report, args []string) error {
	cmd := exec.Command("go", append([]string{"test", "-json"}, args...)...)
	cmd.Stderr = os.Stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewReader(pipe)
	for {
		line, err := sc.ReadBytes('\n')
		if len(line) > 0 {
			var e event
			if json.Unmarshal(line, &e) != nil {
				e = event{Action: "build-output", Output: string(line)}
			}
			r.add(e)
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("go test %s: %w", strings.Join(args[len(args)-1:], " "), err)
	}
	return nil
}
