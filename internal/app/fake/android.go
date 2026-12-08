package fake

import (
	"lanflow/internal/app"
	"lanflow/internal/model"
)

var fakeAndroidApps = []model.InstalledApp{
	{Package: "com.android.chrome", Label: "Chrome", System: false},
	{Package: "org.telegram.messenger", Label: "Telegram", System: false},
	{Package: "com.google.android.youtube", Label: "YouTube", System: false},
	{Package: "com.tencent.mm", Label: "WeChat", System: false},
	{Package: "com.eg.android.AlipayGphone", Label: "Alipay", System: false},
	{Package: "com.twitter.android", Label: "X", System: false},
	{Package: "com.android.settings", Label: "Settings", System: true},
	{Package: "com.google.android.webview", Label: "Android System WebView", System: true},
}

// InstalledApps implements app.API for fake backends.
func (f *Fake) InstalledApps() ([]model.InstalledApp, error) {
	f.wait()
	out := make([]model.InstalledApp, len(fakeAndroidApps))
	copy(out, fakeAndroidApps)
	return out, nil
}

// AndroidBatteryStatus implements app.API for fake backends.
func (f *Fake) AndroidBatteryStatus() model.AndroidBatteryStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.battery.Supported {
		st := f.battery
		st.WakeLockActive = f.set.Android.WakeLock && f.st.Core == model.CoreRunning
		return st
	}
	return model.AndroidBatteryStatus{
		Supported:             true,
		IgnoringOptimizations: false,
		PowerSaveMode:         false,
		WakeLockActive:        f.set.Android.WakeLock && f.st.Core == model.CoreRunning,
	}
}

// RequestBatteryUnrestricted implements app.API for fake backends.
func (f *Fake) RequestBatteryUnrestricted() error {
	f.wait()
	f.mu.Lock()
	f.battery.Supported = true
	f.battery.IgnoringOptimizations = true
	f.mu.Unlock()
	f.emit(app.TopicStatus)
	return nil
}
