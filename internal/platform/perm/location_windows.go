package perm

import (
	"context"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/winrt"
)

// locationBuild is Windows 11 24H2, from which on Windows counts what an app
// learns of the Wi-Fi networks as the user's location
// (learn.microsoft.com, "Changes to API behavior for Wi-Fi access and
// location").
const locationBuild = 26100

func addLocation(m Items) {
	if windows.RtlGetVersion().BuildNumber >= locationBuild {
		m[Location] = location{}
	}
}

var (
	iidAppCapabilityStatics = windows.GUID{Data1: 0x7c353e2a, Data2: 0x46ee, Data3: 0x44e5, Data4: [8]byte{0xaf, 0x3d, 0x6a, 0xd3, 0xfc, 0x49, 0xbd, 0x22}}
	iidWiFiAdapterStatics   = windows.GUID{Data1: 0xda25fddd, Data2: 0xd24c, Data3: 0x43e3, Data4: [8]byte{0xaa, 0xbd, 0xc4, 0x65, 0x9f, 0x73, 0x0f, 0x99}}
)

// Methods by their place in the interface (IInspectable takes the first six).
const (
	capabilityCreate      = 8 // IAppCapabilityStatics
	capabilityCheckAccess = 9 // IAppCapability
	wifiRequestAccess     = 9 // IWiFiAdapterStatics
)

// Values of AppCapabilityAccessStatus.
const (
	accessDeniedBySystem = 0
	accessNotDeclared    = 1
	accessDeniedByUser   = 2
	accessPromptRequired = 3
	accessAllowed        = 4
)

func accessState(status int32) State {
	switch status {
	case accessDeniedBySystem, accessDeniedByUser:
		return Blocked // Windows prompts once for an app
	case accessPromptRequired:
		return NotAsked
	case accessAllowed:
		return Allowed
	case accessNotDeclared:
		return NotNeeded // it does not go by the capability for this app
	}
	return Unknown
}

// location is the capability wiFiControl, which is part of 位置 in the
// settings of Windows.
type location struct{}

func (location) Query(context.Context) State {
	var status int32
	err := winrt.Run(func() error {
		stat, err := winrt.Factory("Windows.Security.Authorization.AppCapabilityAccess.AppCapability", &iidAppCapabilityStatics)
		if err != nil {
			return err
		}
		defer stat.Release()
		c, err := stat.WithString(capabilityCreate, "wiFiControl")
		if err != nil {
			return err
		}
		defer c.Release()
		return c.Call(capabilityCheckAccess, uintptr(unsafe.Pointer(&status)))
	})
	if err != nil {
		// Windows does not tell for this app. The name is read through an
		// interface that is not among those Microsoft lists as needing consent.
		return NotNeeded
	}
	return accessState(status)
}

// Request has Windows prompt, which it does once for an app: the call to
// WiFiAdapter.RequestAccessAsync is there for that. Its result says "denied by
// the system" of a refusal, too, so how it stands is looked up after it.
func (l location) Request(ctx context.Context) (State, error) {
	err := winrt.Run(func() error {
		stat, err := winrt.Factory("Windows.Devices.WiFi.WiFiAdapter", &iidWiFiAdapterStatics)
		if err != nil {
			return err
		}
		defer stat.Release()
		op, err := stat.Object(wifiRequestAccess)
		if err != nil {
			return err
		}
		defer op.Release()
		_, err = winrt.Wait(ctx, op, 2*time.Minute)
		return err
	})
	if err != nil {
		return Unknown, err
	}
	return l.Query(ctx), nil
}

func (location) OpenSettings(context.Context) error {
	return openSettings("ms-settings:privacy-location")
}

// openSettings opens a page of the settings of Windows.
func openSettings(page string) error {
	uri, err := windows.UTF16PtrFromString(page)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, uri, nil, nil, windows.SW_SHOWNORMAL)
}
