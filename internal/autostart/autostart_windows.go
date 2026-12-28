package autostart

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// The Run value of the user; Task Manager's Startup page turns it off in
// StartupApproved without removing it.
const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

func command(exe string) string { return `"` + exe + `" ` + strings.Join(Args, " ") }

// registryRun is runStore over HKCU.
type registryRun struct{ k registry.Key }

func (r registryRun) Get() (string, bool) {
	v, _, err := r.k.GetStringValue(Label)
	return v, err == nil
}

func (r registryRun) Set(cmd string) error { return r.k.SetStringValue(Label, cmd) }
func (r registryRun) Delete() error        { return r.k.DeleteValue(Label) }

func (r registryRun) ClearApproval() bool {
	a, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer a.Close()
	return a.DeleteValue(Label) == nil
}

func apply(exe string, on bool) (bool, error) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	return applyWindowsAutostart(registryRun{k}, schtasksStore{}, exe, command(exe), on)
}

func enabled(exe string) bool {
	if def, ok := (schtasksStore{}).Query(); ok && taskMayStart(def, exe) {
		return true
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	have, _, err := k.GetStringValue(Label)
	return err == nil && strings.EqualFold(have, command(exe)) && !turnedOff()
}

func state() (present, off bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false, false
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(Label); err != nil {
		return false, false
	}
	return true, turnedOff()
}

// turnedOff reports whether the user switched the Run entry off.
func turnedOff() bool {
	a, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer a.Close()
	record, _, err := a.GetBinaryValue(Label)
	return err == nil && approvalOff(record)
}
