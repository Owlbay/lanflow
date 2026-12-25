//go:build darwin && !ios

package helper

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// osascript does not say when the user has agreed, and the command goes on as
// root when osascript is killed. What there is to see is the table of the
// processes: whoever they belong to, it has their names, owners and starts.

// process is one of them.
type process struct {
	pid, ppid int
	uid       uint32 // effective
	name      string // of its file, at most 16 bytes
	start     time.Time
}

// processes lists them; tests replace it.
var processes = func() ([]process, error) {
	list, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	out := make([]process, len(list))
	for i := range list {
		p := &list[i]
		out[i] = process{
			pid: int(p.Proc.P_pid), ppid: int(p.Eproc.Ppid), uid: p.Eproc.Ucred.Uid,
			name: unix.ByteSliceToString(p.Proc.P_comm[:]), start: time.Unix(p.Proc.P_starttime.Unix()),
		}
	}
	return out, nil
}

// The names of what runs as root for us, as processes has them.
const (
	copiedName    = "lanflow-helper"   // verifiedExec's
	installedName = "com.lanflow.help" // installedHelperBin
	authorizeName = "security_authtra" // what osascript has become root with
)

var shellNames = []string{"sh", "bash", "zsh", "dash"} // which /bin/sh is

// rootSince are the processes of root that began since then.
func rootSince(since time.Time) (root, all []process, err error) {
	all, err = processes()
	for _, p := range all {
		if p.uid == 0 && !p.start.Before(since.Add(-time.Second)) {
			root = append(root, p)
		}
	}
	return root, all, err
}

// commandRuns reports whether the user has agreed in the prompt of the
// osascript that runs as pid since then: something it started is root.
var commandRuns = func(pid int, since time.Time) bool {
	root, all, err := rootSince(since)
	if err != nil {
		return false
	}
	parent := map[int]int{}
	for _, p := range all {
		parent[p.pid] = p.ppid
	}
	return slices.ContainsFunc(root, func(p process) bool {
		if p.name == authorizeName { // may come before the yes
			return false
		}
		if p.name == copiedName {
			return true
		}
		at := p.ppid
		for range len(all) {
			if at == pid {
				return true
			}
			if at <= 1 {
				break
			}
			at = parent[at]
		}
		return false
	})
}

// maybeOurShell reports whether p, of root, is a shell that may run the
// command of an osascript that was killed: what osascript left has launchd for
// a parent. One that the user opened (sudo -s) comes from another program. When
// in doubt it is ours, which only takes longer.
func maybeOurShell(p process, all []process) bool {
	for range len(all) {
		if !slices.Contains(shellNames, p.name) {
			return p.pid <= 1 || p.name == authorizeName
		}
		i := slices.IndexFunc(all, func(q process) bool { return q.pid == p.ppid })
		if i < 0 {
			return true // it has ended since
		}
		p = all[i]
	}
	return true
}

var (
	// promptGone is how long after osascript was killed a command it had just
	// been given shows at the latest.
	promptGone = 2 * time.Second
	// commandEnds is how long one runs at most: the helper before it gets 30 s
	// to end (service, stopService), and the new one some to start.
	commandEnds = time.Minute
)

// afterKill is what became of the command, installed's own or that of a copy,
// whose osascript was killed for the end of ctx: the user may have agreed at
// the same moment. The error of ctx when it did not run, and nil when it did
// and is over, which leaves open how it went. ErrCanceled together with the
// error of ctx when that cannot be told.
func afterKill(ctx context.Context, since time.Time, installed bool) error {
	quiet, ran := time.Now(), false
	for limit := time.Now().Add(commandEnds); ; time.Sleep(promptGone / 20) {
		root, all, err := rootSince(since)
		if err != nil || time.Now().After(limit) {
			return fmt.Errorf("%w: %w", ErrCanceled, ctx.Err())
		}
		for _, p := range root {
			ours := p.name == copiedName || installed && strings.HasPrefix(p.name, installedName)
			if ran = ran || ours; ours || p.name == authorizeName || maybeOurShell(p, all) {
				quiet = time.Now()
			}
		}
		switch {
		case time.Since(quiet) < promptGone:
		case ran:
			return nil
		default:
			return ctx.Err()
		}
	}
}
