package app

import (
	"errors"
	"os/exec"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"lanflow/internal/applog"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Local error collection (docs/feedback-api.md): errors.jsonl in the log
// directory records Error level lines of the run log (applog.Logger
// forwards them), unexpected exits of the core (handleCrash) and panics
// (goBackground, CatchPanic). The previous run's crash is offered for a
// report at the next start with a "crash-report" notice.

func (s *Service) version() string {
	if s.opt.Version != "" {
		return s.opt.Version
	}
	return "dev"
}

// openErrorLog opens errors.jsonl and queues the crash-report notice when
// the previous run crashed. Called by NewService once state exists.
func (s *Service) openErrorLog() {
	s.elog = applog.OpenErrors(s.opt.LogDir, s.version())
	s.alog.SetErrors(s.elog)
	s.elog.OnAdd(s.errorRecorded)
	if s.opt.CaptureCrashes {
		s.elog.CaptureCrashOutput()
	}
	if r, ok := s.elog.TakeCrash(); ok {
		s.fb.mu.Lock()
		s.fb.lastCrash = &r
		s.fb.mu.Unlock()
		s.alog.Unrecorded(applog.Warn, "the previous run crashed: %s", r.Message)
		s.state.notices = append(s.state.notices, Notice{
			Kind:   "crash-report",
			Title:  i18n.T("上次异常退出，是否反馈？"),
			Detail: r.Message,
		})
	}
}

// ArmCrashOutput points fatal errors at crash.txt again, when
// Options.CaptureCrashes is set. main calls it once the app is ready:
// mygo.App.Run points the runtime's crash output at mygo's own crash.log,
// which nothing reads at the next start.
func (s *Service) ArmCrashOutput() {
	if s.opt.CaptureCrashes {
		s.elog.ArmCrashOutput()
	}
}

// CatchPanic is deferred by main at the top of the main goroutine: a
// panic is recorded in errors.jsonl (and offered for a report at the next
// start), then raised again so the app exits as it would have.
func (s *Service) CatchPanic(where string) {
	if v := recover(); v != nil {
		s.elog.RecordPanic(where, v, debug.Stack())
		panic(v)
	}
}

var exitStatusRe = regexp.MustCompile(`exit status (-?\d+)`)

// recentLogKeys are the texts that put the core's last log lines after the
// reason of an exit (core.exitError and the phone tunnels write them).
var recentLogKeys = []string{"，最近日志：\n", "系统 VPN 已断开，最近日志：\n%s", "系统 VPN 已断开（%s），最近日志：\n%s"}

// exitTextLanguages are the languages an exit's text may be in: the one
// shown first, as a text is seldom older than a change of the language and
// asking for another one loads its table.
func exitTextLanguages() []string {
	shown := i18n.Lang()
	return append([]string{shown}, slices.DeleteFunc(slices.Clone(i18n.Languages), func(l string) bool { return l == shown })...)
}

// cutRecentLog splits the text of a core exit into the reason and the log
// lines after it.
func cutRecentLog(text string) (reason, tail string, ok bool) {
	if !strings.Contains(text, "\n") {
		return text, "", false
	}
	for _, lang := range exitTextLanguages() {
		for _, key := range recentLogKeys {
			if reason, tail, ok = strings.Cut(text, recentLogMark(i18n.In(lang, key))); ok {
				return strings.TrimRightFunc(reason, func(r rune) bool { return isStop(r) || unicode.IsSpace(r) }), strings.TrimLeft(tail, "\n"), true
			}
		}
	}
	return text, "", false
}

// recentLogMark is the last clause of the first line of format, which
// announces the log, with the line's end: "Recent log:\n".
func recentLogMark(format string) string {
	line, _, _ := strings.Cut(format, "\n")
	words := strings.TrimRightFunc(line, isStop) // the colon ends the mark
	start := 0
	for i, r := range words {
		if isStop(r) {
			start = i + utf8.RuneLen(r)
		}
	}
	return strings.TrimSpace(line[start:]) + "\n"
}

// isStop reports whether r is a mark like a comma, a full stop or a colon.
func isStop(r rune) bool { return unicode.Is(unicode.Po, r) }

// exitedWithZero reports whether reason tells the exit code 0, which has
// no exec.ExitError and is worded by the core's runners.
func exitedWithZero(reason string) bool {
	return strings.Contains(reason, "0") && slices.ContainsFunc(exitTextLanguages(), func(lang string) bool {
		return strings.Contains(reason, i18n.In(lang, "退出码 0"))
	})
}

// recordCoreExit records an unexpected exit of the core: the reason with
// the exit code, and the core's last log lines (core.exitError puts them
// after "，最近日志：").
func (s *Service) recordCoreExit(cause error) {
	text := i18n.T("内核意外退出")
	if cause != nil {
		text = cause.Error()
	}
	msg, tail, ok := cutRecentLog(text)
	if !ok {
		msg, tail, _ = strings.Cut(text, "\n")
	}
	var code *int
	var ee *exec.ExitError
	if errors.As(cause, &ee) {
		c := ee.ExitCode()
		code = &c
	} else if m := exitStatusRe.FindStringSubmatch(text); m != nil {
		if c, err := strconv.Atoi(m[1]); err == nil {
			code = &c
		}
	} else if exitedWithZero(msg) {
		c := 0
		code = &c
	}
	s.elog.AddExit(msg, code, tail)
}

// errorRecorded is called after every new error record, possibly by code
// holding s.mu (an Error line logged under the lock): the automatic report
// reads the settings on its own goroutine.
func (s *Service) errorRecorded(model.ErrorRecord) {
	s.goBackground(s.kickAutoReport)
}
