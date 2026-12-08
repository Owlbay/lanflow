package model

import (
	"slices"
	"testing"
)

func TestAndroidAppClassificationAndAutoSelect(t *testing.T) {
	apps := []InstalledApp{
		{Package: "com.tencent.mm", Label: "WeChat"},
		{Package: "com.eg.android.AlipayGphone", Label: "Alipay"},
		{Package: "com.baidu.BaiduMap", Label: "Baidu Map"},
		{Package: "com.ss.android.ugc.aweme", Label: "Douyin"},
		{Package: "com.zhiliaoapp.musically", Label: "TikTok"},
		{Package: "org.telegram.messenger", Label: "Telegram"},
		{Package: "com.google.android.youtube", Label: "YouTube"},
		{Package: "com.android.chrome", Label: "Chrome"},
		{Package: "com.twitter.android", Label: "X"},
		{Package: "com.android.settings", Label: "Settings", System: true},
		{Package: "com.miui.home", Label: "MIUI Launcher", System: true},
		{Package: "org.example.custom", Label: "Custom"},
	}

	if !IsDomesticAndroidApp("com.tencent.mm") || !IsDomesticAndroidApp("com.ss.android.ugc.aweme") {
		t.Fatal("expected WeChat and Douyin classified as domestic")
	}
	if IsDomesticAndroidApp("com.zhiliaoapp.musically") {
		t.Fatal("TikTok international must not be classified as domestic")
	}
	if !IsOverseasAndroidApp("com.zhiliaoapp.musically") || !IsOverseasAndroidApp("org.telegram.messenger") {
		t.Fatal("expected TikTok and Telegram classified as overseas")
	}
	if IsOverseasAndroidApp("com.tencent.mm") {
		t.Fatal("WeChat must not be classified as overseas")
	}

	block := AutoSelectAndroidApps(apps, AndroidAppProxyBlocklist)
	wantBlock := []string{"com.baidu.BaiduMap", "com.eg.android.AlipayGphone", "com.ss.android.ugc.aweme", "com.tencent.mm"}
	if !slices.Equal(block, wantBlock) {
		t.Fatalf("blocklist = %v, want %v", block, wantBlock)
	}

	allow := AutoSelectAndroidApps(apps, AndroidAppProxyAllowlist)
	wantAllow := []string{"com.android.chrome", "com.google.android.youtube", "com.twitter.android", "com.zhiliaoapp.musically", "org.telegram.messenger"}
	if !slices.Equal(allow, wantAllow) {
		t.Fatalf("allowlist = %v, want %v", allow, wantAllow)
	}

	if got := AutoSelectAndroidApps(apps, AndroidAppProxyAll); got != nil {
		t.Fatalf("all mode = %v, want nil", got)
	}
}
