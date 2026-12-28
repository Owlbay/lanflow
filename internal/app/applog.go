package app

import (
	"errors"
	"fmt"
	"io"
	"strconv"

	"lanflow/internal/applog"
	"lanflow/internal/model"
)

// Lanflow's own run log (internal/applog): every notice the UI shows and
// the outcome of every action that changes the core, the system proxy,
// TUN, the system DNS or the subscriptions, so a problem can be traced
// after the toast is gone. Lines are written in English; error texts are
// kept as the user saw them.

// AppLogs implements API.AppLogs.
func (s *Service) AppLogs() []model.LogEntry { return s.alog.Entries() }

// ClearAppLogs implements API.ClearAppLogs (the file is kept).
func (s *Service) ClearAppLogs() {
	s.alog.Clear()
	s.em.emit(TopicLogs)
}

// AppLogWriter is where main sends the standard log package's output.
func (s *Service) AppLogWriter() io.Writer { return s.alog.Writer() }

// logOp records the outcome of an action.
func (s *Service) logOp(what string, err error) {
	if errors.Is(err, ErrAuthCanceled) {
		s.alog.Infof("%s: canceled by the user", what)
		return
	}
	if errors.Is(err, ErrAuthNeeded) || errors.Is(err, ErrNewKey) {
		s.alog.Infof("%s: waits for the user: %v", what, err)
		return
	}
	if raw := originalText(err); raw != "" {
		s.alog.Errorf("%s: failed: %v (%s)", what, err, raw)
		return
	}
	if err != nil {
		s.alog.Errorf("%s: failed: %v", what, err)
		return
	}
	s.alog.Infof("%s: ok", what)
}

// logNotice records a notice: what the user reads, then the original text.
// Errors go to errors.jsonl too (docs/feedback-api.md); repeat says that
// what n tells was reported there before, which is not done again.
func (s *Service) logNotice(n Notice, repeat bool) {
	msg := n.Title
	if n.Detail != "" {
		msg += " — " + n.Detail
	}
	if n.Raw != "" && n.Raw != n.Detail {
		msg += " (" + n.Raw + ")"
	}
	if n.Count > 1 {
		msg += fmt.Sprintf(" ×%d", n.Count)
	}
	failed := n.Level == NoticeFailed || n.Level == NoticeRecord && n.Raw != ""
	switch n.Event {
	case EvSubInvalid, EvDNSNotSet, EvApplyPartial: // of the others for attention, Raw is no error
		failed = true
	}
	switch {
	case n.Event == EvConnDown || n.Event == EvConnStuck || n.Event == EvVPNDown || n.Event == EvHelperSilent:
		// recorded in errors.jsonl by handleCrash, with the exit code
		s.alog.Unrecorded(applog.Error, "notice [%s] %s", n.Event, msg)
	case failed && !repeat:
		s.alog.Errorf("notice [%s] %s", n.Event, msg)
	case failed, n.Level == NoticeAttention, n.Level == NoticeDecide:
		s.alog.Warnf("notice [%s] %s", n.Event, msg)
	default:
		s.alog.Infof("notice [%s] %s", n.Event, msg)
	}
}

// subLabel names a subscription for the log.
func (s *Service) subLabel(id string) string {
	if sub, ok := s.d.store.Get(id); ok {
		return strconv.Quote(sub.Name) + " (" + id + ")"
	}
	return id
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
