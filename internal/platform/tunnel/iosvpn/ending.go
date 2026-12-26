package iosvpn

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
)

// How the VPN ended. iOS tells the extension why it stops it, and suspends the
// app meanwhile, so the extension notifies the user itself, and keeps the
// reason for the app (mobile/ios/PacketTunnel/VPNEnding.swift):
//
//	<group>/vpn-notices.json  by the app: what to say for which reason, in the
//	                          app's language; no entry: nothing
//	<group>/vpn-end.json      by the extension: the run that is up, then why
//	                          it ended; while none is, that the extension's
//	                          notification of an end still stands ("left")
//	<group>/vpn-end.seen      by the app: the last run whose end it knows
//
// None of them has anything of the config, or a text of an error, in it.

// NoticeKey is the identifier of the extension's notification: the key of the
// app's notices of the connection (app.EvVPNDown, EvVPNTaken), so that one
// takes the place of the other, and a click leads where theirs does.
const NoticeKey = "conn"

// endKind is what a stop of the VPN is to the user.
type endKind uint8

const (
	endRecorded endKind = iota // only kept in 消息
	endQuiet                   // their own doing, or it may be: nothing is said
	endTaken                   // another VPN app has the VPN
	endFailed                  // it stopped unexpectedly
)

// stopReasons are iOS's NEProviderStopReason (specs/notifications §7). One
// that is not here, of a later iOS, is endRecorded.
var stopReasons = map[int]struct {
	name string
	kind endKind
}{
	0:  {"none", endRecorded},
	1:  {"userInitiated", endQuiet},
	2:  {"providerFailed", endFailed},
	3:  {"noNetworkAvailable", endFailed},
	4:  {"unrecoverableNetworkChange", endFailed},
	5:  {"providerDisabled", endQuiet}, // 5, 9 and 10 may be the user in the system settings
	6:  {"authenticationCanceled", endRecorded},
	7:  {"configurationFailed", endFailed},
	8:  {"idleTimeout", endRecorded},
	9:  {"configurationDisabled", endQuiet},
	10: {"configurationRemoved", endQuiet},
	11: {"superceded", endTaken}, // as iOS spells it
	12: {"userLogout", endRecorded},
	13: {"userSwitch", endRecorded},
	14: {"connectionFailed", endFailed},
	15: {"sleep", endQuiet},
	16: {"appUpdate", endQuiet},
	17: {"internalError", endFailed},
}

// endNotice is a notification for the extension to show.
type endNotice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// endNotices are what the extension says, by the reason; the app says the same
// (app.EvVPNTaken, EvVPNDown).
func endNotices() map[string]endNotice {
	m := map[string]endNotice{}
	for reason, r := range stopReasons {
		switch r.kind {
		case endTaken:
			m[strconv.Itoa(reason)] = endNotice{NoticeKey, i18n.T("VPN 已断开"), i18n.T("被其他 VPN 应用接管。")}
		case endFailed:
			m[strconv.Itoa(reason)] = endNotice{NoticeKey, i18n.T("VPN 已断开"), i18n.T("意外停止，网络恢复直连。")}
		}
	}
	return m
}

// endNoticesOff is that the user wants none of them (VPN.SetEndNotices).
var endNoticesOff atomic.Bool

// handNotices gives the extension what to say, in the language of now: nothing
// with endNoticesOff.
func handNotices(p Paths) error {
	say := map[string]endNotice{}
	if !endNoticesOff.Load() {
		say = endNotices()
	}
	data, err := json.Marshal(say)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(p.Notices); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return writeFile(p.Notices, data)
}

// vpnEnd is vpn-end.json: a run of the VPN that came up.
type vpnEnd struct {
	Run    string `json:"run"`
	Since  int64  `json:"since"`  // when it came up, in Unix seconds
	Reason *int   `json:"reason"` // nil while it is up, or when it was not told that it ends
	Told   bool   `json:"told"`   // the extension has notified the user
}

// takeEnd returns how the last run of the VPN ended, once; ok is false when
// that is known already, or not at all. It is for when the VPN is down.
func takeEnd(p Paths) (e vpnEnd, ok bool) {
	data, err := os.ReadFile(p.End)
	if err != nil || json.Unmarshal(data, &e) != nil || e.Run == "" {
		return vpnEnd{}, false
	}
	if seen, err := os.ReadFile(p.EndSeen); err == nil && string(seen) == e.Run {
		return vpnEnd{}, false
	}
	return e, writeFile(p.EndSeen, []byte(e.Run)) == nil // else it would be told every time
}

// exitOf is what Runner.Exited tells of a VPN that went down and ended as e
// says; without ok, or a reason in e, only that it did. said is iOS's own text
// for it, log the end of the core's.
func exitOf(e vpnEnd, ok bool, said, log string) (err error) {
	if !ok || e.Reason == nil {
		return wentDown(said, log)
	}
	r, known := stopReasons[*e.Reason]
	if !known {
		r.name = strconv.Itoa(*e.Reason)
	}
	switch r.kind {
	case endQuiet:
		return fmt.Errorf("%w (%s)", core.ErrUserStop, r.name)
	case endRecorded:
		return fmt.Errorf("%w (%s)", core.ErrVPNEnded, r.name)
	case endTaken:
		err = fmt.Errorf("%w (%s)", core.ErrVPNTaken, r.name)
	default:
		if said == "" {
			said = r.name
		}
		err = wentDown(said, log)
	}
	if e.Told {
		err = &core.ToldError{Err: err}
	}
	return err
}

func wentDown(said, log string) error {
	switch {
	case said != "" && log != "":
		return errors.New(i18n.Tf("系统 VPN 已断开（%s），最近日志：\n%s", said, log))
	case said != "":
		return errors.New(i18n.Tf("系统 VPN 已断开（%s）", said))
	case log != "":
		return errors.New(i18n.Tf("系统 VPN 已断开，最近日志：\n%s", log))
	}
	return i18n.Error("系统 VPN 已断开")
}

// lastEnd is how a VPN ended that the app, which has just opened, finds down:
// nil when there is nothing to tell. One that was not told that it ends was
// killed, by iOS or its own fault, unless the device, up since boot, went down
// with it.
func lastEnd(p Paths, boot time.Time, log func() string) error {
	e, ok := takeEnd(p)
	switch {
	case !ok:
		return nil
	case e.Reason != nil:
		return exitOf(e, true, "", log())
	case time.Unix(e.Since, 0).Before(boot):
		return nil
	}
	return core.ErrVPNKilled
}
