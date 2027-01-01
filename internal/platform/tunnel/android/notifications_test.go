package android_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"lanflow/internal/platform/tunnel/android"
)

// TestVPNAsksForNoNotifications: letting Lanflow set up a VPN brings up one
// prompt, that of the VPN; looking at how notifications stand, and showing
// one, none (specs/permission-on-use §2.1, §3.7).
func TestVPNAsksForNoNotifications(t *testing.T) {
	for _, name := range []string{"Android.kt", "LanflowVpnService.kt", "LanflowNotices.kt"} {
		if src := read(t, filepath.Join(kotlinDir, name)); strings.Contains(src, "POST_NOTIFICATIONS") || strings.Contains(src, "requestPermissions") {
			t.Errorf("%s has to do with the permission for notifications", name)
		}
	}
	src := read(t, filepath.Join(kotlinDir, "LanflowNotificationAccess.kt"))
	look, ask, ok := strings.Cut(src, "override suspend fun request()")
	if !ok || strings.Contains(look, "requestPermissions") || !strings.Contains(ask, "requestPermissions") {
		t.Error("something else than request asks")
	}
}

// TestChannels: the Kotlin has the channels of android.go, and their names and
// the texts of the buttons in every language.
func TestChannels(t *testing.T) {
	src := read(t, filepath.Join(kotlinDir, "LanflowNotices.kt"))
	for name, id := range map[string]string{"STATUS": android.ChannelStatus, "CONN": android.ChannelConn, "SUBS": android.ChannelSubs} {
		if !strings.Contains(src, "const val "+name+` = "`+id+`"`) {
			t.Errorf("LanflowNotices.kt: %s is not %q", name, id)
		}
	}
	text := regexp.MustCompile(`<string name="(lanflow_(?:channel|notice)_\w+)">([^<]+)<`)
	texts := func(dir string) map[string]string {
		m := map[string]string{}
		for _, s := range text.FindAllStringSubmatch(read(t, filepath.Join(resDir, dir, "strings.xml")), -1) {
			m[s[1]] = s[2]
		}
		return m
	}
	en := texts("values")
	if len(en) != 5 {
		t.Errorf("texts: %v", en)
	}
	for _, dir := range []string{"values-zh", "values-ja", "values-ko"} {
		for name, s := range texts(dir) {
			if s == en[name] {
				t.Errorf("%s: %s is English", dir, name)
			}
		}
	}
	files, _ := filepath.Glob(filepath.Join(kotlinDir, "Lanflow*.kt"))
	for _, f := range files {
		// What shows when there is nothing else is a resource.
		if m := regexp.MustCompile(`\?: "[A-Z][A-Za-z]*"|NotificationChannel\([^)]*"`).FindString(read(t, f)); m != "" {
			t.Errorf("%s: a text in one language: %s", f, m)
		}
	}
}

// TestNoticesOnALockedScreen: a notification says there what its public version
// says alone.
func TestNoticesOnALockedScreen(t *testing.T) {
	for _, name := range []string{"LanflowVpnService.kt", "LanflowNotices.kt"} {
		src := read(t, filepath.Join(kotlinDir, name))
		if strings.Contains(src, "VISIBILITY_PUBLIC") || !strings.Contains(src, "VISIBILITY_PRIVATE)") || !strings.Contains(src, ".setPublicVersion(") {
			t.Errorf("%s: what a locked screen shows is not said", name)
		}
	}
}

