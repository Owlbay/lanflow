//go:build darwin && !ios

package helper

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// The other tests see no process of this machine: one of its own as root would
// only have them take longer.
var realProcesses = processes

func init() {
	processes, promptGone = func() ([]process, error) { return nil, nil }, 100*time.Millisecond
}

// The table has what is looked for: other users' processes, by the name of
// their file, and what /bin/sh is called there.
func TestProcesses(t *testing.T) {
	if !strings.HasPrefix("com.lanflow.helper", installedName) || len(installedName) != 16 {
		t.Errorf("installedName = %q", installedName)
	}
	began := time.Now()
	sh := exec.Command("/bin/sh", "-c", "sleep 5; true")
	if err := sh.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sh.Process.Kill(); _ = sh.Wait() }()
	time.Sleep(300 * time.Millisecond)
	all, err := realProcesses()
	if err != nil {
		t.Fatal(err)
	}
	find := func(pid int) process {
		i := slices.IndexFunc(all, func(p process) bool { return p.pid == pid })
		if i < 0 {
			t.Fatalf("no process %d among %d", pid, len(all))
		}
		return all[i]
	}
	if p := find(1); p.uid != 0 || p.name != "launchd" || !p.start.Before(began) {
		t.Errorf("launchd is %+v", p)
	}
	if p := find(sh.Process.Pid); p.uid != uint32(os.Getuid()) || p.ppid != os.Getpid() || !slices.Contains(shellNames, p.name) || p.start.Before(began.Add(-time.Second)) {
		t.Errorf("the shell is %+v", p)
	}
}

func fakeProcesses(t *testing.T, list func() ([]process, error)) {
	oldList, oldGone, oldEnds := processes, promptGone, commandEnds
	t.Cleanup(func() { processes, promptGone, commandEnds = oldList, oldGone, oldEnds })
	processes, promptGone, commandEnds = list, 100*time.Millisecond, 5*time.Second
}

func TestCommandRuns(t *testing.T) {
	now := time.Now()
	const osascript = 50
	for name, tc := range map[string]struct {
		more []process
		want bool
	}{
		"prompt":                 {nil, false},
		"authorizing":            {[]process{{60, osascript, 0, authorizeName, now}}, false},
		"shell":                  {[]process{{60, osascript, 0, "bash", now}}, true},
		"shell below":            {[]process{{60, osascript, 0, authorizeName, now}, {61, 60, 0, "bash", now}}, true},
		"somebody else's":        {[]process{{61, 1, 0, "bash", now}, {62, 61, 0, "cp", now}}, false},
		"copied helper":          {[]process{{61, 1, 0, copiedName, now}}, true},
		"installed one, started": {[]process{{61, 1, 0, installedName, now}}, false}, // by launchd, it may be
		"not root":               {[]process{{61, osascript, 501, "bash", now}}, false},
		"before":                 {[]process{{61, 1, 0, copiedName, now.Add(-time.Minute)}}, false},
	} {
		fakeProcesses(t, func() ([]process, error) {
			return append([]process{{1, 0, 0, "launchd", now.Add(-time.Hour)}, {osascript, 7, 501, "osascript", now}, {7, 1, 501, "Lanflow", now}}, tc.more...), nil
		})
		if got := commandRuns(osascript, now); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The user may have typed the password at the moment the prompt was taken back:
// what became of that goes by whether the command ran.
func TestCalledOffWhileAgreeing(t *testing.T) {
	c := newRegClient(t)
	began := time.Now()
	const sudo, trampoline, left = 80, 81, 82
	for _, tc := range []struct {
		name     string
		show     string        // the process of root that shows
		parent   int           // 0: launchd
		lasts    time.Duration // and for how long; 0: for good
		err      error         // of the list
		canceled bool          // for certain
		unknown  bool
	}{
		{name: "no command", canceled: true},
		{name: "somebody's shell", show: "sh", lasts: 300 * time.Millisecond, canceled: true},
		{name: "a root shell the user opened", show: "zsh", parent: sudo, canceled: true},
		{name: "a shell in that", show: "sh", parent: left, canceled: true},
		{name: "a shell of ours, about to run it", show: "sh", unknown: true},
		{name: "the same, by the trampoline", show: "sh", parent: trampoline, unknown: true},
		{name: "a shell whose parent has ended", show: "sh", parent: 99, unknown: true},
		{name: "ran", show: installedName, lasts: 300 * time.Millisecond},
		{name: "runs on", show: installedName, unknown: true},
		{name: "no list", err: errors.New("boom"), unknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked time.Time
			fakeProcesses(t, func() ([]process, error) {
				before := began.Add(-time.Hour)
				list := []process{
					{1, 0, 0, "launchd", before}, {9, 1, 0, installedName, before}, // the helper itself
					{sudo, 7, 0, "sudo", began}, {trampoline, 1, 0, authorizeName, before}, {left, sudo, 0, "zsh", before},
				}
				if d := time.Since(asked); tc.show != "" && d > 40*time.Millisecond && (tc.lasts == 0 || d < tc.lasts) {
					list = append(list, process{70, max(tc.parent, 1), 0, tc.show, asked})
				}
				return list, tc.err
			})
			commandEnds = 700 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.prompt = func() (string, error) { asked = time.Now(); cancel(); return "", errors.New("signal: killed") }
			err := runInstalledHelper(ctx, []string{"register"})
			if errors.Is(err, context.Canceled) != (tc.canceled || tc.unknown) || errors.Is(err, ErrCanceled) != tc.unknown {
				t.Errorf("err = %v", err)
			}
			if d := time.Since(asked); d < tc.lasts {
				t.Errorf("back after %v", d)
			}
		})
	}
}
