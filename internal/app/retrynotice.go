package app

import (
	"errors"
	"fmt"
	"time"

	"lanflow/internal/i18n"
)

// 重试 of the notices whose failure is the service's own work, which no other
// API method does again (specs/notifications/spec.md §2). Those with a method
// of their own, as TUN or a backup, the window retries through that.

// RetryNotice implements API.RetryNotice.
func (s *Service) RetryNotice(ev EventID, subject string) (err error) {
	defer func() { s.logOp("retry "+string(ev), err) }()
	var retry func(Notice) error
	switch ev {
	case EvDNSNotSet, EvDNSNotRestored:
		retry = func(Notice) error { return s.retryLayers(func() error { s.syncDNS(); return nil }) }
	case EvApplyLayer:
		retry = func(n Notice) error {
			return s.retryLayers(func() error {
				if !s.running() {
					return errCoreNotRunning
				}
				s.reapplyLayers(n.Title)
				return nil
			})
		}
	case EvSyncDataFailed:
		retry = func(Notice) error { return s.retryDataSync() }
	default:
		return fmt.Errorf("the notice %q cannot be retried", ev)
	}
	before, ok := s.standing(ev)
	if !ok || before.Subject != subject {
		return nil // over by now
	}
	err = retry(before)
	after, ok := s.standing(ev)
	switch {
	case !ok:
		return err
	case err == nil && after.Raw != "":
		err = errors.New(after.Raw)
	case err == nil:
		err = errors.New(after.Title)
	}
	if after.Count != before.Count {
		return asToldBy(after, err) // raised again
	}
	return err
}

// retryLayers does again what start, stop and reload do under opMu.
func (s *Service) retryLayers(do func() error) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	defer s.byUser()() // told again when it fails again
	if s.rootCtx.Err() != nil {
		return nil // shutting down
	}
	return do()
}

// retryDataSync plans and applies the sync folder's data bundle now, without
// waiting for the folder to settle or for the next look.
func (s *Service) retryDataSync() error {
	set := s.syncSettings()
	dir := s.syncDir(set)
	if dir == "" {
		return errors.New(i18n.T("配置同步未开启。"))
	}
	if err := s.configLocked(); err != nil {
		return err
	}
	if set.Manual {
		if s.dbs.unloaded.Load() { // it is here already
			if err := s.catchUp(); err != nil {
				return err
			}
			s.settleDataFailed()
			return nil
		}
		return errors.New(i18n.T("自动同步已关闭，请在「设置 › 同步 › 配置同步」中手动同步。"))
	}
	look := lookData(dir)
	s.cs.mu.Lock()
	d := &s.cs.data
	if syncPathKey(d.dir) != syncPathKey(dir) {
		*d = dataLoop{dir: dir}
	}
	d.look, d.changedAt, d.planned = look, time.Time{}, false
	d.appliedFP, d.notedErrs = "", "" // the same failure is told again
	s.cs.mu.Unlock()
	behind := s.dataSyncStepFor(true, false)
	if s.syncDeniedAt(dir) {
		return behind // the error below is of an earlier try
	}
	s.cs.mu.Lock()
	defer s.cs.mu.Unlock()
	if e := s.cs.data.st.Error; e != "" {
		return errors.New(e)
	}
	return behind
}
