package android_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestVPNAsksForNoNotifications: letting Lanflow set up a VPN brings up one
// prompt, that of the VPN, and looking at how notifications stand none
// (specs/permission-on-use §2.1, §3.7).
func TestVPNAsksForNoNotifications(t *testing.T) {
	for _, name := range []string{"Android.kt", "LanflowVpnService.kt"} {
		if strings.Contains(read(t, filepath.Join(kotlinDir, name)), "POST_NOTIFICATIONS") {
			t.Errorf("%s has to do with the permission for notifications", name)
		}
	}
	src := read(t, filepath.Join(kotlinDir, "LanflowNotificationAccess.kt"))
	look, ask, ok := strings.Cut(src, "override suspend fun request()")
	if !ok || strings.Contains(look, "requestPermissions") || !strings.Contains(ask, "requestPermissions") {
		t.Error("something else than request asks")
	}
}