// TestTapReachesMyGo: a tap carries the notice's key alone, where MyGo's
// Activity looks for it, also when the tap starts the process.
func TestTapReachesMyGo(t *testing.T) {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo").Output()
	if err != nil {
		t.Fatal(err)
	}
	activity, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "internal/mobile/android/mygo/src/main/java/dev/mygo/MyGoActivity.kt"))
	if err != nil {
		t.Fatal(err)
	}
	_, create, _ := strings.Cut(string(activity), "override fun onCreate(")
	create, _, _ = strings.Cut(create, "\n    }\n")
	if !strings.Contains(create, "openIntent(intent)") || !strings.Contains(string(activity), `intent.getStringExtra("mygo.notification")`) {
		t.Error("MyGo's Activity takes a tapped notification another way")
	}
	src := read(t, filepath.Join(kotlinDir, "LanflowNotices.kt"))
	if !strings.Contains(src, `EXTRA_KEY = "mygo.notification"`) || strings.Count(src, "putExtra(") != 1 || !strings.Contains(src, "putExtra(EXTRA_KEY, key)") {
		t.Error("LanflowNotices.kt says something else than the key")
	}
}

// TestIntentsAreClosed: nobody changes what a notification, a widget or the
// tile opens, and only what the system itself has to reach is open to others.
func TestIntentsAreClosed(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(kotlinDir, "*.kt"))
	made := 0
	for _, f := range files {
		for _, call := range regexp.MustCompile(`(?s)PendingIntent\.get(?:Activity|Service|Broadcast)\(.*?\n    }`).FindAllString(read(t, f), -1) {
			made++
			if !strings.Contains(call, "FLAG_IMMUTABLE") || strings.Contains(call, "FLAG_MUTABLE") {
				t.Errorf("%s: %s", filepath.Base(f), call)
			}
		}
	}
	if made < 5 {
		t.Errorf("%d PendingIntents found", made)
	}
	open := regexp.MustCompile(`android:name="lanflow\.[\w.]*\.(\w+)"\s+android:exported="true"`)
	var names []string
	for _, m := range open.FindAllStringSubmatch(read(t, "kotlin/src/main/AndroidManifest.xml"), -1) {
		names = append(names, m[1])
	}
	if want := []string{"LanflowTileService", "LanflowWidgetProvider", "LanflowCompactWidgetProvider"}; !slices.Equal(names, want) {
		t.Errorf("open to others: %v", names)
	}
}

// TestDismissedNotice: swiping the VPN's notice away is noted and nothing else,
// and every later update of it goes by that. No Go test runs the Kotlin.
func TestDismissedNotice(t *testing.T) {
	src := read(t, filepath.Join(kotlinDir, "LanflowVpnService.kt"))
	if !strings.Contains(src, "ACTION_DISMISSED -> synchronized(lock) { dismissed = true }\n") {
		t.Error("a swipe does something else")
	}
	if strings.Count(src, ".notify(NOTICE") != 1 || !strings.Contains(src, "if (asked || noticeGone || dismissed || st == lastPostedStats) return\n        getSystemService(NotificationManager::class.java)?.notify(NOTICE") {
		t.Error("a notice that was swiped away may come back")
	}
}

// TestNoticeAfterItsChannel: the VPN's notice comes back as its channel is turned on
// again, the way every update of it goes (TestDismissedNotice). No Go test runs the
// Kotlin.
func TestNoticeAfterItsChannel(t *testing.T) {
	src := read(t, filepath.Join(kotlinDir, "LanflowVpnService.kt"))
	const event = "NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED"
	_, on, _ := strings.Cut(src, event+" ->\n")
	on, _, _ = strings.Cut(on, "\n                    }\n")
	if !strings.Contains(src, "addAction("+event+")") || !strings.Contains(on, "== LanflowNotices.STATUS &&") ||
		!strings.Contains(on, "!intent.getBooleanExtra(NotificationManager.EXTRA_BLOCKED_STATE, true)") || !strings.Contains(on, "repostNotification()") {
		t.Error("the notice does not come back with its channel")
	}
}

