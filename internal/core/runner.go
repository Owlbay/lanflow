package core

//lint:file-ignore U1000 some of this file is used on other platforms only.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lanflow/internal/i18n"
)

// stopGrace is how long Stop waits after the graceful signal before killing.
const stopGrace = 5 * time.Second

// unixSocketPathLimit is the usable length of sun_path on macOS (104 bytes
// including the NUL) and the lower bound we accept everywhere. Declared here
// (not in the unix file) so tests compile on every platform.
const unixSocketPathLimit = 100

// execRunner starts Mihomo as a plain child process of the current user.
// It only ever manages the process it spawned itself.
type execRunner struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	adopted   *os.Process // a Mihomo taken over from a previous Lanflow (adopt.go); cmd is nil then
	spec      Spec
	logf      *rotatingFile
	done      chan struct{} // closed when Wait returns
	releaseCh chan struct{} // closed when Release abandons an adopted process
	exited    chan error    // replaced on every Start
	stopping  bool          // Stop was called; the exit is expected
}

// ownPIDs are the cores execRunner started and that still run; on Windows
// the controller pipe is only trusted when one of them (or the helper's
// core) serves it.
var (
	ownMu   sync.Mutex
	ownPIDs = map[int]bool{}
)

func trackServer(pid int)   { ownMu.Lock(); ownPIDs[pid] = true; ownMu.Unlock() }
func untrackServer(pid int) { ownMu.Lock(); delete(ownPIDs, pid); ownMu.Unlock() }
func ownServer(pid int) bool {
	ownMu.Lock()
	defer ownMu.Unlock()
	return ownPIDs[pid]
}

func newExecRunner() Runner {
	return &execRunner{exited: make(chan error, 1)}
}

// buildArgs returns the Mihomo command line for spec (without argv[0]).
func buildArgs(spec Spec) []string {
	args := []string{"-d", spec.WorkDir, "-f", spec.Config}
	return append(args, controllerArgs(spec)...)
}

// withoutProxyEnv strips proxy-related environment variables inherited from
// the parent process so Mihomo's direct dials, delay checks, and provider
// fetches never route through a stale or unintended environment proxy.
func withoutProxyEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (strings.EqualFold(k, "HTTP_PROXY") ||
			strings.EqualFold(k, "HTTPS_PROXY") ||
			strings.EqualFold(k, "ALL_PROXY") ||
			strings.EqualFold(k, "NO_PROXY") ||
			strings.EqualFold(k, "CGI_HTTP_PROXY")) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// withDefaultCoreMemEnv injects conservative Go GC defaults for the Mihomo
// subprocess when the user/environment did not explicitly configure GOGC or
// GOMEMLIMIT, cutting steady-state core RSS without limiting burst throughput.
func withDefaultCoreMemEnv(env []string) []string {
	var hasGOGC, hasMemLimit bool
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(k, "GOGC") {
			hasGOGC = true
		} else if strings.EqualFold(k, "GOMEMLIMIT") {
			hasMemLimit = true
		}
	}
	if !hasGOGC {
		env = append(env, "GOGC=40")
	}
	if !hasMemLimit {
		env = append(env, "GOMEMLIMIT=96MiB")
	}
	return env
}

func (r *execRunner) Start(ctx context.Context, spec Spec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runningLocked() {
		return errors.New(i18n.T("Mihomo 内核已在运行，请先停止"))
	}
	if err := checkSpec(spec); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(spec.WorkDir, 0o755); err != nil {
		return fmt.Errorf(i18n.T("无法创建内核工作目录 %s：%w"), spec.WorkDir, err)
	}
	killOrphan(spec.WorkDir)
	if err := prepareController(spec); err != nil {
		return err
	}
	logf, err := openRotatingFile(spec.LogFile, logMaxSize)
	if err != nil {
		return fmt.Errorf(i18n.T("无法打开内核日志 %s：%w"), spec.LogFile, err)
	}

	cmd := exec.Command(spec.Bin, buildArgs(spec)...)
	cmd.Dir = spec.WorkDir
	cmd.Env = withDefaultCoreMemEnv(append(append(withoutProxyEnv(os.Environ()), extraEnv()...), spec.Env...))
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return fmt.Errorf(i18n.T("无法启动 Mihomo 内核 %s：%w"), spec.Bin, err)
	}

	writePID(spec.WorkDir, cmd.Process.Pid)
	trackServer(cmd.Process.Pid)
	r.cmd = cmd
	r.adopted = nil
	r.spec = spec
	r.logf = logf
	r.stopping = false
	r.releaseCh = nil
	r.done = make(chan struct{})
	r.exited = make(chan error, 1)
	go r.wait(cmd, logf, spec, r.done, r.exited)
	return nil
}

