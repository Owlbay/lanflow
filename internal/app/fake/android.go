package fake

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"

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

var (
	fakeAppIconOnce sync.Once
	fakeAppIcons    map[string][]byte
)

func initFakeAppIcons() {
	fakeAppIcons = make(map[string][]byte, len(fakeAndroidApps))
	palette := []color.NRGBA{
		{R: 66, G: 133, B: 244, A: 255},
		{R: 38, G: 164, B: 226, A: 255},
		{R: 234, G: 67, B: 53, A: 255},
		{R: 7, G: 193, B: 96, A: 255},
		{R: 22, G: 119, B: 255, A: 255},
		{R: 29, G: 155, B: 240, A: 255},
		{R: 120, G: 130, B: 145, A: 255},
		{R: 96, G: 125, B: 139, A: 255},
	}
	for i, a := range fakeAndroidApps {
		c := palette[i%len(palette)]
		img := image.NewNRGBA(image.Rect(0, 0, 48, 48))
		for y := 0; y < 48; y++ {
			for x := 0; x < 48; x++ {
				if x >= 8 && x < 40 && y >= 8 && y < 40 {
					img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				} else {
					img.SetNRGBA(x, y, c)
				}
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		fakeAppIcons[a.Package] = buf.Bytes()
	}
}

// InstalledApps implements app.API for fake backends.
func (f *Fake) InstalledApps() ([]model.InstalledApp, error) {
	f.wait()
	out := make([]model.InstalledApp, len(fakeAndroidApps))
	copy(out, fakeAndroidApps)
	return out, nil
}

// AppIcon implements app.API for fake backends.
func (f *Fake) AppIcon(pkg string) []byte {
	f.wait()
	fakeAppIconOnce.Do(initFakeAppIcons)
	data := fakeAppIcons[pkg]
	if data == nil {
		return nil
	}
	return append([]byte(nil), data...)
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
