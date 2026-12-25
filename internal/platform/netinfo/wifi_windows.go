//go:build windows

package netinfo

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/platform/winrt"
)

func wifiNeedsVPN(context.Context) bool { return false }

// wifiName asks wlanapi.dll or the Windows Runtime, which has an interface for
// the name alone (windowsSSID).
func wifiName(context.Context) (string, error) {
	a, err := primaryAdapter()
	switch {
	case err != nil:
		return "", err
	case a == nil:
		return "", ErrNoNetwork
	case a.wifi:
		return windowsSSID(windows.RtlGetVersion().BuildNumber,
			func() (string, bool) { return wlanSSID(a.guid) },
			func() (string, error) { return connectedSSID(a.guid) })
	case a.tunnel:
		return "", ErrNotYet
	}
	return "", nil
}

var (
	iidNetworkInformationStatics = windows.GUID{Data1: 0x5074f851, Data2: 0x950d, Data3: 0x4165, Data4: [8]byte{0x9c, 0x15, 0x36, 0x56, 0x19, 0x48, 0x1e, 0xea}}
	iidConnectionProfile2        = windows.GUID{Data1: 0xe2045145, Data2: 0x4c9f, Data3: 0x400c, Data4: [8]byte{0x91, 0x50, 0x7e, 0xc7, 0xd6, 0xe2, 0x88, 0x8a}}
)

// Methods of the interfaces, by their place in windows.networking.connectivity.h
// (IInspectable takes the first six).
const (
	statGetConnectionProfiles = 6 // INetworkInformationStatics

	vectorGetAt = 6 // IVectorView<ConnectionProfile>
	vectorSize  = 7

	profileConnectivityLevel = 7 // IConnectionProfile
	profileNetworkAdapter    = 11
	profile2IsWlan           = 7 // IConnectionProfile2
	profile2WlanDetails      = 9
	adapterNetworkID         = 10 // INetworkAdapter
	wlanConnectedSSID        = 6  // IWlanConnectionProfileDetails

	connectivityNone = 0 // NetworkConnectivityLevel
)

// connectedSSID is WlanConnectionProfileDetails.GetConnectedSsid of the
// network the adapter guid is connected to (pickSSID).
func connectedSSID(guid string) (string, error) {
	want, err := windows.GUIDFromString(guid)
	if err != nil {
		return "", err
	}
	ssid := ""
	err = winrt.Run(func() error {
		stat, err := winrt.Factory("Windows.Networking.Connectivity.NetworkInformation", &iidNetworkInformationStatics)
		if err != nil {
			return err
		}
		defer stat.Release()
		profiles, err := stat.Object(statGetConnectionProfiles)
		if err != nil {
			return err
		}
		defer profiles.Release()
		var n uint32
		if err := profiles.Call(vectorSize, uintptr(unsafe.Pointer(&n))); err != nil {
			return err
		}
		ssid, err = pickSSID(int(n), func(i int) (wlanProfile, func(), error) {
			p, err := profiles.Object(vectorGetAt, uintptr(i))
			if err != nil {
				return nil, nil, err
			}
			return connectionProfile{p, want}, p.Release, nil
		})
		return err
	})
	return ssid, err
}

// connectionProfile is a ConnectionProfile, for the adapter want.
type connectionProfile struct {
	p    *winrt.Object
	want windows.GUID
}

func (c connectionProfile) ours() (bool, error) {
	adapter, err := c.p.Object(profileNetworkAdapter)
	if err != nil {
		return false, err
	}
	defer adapter.Release()
	var id windows.GUID
	err = adapter.Call(adapterNetworkID, uintptr(unsafe.Pointer(&id)))
	return id == c.want, err
}

func (c connectionProfile) connected() (bool, error) {
	var level int32
	err := c.p.Call(profileConnectivityLevel, uintptr(unsafe.Pointer(&level)))
	return level != connectivityNone, err
}

func (c connectionProfile) wlan() (bool, error) {
	p2, err := c.p.Query(&iidConnectionProfile2)
	if err != nil {
		return false, err
	}
	defer p2.Release()
	var wlan bool
	err = p2.Call(profile2IsWlan, uintptr(unsafe.Pointer(&wlan)))
	return wlan, err
}

