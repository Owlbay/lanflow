package model

// Android per-app proxy modes (AndroidSettings.AppProxyMode).
const (
	AndroidAppProxyAll       = "all"
	AndroidAppProxyAllowlist = "allowlist"
	AndroidAppProxyBlocklist = "blocklist"
)

// Android battery management strategies (AndroidSettings.BatteryMode).
const (
	AndroidBatteryBalanced    = "balanced"
	AndroidBatteryPerformance = "performance"
	AndroidBatteryPowerSaver  = "powersaver"
)

// AndroidSettings holds Android-specific VPN routing, notification, and
// battery management preferences. Persisted locally in settings.json and
// excluded from multi-device config sync.
type AndroidSettings struct {
	AppProxyMode     string   `json:",omitempty"` // "all", "allowlist", "blocklist"
	AppProxyPackages []string `json:",omitempty"` // package names
	BypassSystemApps bool     `json:",omitempty"`
	NotifySpeed      bool     // live proxy/direct split speed in the VPN notification; no omitempty: it defaults to true, so false must be written
	BatteryMode      string   `json:",omitempty"` // "balanced", "performance", "powersaver"
	WakeLock         bool     `json:",omitempty"` // hold partial WakeLock while VPN runs
}

// Clone returns a copy of a whose package slice is independent.
func (a AndroidSettings) Clone() AndroidSettings {
	a.AppProxyPackages = append([]string(nil), a.AppProxyPackages...)
	return a
}

// InstalledApp describes an Android application available for per-app proxy
// routing selection.
type InstalledApp struct {
	Package string
	Label   string
	System  bool
}

// AndroidBatteryStatus describes the current device battery optimization and
// WakeLock state on Android. Supported is false on non-Android platforms.
type AndroidBatteryStatus struct {
	Supported             bool
	IgnoringOptimizations bool
	PowerSaveMode         bool
	WakeLockActive        bool
}