// TestOldTap: an Activity that Android makes again forgets the tap that started the
// first one, from the start of the process on. No Go test runs the Kotlin.
func TestOldTap(t *testing.T) {
	src := read(t, filepath.Join(kotlinDir, "LanflowStart.kt"))
	_, made, _ := strings.Cut(src, "override fun onActivityPreCreated(")
	made, _, _ = strings.Cut(made, "\n    }\n")
	if !strings.Contains(made, "if (savedInstanceState != null || intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0) {\n            intent.removeExtra(LanflowNotices.EXTRA_KEY)") {
		t.Error("an old tap is not forgotten, or a new one is")
	}
	if !strings.Contains(src, "registerActivityLifecycleCallbacks(OldTap)") ||
		!regexp.MustCompile(`<provider\s+android:name="lanflow\.[\w.]*\.LanflowStart"\s+android:authorities="\$\{applicationId\}\.lanflow\.start"\s+android:exported="false" />`).MatchString(read(t, "kotlin/src/main/AndroidManifest.xml")) {
		t.Error("LanflowStart does not run before the Activity, or is open to others")
	}
}

// TestOldChannel: the channel of events before goes only once the two that take
// its place are as far down as the user had it; off stays off. No Go test runs
// the Kotlin.
func TestOldChannel(t *testing.T) {
	_, src, _ := strings.Cut(read(t, filepath.Join(kotlinDir, "LanflowNotices.kt")), "fun channels(")
	src, _, _ = strings.Cut(src, "\n    }\n")
	at := -1
	for _, step := range []string{
		"conn(NotificationManager.IMPORTANCE_HIGH), subs(NotificationManager.IMPORTANCE_DEFAULT)",
		"getNotificationChannel(OLD) ?: return nm",
		"if (old.importance == NotificationManager.IMPORTANCE_NONE ||",
		"listOf(conn(old.importance), subs(old.importance))",
		"deleteNotificationChannel(OLD)",
	} {
		i := strings.Index(src, step)
		if i <= at {
			t.Errorf("%s comes too early, or is not there", step)
		}
		at = i
	}
}

// TestVPNNotificationSpeedChart: when speed text is enabled the ongoing VPN
// notification uses DecoratedCustomViewStyle with collapsed/expanded layouts
// and the native 60s trend chart renderer, falling back to BigTextStyle.
func TestVPNNotificationSpeedChart(t *testing.T) {
	svc := read(t, filepath.Join(kotlinDir, "LanflowVpnService.kt"))
	for _, want := range []string{
		"Notification.DecoratedCustomViewStyle()",
		"setCustomContentView(collapsed)",
		"setCustomBigContentView(expanded)",
		"LanflowNotificationChart.renderCollapsed",
		"LanflowNotificationChart.renderExpanded",
		"Notification.BigTextStyle().bigText(text)",
		"override fun onConfigurationChanged(",
	} {
		if !strings.Contains(svc, want) {
			t.Errorf("LanflowVpnService.kt missing %q", want)
		}
	}

	chart := read(t, filepath.Join(kotlinDir, "LanflowNotificationChart.kt"))
	for _, want := range []string{
		"private const val WINDOW = 60",
		"private const val NOISE_FLOOR = 1024f",
		"floatArrayOf(1f, 2f, 3f, 2f, 1f)",
		"cubicTo(",
		"Resources.getSystem().configuration.uiMode",
	} {
		if !strings.Contains(chart, want) {
			t.Errorf("LanflowNotificationChart.kt missing %q", want)
		}
	}

	collapsed := read(t, filepath.Join(resDir, "layout", "notif_vpn_collapsed.xml"))
	for _, id := range []string{"notif_collapsed_title", "notif_collapsed_summary", "notif_collapsed_chart"} {
		if !strings.Contains(collapsed, "@+id/"+id) {
			t.Errorf("notif_vpn_collapsed.xml missing id %s", id)
		}
	}

	expanded := read(t, filepath.Join(resDir, "layout", "notif_vpn_expanded.xml"))
	for _, id := range []string{"notif_big_title", "notif_big_down", "notif_big_up", "notif_big_proxy", "notif_big_direct", "notif_big_chart"} {
		if !strings.Contains(expanded, "@+id/"+id) {
			t.Errorf("notif_vpn_expanded.xml missing id %s", id)
		}
	}
}