func (c connectionProfile) ssid() (string, error) {
	p2, err := c.p.Query(&iidConnectionProfile2)
	if err != nil {
		return "", err
	}
	defer p2.Release()
	details, err := p2.Object(profile2WlanDetails)
	if err != nil {
		return "", err
	}
	defer details.Release()
	return details.String(wlanConnectedSSID)
}

var (
	modWlanAPI             = windows.NewLazySystemDLL("wlanapi.dll")
	procWlanOpenHandle     = modWlanAPI.NewProc("WlanOpenHandle")
	procWlanCloseHandle    = modWlanAPI.NewProc("WlanCloseHandle")
	procWlanFreeMemory     = modWlanAPI.NewProc("WlanFreeMemory")
	procWlanEnumInterfaces = modWlanAPI.NewProc("WlanEnumInterfaces")
	procWlanQueryInterface = modWlanAPI.NewProc("WlanQueryInterface")
)

type wlanInterfaceInfo struct {
	InterfaceGuid windows.GUID
	Description   [256]uint16
	State         uint32
}

type wlanInterfaceInfoList struct {
	NumberOfItems uint32
	Index         uint32
	InterfaceInfo [1]wlanInterfaceInfo
}

type wlanConnectionAttributes struct {
	State          uint32
	ConnectionMode uint32
	ProfileName    [256]uint16
	SSIDLength     uint32
	SSID           [32]byte
}

// wlanSSID queries the connected Wi-Fi SSID natively through wlanapi.dll
// without flashing a console or parsing localized netsh output.
func wlanSSID(guidStr string) (string, bool) {
	if procWlanOpenHandle.Find() != nil || procWlanEnumInterfaces.Find() != nil ||
		procWlanQueryInterface.Find() != nil || procWlanFreeMemory.Find() != nil ||
		procWlanCloseHandle.Find() != nil {
		return "", false
	}
	var negVer uint32
	var handle windows.Handle
	r, _, _ := procWlanOpenHandle.Call(2, 0, uintptr(unsafe.Pointer(&negVer)), uintptr(unsafe.Pointer(&handle)))
	if r != 0 {
		return "", false
	}
	defer procWlanCloseHandle.Call(uintptr(handle), 0)

	var list *wlanInterfaceInfoList
	r, _, _ = procWlanEnumInterfaces.Call(uintptr(handle), 0, uintptr(unsafe.Pointer(&list)))
	if r != 0 || list == nil {
		return "", false
	}
	defer procWlanFreeMemory.Call(uintptr(unsafe.Pointer(list)))

	items := unsafe.Slice(&list.InterfaceInfo[0], int(list.NumberOfItems))
	wantGUID, err := windows.GUIDFromString(guidStr)
	hasWantGUID := err == nil && guidStr != ""

	const (
		wlanStateConnected              = 1
		wlanIntfOpcodeCurrentConnection = 7
	)
	var picked *windows.GUID
	for i := range items {
		it := &items[i]
		if hasWantGUID && it.InterfaceGuid == wantGUID {
			if it.State != wlanStateConnected {
				return "", true
			}
			picked = &it.InterfaceGuid
			break
		}
		if picked == nil && it.State == wlanStateConnected {
			picked = &it.InterfaceGuid
		}
	}
	if picked == nil {
		return "", true
	}

	var dataSize uint32
	var attr *wlanConnectionAttributes
	r, _, _ = procWlanQueryInterface.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(picked)),
		wlanIntfOpcodeCurrentConnection,
		0,
		uintptr(unsafe.Pointer(&dataSize)),
		uintptr(unsafe.Pointer(&attr)),
		0,
	)
	if r != 0 || attr == nil {
		return "", false
	}
	defer procWlanFreeMemory.Call(uintptr(unsafe.Pointer(attr)))
	if attr.SSIDLength == 0 || attr.SSIDLength > uint32(len(attr.SSID)) {
		return "", true
	}
	return string(attr.SSID[:attr.SSIDLength]), true
}
