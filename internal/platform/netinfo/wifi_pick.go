package netinfo

//lint:file-ignore U1000 some of this file is used on other platforms only.

import (
	"errors"
	"fmt"
	"strings"
)

// What of a Wi-Fi name does not take the calls of a system.

// wlanProfile is one of the networks Windows knows (ConnectionProfile).
type wlanProfile interface {
	ours() (bool, error)      // it is of the adapter that is asked for
	connected() (bool, error) // its connectivity level is not None
	wlan() (bool, error)
	ssid() (string, error)
}

// pickSSID is the network among n profiles that the adapter is connected to,
// "" when that is no Wi-Fi. Windows lists the networks it remembers with those
// it is connected to, for the same adapter and in no order to rely on; only
// the connectivity level tells them apart. It is also None for a moment upon
// joining one, so with none connected the answer is ErrNotYet.
func pickSSID(n int, at func(i int) (p wlanProfile, release func(), err error)) (string, error) {
	var unread error
	wired, idle := false, false
	for i := range n {
		p, release, err := at(i)
		if err != nil {
			unread = err
			continue
		}
		ssid, use, err := profileSSID(p)
		release()
		switch use {
		case inUse:
			if err != nil {
				return "", fmt.Errorf("%w: %w", errWiFiName, err)
			}
			if ssid != "" {
				return ssid, nil
			}
			idle = true
		case inUseWired:
			wired = true
		case notInUse:
			idle = true
		case notOurs:
			if err != nil { // one it remembers may lack what is asked
				unread = err
			}
		}
	}
	switch {
	case wired:
		return "", nil
	case unread != nil && !idle:
		return "", fmt.Errorf("%w: %w", errWiFiName, unread)
	}
	return "", ErrNotYet
}

type profileUse int

const (
	notOurs    profileUse = iota // or it cannot be told
	notInUse                     // remembered, or being joined
	inUse                        // connected to this Wi-Fi network
	inUseWired                   // connected to something else
)

func profileSSID(p wlanProfile) (ssid string, use profileUse, err error) {
	if ours, err := p.ours(); err != nil || !ours {
		return "", notOurs, err
	}
	if on, err := p.connected(); err != nil {
		return "", notOurs, err
	} else if !on {
		return "", notInUse, nil
	}
	if wlan, err := p.wlan(); err != nil {
		return "", inUse, err
	} else if !wlan {
		return "", inUseWired, nil
	}
	ssid, err = p.ssid()
	return strings.TrimSpace(ssid), inUse, err
}

// windowsSSID is the name from the first of the two that tells on a Windows of
// that build: api is wlanapi.dll, which looks at the adapter itself but has
// Windows ask the user from consentBuild on, and runtime the Windows Runtime.
func windowsSSID(build uint32, api func() (ssid string, ok bool), runtime func() (string, error)) (string, error) {
	if build < consentBuild {
		if ssid, ok := api(); ok {
			if ssid == "" { // the adapter has a gateway, and is joining a network or leaving it
				return "", ErrNotYet
			}
			return ssid, nil
		}
	}
	return runtime()
}

// consentBuild is Windows 11 24H2, from which on wlanapi.dll gives the
// connected network only with the user's consent to their location, and has
// Windows ask for that at the first call.
const consentBuild = 26100

// phoneOffWiFi is what it means that iOS tells no name while the interfaces up,
// by name, have an address: en0 is its Wi-Fi.
func phoneOffWiFi(up []string) error {
	other := false
	for _, name := range up {
		if name == "en0" {
			return ErrNotYet
		}
		other = other || strings.HasPrefix(name, "pdp_ip") || strings.HasPrefix(name, "en")
	}
	if !other {
		return ErrNoNetwork
	}
	return nil // the mobile network, or a cable
}

// NotNow reports whether err of WiFiName says nothing of the network: there is
// none at the moment, or it cannot be told yet. The machine may be back on the
// one it was on.
func NotNow(err error) bool { return errors.Is(err, ErrNoNetwork) || errors.Is(err, ErrNotYet) }
