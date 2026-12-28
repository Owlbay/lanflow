package autostart

import (
	"encoding/binary"
	"encoding/xml"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"lanflow/internal/platform/oemtext"
)

// Versions before could start Lanflow as administrator at login, with a
// Scheduled Task named Label in place of the Run entry. It is removed.

// taskStore is that task; tests use a fake.
type taskStore interface {
	// Query is the task's XML definition as schtasks wrote it (ok = there is
	// a task).
	Query() (def []byte, ok bool)
	Delete() error
}

// oemText converts what a Windows console program piped (a variable for
// tests).
var oemText = oemtext.ToUTF8

func decodeTaskXMLBytes(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return decodeUTF16(data[2:], binary.LittleEndian)
	}
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return decodeUTF16(data[2:], binary.BigEndian)
	}
	if len(data) >= 4 && len(data)%2 == 0 && data[1] == 0 && data[3] == 0 {
		return decodeUTF16(data, binary.LittleEndian)
	}
	return string(data)
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	n := len(b) / 2
	u := make([]uint16, n)
	for i := 0; i < n; i++ {
		u[i] = order.Uint16(b[i*2:])
	}
	return string(utf16.Decode(u))
}

// parseTaskCommand reads what a task's XML definition starts at login, ""
// for nothing; ok is false when it cannot be read.
func parseTaskCommand(data []byte) (string, bool) {
	s := decodeTaskXMLBytes(data)
	if !utf8.ValidString(s) { // piped, it is in the system's code page
		s = oemText([]byte(s))
	}
	// encoding/xml only accepts UTF-8 without a custom CharsetReader.
	s = strings.Replace(s, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)
	s = strings.Replace(s, `encoding="utf-16"`, `encoding="UTF-8"`, 1)
	s = strings.Replace(s, `encoding='UTF-16'`, `encoding='UTF-8'`, 1)
	s = strings.Replace(s, `encoding='utf-16'`, `encoding='UTF-8'`, 1)

	var doc struct {
		Triggers struct {
			LogonTrigger []struct {
				Enabled string `xml:"Enabled"`
			} `xml:"LogonTrigger"`
		} `xml:"Triggers"`
		Settings struct {
			Enabled string `xml:"Enabled"`
		} `xml:"Settings"`
		Actions struct {
			Exec []struct {
				Command string `xml:"Command"`
			} `xml:"Exec"`
		} `xml:"Actions"`
	}
	if err := xml.Unmarshal([]byte(s), &doc); err != nil {
		return "", false
	}
	off := func(v string) bool { return strings.EqualFold(strings.TrimSpace(v), "false") }
	if off(doc.Settings.Enabled) || len(doc.Triggers.LogonTrigger) == 0 || off(doc.Triggers.LogonTrigger[0].Enabled) || len(doc.Actions.Exec) == 0 {
		return "", true
	}
	return strings.Trim(strings.TrimSpace(doc.Actions.Exec[0].Command), `"`), true
}

// taskMayStart reports whether the task of def starts exe. One that cannot be
// read is taken to: a second entry beside it would start Lanflow twice.
func taskMayStart(def []byte, exe string) bool {
	have, ok := parseTaskCommand(def)
	return !ok || strings.EqualFold(have, exe)
}

// applyWindowsAutostart makes the Run entry say cmd (on) or removes it, and
// removes the task of before. Only an elevated process may remove that one:
// while it stays and starts exe, no Run entry is added beside it, so that the
// next login is the task's, whose Lanflow removes it.
func applyWindowsAutostart(run runStore, task taskStore, exe, cmd string, on bool) (bool, error) {
	removed := false
	var taskErr error
	if def, ok := task.Query(); ok {
		if err := task.Delete(); err == nil {
			removed = true
		} else if on && taskMayStart(def, exe) {
			return false, err
		} else {
			taskErr = err
		}
	}
	changed, runErr := applyRun(run, cmd, on)
	return changed || removed, errors.Join(runErr, taskErr)
}