// wait reaps the child and reports unexpected exits.
func (r *execRunner) wait(cmd *exec.Cmd, logf *rotatingFile, spec Spec, done chan struct{}, exited chan error) {
	err := cmd.Wait()
	untrackServer(cmd.Process.Pid)
	_ = logf.Close()
	cleanupController(spec)
	removePIDIf(spec.WorkDir, cmd.Process.Pid)

	r.mu.Lock()
	stopping := r.stopping
	close(done)
	r.mu.Unlock()

	if !stopping {
		exited <- exitError(err, spec.LogFile)
	}
}

// exitError shapes a Wait error into a user-facing message with log tail.
func exitError(waitErr error, logFile string) error {
	reason := i18n.T("退出码 0")
	if waitErr != nil {
		reason = waitErr.Error()
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			reason = ee.ProcessState.String()
		}
	}
	msg := i18n.Tf("Mihomo 内核意外退出（%s）", reason)
	if tail := tailLines(logFile, logTailLines); tail != "" {
		msg += i18n.T("，最近日志：\n") + tail
	}
	return errors.New(msg)
}

func (r *execRunner) Stop(ctx context.Context) error {
	r.mu.Lock()
	cmd, done, adopted := r.cmd, r.done, r.adopted
	if cmd == nil && adopted == nil {
		r.mu.Unlock()
		return nil
	}
	r.stopping = true
	r.mu.Unlock()
	if cmd == nil {
		return r.stopAdopted(ctx, adopted, done)
	}

	select {
	case <-done:
	default:
		if err := interrupt(cmd.Process); err != nil {
			_ = cmd.Process.Kill()
		}
	}

	timer := time.NewTimer(stopGrace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-done
	}

	r.mu.Lock()
	if r.cmd == cmd {
		r.cmd = nil
		r.logf = nil
	}
	r.mu.Unlock()
	return nil
}

func (r *execRunner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runningLocked()
}

func (r *execRunner) runningLocked() bool {
	if r.cmd == nil && r.adopted == nil {
		return false
	}
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

func (r *execRunner) Exited() <-chan error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exited
}

// checkSpec validates the parts of a Spec every runner needs.
func checkSpec(spec Spec) error {
	switch {
	case strings.TrimSpace(spec.Bin) == "":
		return fmt.Errorf(i18n.T("%w：未指定内核路径"), ErrNotFound)
	case spec.WorkDir == "" || !filepath.IsAbs(spec.WorkDir):
		return fmt.Errorf(i18n.T("内核工作目录必须是绝对路径：%q"), spec.WorkDir)
	case spec.Config == "" || !filepath.IsAbs(spec.Config):
		return fmt.Errorf(i18n.T("内核配置文件必须是绝对路径：%q"), spec.Config)
	case spec.Controller == "":
		return errors.New(i18n.T("未指定内核控制器地址"))
	case spec.LogFile == "" || !filepath.IsAbs(spec.LogFile):
		return fmt.Errorf(i18n.T("内核日志文件必须是绝对路径：%q"), spec.LogFile)
	}
	if _, err := os.Stat(spec.Config); err != nil {
		return fmt.Errorf(i18n.T("内核配置文件不可用 %s：%w"), spec.Config, err)
	}
	return nil
}
