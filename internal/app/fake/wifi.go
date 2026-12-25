package fake

import (
	"errors"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/platform/perm"
)

// SetWiFi has the fake on the Wi-Fi network ssid, "" for none. needsVPN is
// iOS before the first connection.
func (f *Fake) SetWiFi(ssid string, needsVPN bool) {
	f.mu.Lock()
	f.wifi, f.wifiNeedsVPN = ssid, needsVPN
	f.mu.Unlock()
	f.emit(app.TopicNet)
}

// FailWiFi has the name of the network not be readable, permission or not.
func (f *Fake) FailWiFi(on bool) {
	f.mu.Lock()
	f.wifiFails = on
	f.mu.Unlock()
}

// CurrentWiFi implements app.API. It lacks the location permission only when
// SetPermission says so.
func (f *Fake) CurrentWiFi() (string, error) {
	f.wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.wifiLocked()
}

func (f *Fake) wifiLocked() (string, error) {
	if p, ok := f.perms[perm.Location]; ok && !p.State.Given() {
		return "", &app.AuthError{Permission: perm.Location, State: p.State}
	}
	if f.wifiNeedsVPN {
		return "", errors.New(i18n.T("先连接一次，才能读取 Wi-Fi 名称"))
	}
	if f.wifiFails {
		return "", errors.New(i18n.T("读不到 Wi-Fi 名称"))
	}
	return f.wifi, nil
}
