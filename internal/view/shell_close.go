package view

import (
	"log"
	"os"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// Closing the window (specs/notifications §2.3): the first time the user says
// what it does, which is the setting 关闭窗口时 from then on.

// closeSaveWait is how long the window waits for the answer to be stored before
// it does as told: the service may be busy with something else.
const closeSaveWait = 3 * time.Second

// Closing is told that the user closes the window, and returns what that does:
// model.CloseHides, the app running on, model.CloseQuits, or "" when it is not to
// close now: the user is asked, or the answer is being stored. Once that is
// done again is called, on the UI thread, which closes the window anew.
func (s *Shell) Closing(again func()) string {
	did := s.closing(again)
	if did == "" {
		s.Redraw()
		s.ShowWindow() // it may be closed from the taskbar while minimized
	}
	return did
}

func (s *Shell) closing(again func()) (did string) {
	set, told := s.api.Settings(), s.toldHidden()
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closeAnswer != "": // whether it could be stored or not
		did, s.closeAnswer = s.closeAnswer, ""
	case s.closeStoring != "":
		s.closeThen = again
	case !set.CloseToTray:
		did = model.CloseQuits
	case set.CloseWindow != "" || told:
		did = model.CloseHides
	case s.closeAsk == nil:
		s.closeAsk = &closeReq{again: again}
	}
	s.closeQuits = did == model.CloseQuits
	return did
}

// closeReq is the question what closing the window does, until it is answered,
// closed, or AskQuit takes its place.
type closeReq struct{ again func() }

// closeDialog draws the question while there is one.
func (s *Shell) closeDialog(c *ui.Context) bool {
	s.mu.Lock()
	q := s.closeAsk
	s.mu.Unlock()
	if q == nil {
		return false
	}
	body := i18n.T("Lanflow 会留在通知区域，代理不中断。")
	if s.opts.Mac {
		body = i18n.T("Lanflow 会留在菜单栏，代理不中断。")
	}
	open, answer := true, ""
	if env.Alert(c.Key(q), &open, env.AlertOptions{Title: i18n.T("关闭窗口后继续运行？"), Body: body, OK: i18n.T("继续运行"),
		Cancel: i18n.T("退出 Lanflow"), OnCancel: func() { answer = model.CloseQuits }}) {
		answer = model.CloseHides
	}
	if open {
		return true
	}
	s.mu.Lock()
	mine := s.closeAsk == q // else AskQuit came first
	if mine {
		s.closeAsk = nil
		if answer != "" {
			s.closeStoring, s.closeThen = answer, q.again
		}
	}
	s.mu.Unlock()
	if mine && answer != "" {
		s.storeClose(answer)
	}
	return true
}

// toldHidden reports whether a version before the question has told the user that
// the app runs on: that one closed the window knowing it.
func (s *Shell) toldHidden() bool {
	if s.hiddenFlag == "" {
		return false
	}
	_, err := os.Stat(s.hiddenFlag)
	return err == nil
}

// storeClose stores what the user wants closing the window to do, and does it
// (closeThen), unless the user has chosen to quit meanwhile.
func (s *Shell) storeClose(answer string) {
	s.goDo(func() {
		stored := make(chan struct{})
		go func() {
			defer close(stored)
			was := s.api.Settings()
			set := was
			set.SetCloseWindow(answer)
			if err := s.api.UpdateSettings(was, set); err != nil {
				log.Printf("lanflow: what closing the window does: %v", err)
			}
		}()
		select {
		case <-stored:
		case <-time.After(closeSaveWait):
		}
		s.runThen(nil, func(error) {
			s.mu.Lock()
			then := s.closeThen
			s.closeStoring, s.closeThen = "", nil
			if then != nil {
				s.closeAnswer = answer
			}
			s.mu.Unlock()
			if then != nil {
				then()
			}
		})
	})
}
