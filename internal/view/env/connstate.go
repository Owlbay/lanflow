package env

import (
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// ConnState is what Lanflow says of the connection as a whole
// (specs/ui-redesign §8.1): the sidebar's last line, 概览's big switch and
// the tray say the same, whatever the core and the switches beside it are.
type ConnState uint8

const (
	ConnOff      ConnState = iota // the core is stopped
	ConnStarting                  // it is starting
	ConnOn                        // apps' traffic goes through it
	ConnIdle                      // on a computer: it runs, and no traffic is sent to it
	ConnError                     // it did not start, quit by itself, or is missing
)

// ConnStateOf returns the state st describes. On iOS and Android (mobile)
// the core runs in the system VPN: running, it has the traffic, and what a
// synced configuration says of the system proxy or TUN means nothing.
func ConnStateOf(st model.Status, mobile bool) ConnState {
	switch st.Core {
	case model.CoreRunning:
		if mobile || st.SystemProxy || st.TUN {
			return ConnOn
		}
		return ConnIdle
	case model.CoreStarting:
		return ConnStarting
	case model.CoreError, model.CoreMissing:
		return ConnError
	}
	return ConnOff
}

// Kind is the state's color, as ToneOf takes it.
func (s ConnState) Kind() string {
	switch s {
	case ConnStarting:
		return "nav" // not the accent: a green one would look like 已连接
	case ConnOn:
		return "green"
	case ConnIdle:
		return "orange"
	case ConnError:
		return "red"
	}
	return "gray"
}

// Label names the state in a few words. What went wrong is ConnReason.
func (s ConnState) Label() string {
	switch s {
	case ConnStarting:
		return i18n.T("正在连接…")
	case ConnOn:
		return i18n.T("已连接")
	case ConnIdle:
		return i18n.T("没有应用走代理")
	case ConnError:
		return i18n.T("连接失败")
	}
	return i18n.T("未连接")
}

// ConnReason is why st is ConnError, on one line; "" in any other state.
func ConnReason(st model.Status) string {
	if ConnStateOf(st, false) != ConnError {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(st.CoreError), "\n")
	switch {
	case first != "":
		return strings.TrimSpace(first)
	case st.Core == model.CoreMissing:
		return i18n.T("未找到内核")
	}
	return i18n.T("内核异常")
}

// CanCancelStart reports whether API.CancelStart ends the start st shows,
// and 「再点一次可取消」 is true. Switching the core's version (UseCore)
// restarts the core with nothing to cancel, and dl, API.CoreDownload, is
// active all that time. It is so too while a version only downloads: a core
// started meanwhile could be cancelled, which is not offered then.
func CanCancelStart(st model.Status, dl model.CoreDownload) bool {
	return st.Core == model.CoreStarting && !dl.Active
}
