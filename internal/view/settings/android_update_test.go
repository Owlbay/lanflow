package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestParseAndroidAPKChecksum(t *testing.T) {
	sum := strings.Repeat("a", 64)
	body := fmt.Sprintf("%s  lanflow-0.1.28-arm64.dmg\n%s *lanflow-0.1.28-android-arm64.apk\n", strings.Repeat("b", 64), sum)
	asset, ver, got, found, err := parseAndroidAPKChecksum([]byte(body))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !found || asset != "lanflow-0.1.28-android-arm64.apk" || ver != "0.1.28" || got != sum {
		t.Fatalf("got (%q, %q, %q, %v)", asset, ver, got, found)
	}

	// Valid checksums without an Android APK -> found=false, no error.
	noAPK := strings.Repeat("c", 64) + "  lanflow-0.1.28-arm64.dmg\n"
	_, _, _, found, err = parseAndroidAPKChecksum([]byte(noAPK))
	if err != nil || found {
		t.Fatalf("expected (found=false, err=nil), got (%v, %v)", found, err)
	}

	// Broken mirror HTML page -> error so caller falls back to next route.
	_, _, _, _, err = parseAndroidAPKChecksum([]byte("<!DOCTYPE html><html><body>502 Bad Gateway</body></html>"))
	if err == nil {
		t.Fatal("expected error for non-checksum HTML response")
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.28", "0.1.27", 1},
		{"v0.1.28", "0.1.28", 0},
		{"0.1.27", "0.1.28", -1},
		{"0.2.0", "0.1.99", 1},
		{"1.0.0", "0.9.9", 1},
		{"0.1.28", "0.1.28-rc.1", 1},
		{"0.1.28-rc.2", "0.1.28-rc.10", -1},
		{"0.1.28-beta.1", "0.1.28-alpha.1", 1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestAndroidUpdaterCheckDownloadReuseAndCleanup(t *testing.T) {
	apkBytes := []byte("fake-signed-android-apk-payload-" + strings.Repeat("x", 128<<10))
	apkSum := sha256Hex(apkBytes)
	var apkHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/download/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s  lanflow-0.2.0-android-arm64.apk\n", apkSum)
		case "/download/v0.2.0/lanflow-0.2.0-android-arm64.apk":
			apkHits.Add(1)
			w.Header().Set("Content-Length", strconv.Itoa(len(apkBytes)))
			_, _ = w.Write(apkBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cacheDir := filepath.Join(t.TempDir(), "updates")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Pre-create an old cached APK and a newer unrelated file to test cleanup.
	oldAPK := filepath.Join(cacheDir, "lanflow-0.1.27-android-arm64.apk")
	oldPart := filepath.Join(cacheDir, "lanflow-0.1.26-android-arm64.apk.part")
	keepFile := filepath.Join(cacheDir, "keep.txt")
	for _, p := range []string{oldAPK, oldPart, keepFile} {
		if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var installedPaths []string
	u := &androidUpdater{
		enabled:     true,
		releaseBase: srv.URL,
		cacheDir:    func() string { return cacheDir },
		currentVer:  func() string { return "0.1.27" },
		installAPK: func(_ context.Context, path string) error {
			installedPaths = append(installedPaths, path)
			return nil
		},
		httpDirect: func(time.Duration) *http.Client { return srv.Client() },
	}

	up, err := u.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if up == nil || up.Version() != "0.2.0" {
		t.Fatalf("Check got %v, want 0.2.0", up)
	}
	if _, err := os.Stat(oldAPK); !os.IsNotExist(err) {
		t.Fatalf("old APK should be cleaned up, stat err=%v", err)
	}
	if _, err := os.Stat(oldPart); !os.IsNotExist(err) {
		t.Fatalf("old part file should be cleaned up, stat err=%v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("unrelated file should be preserved: %v", err)
	}

	var lastDone, lastTotal int64
	if err := up.Install(context.Background(), func(done, total int64) {
		lastDone, lastTotal = done, total
	}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if lastDone != int64(len(apkBytes)) || lastTotal != int64(len(apkBytes)) {
		t.Fatalf("progress = (%d, %d), want (%d, %d)", lastDone, lastTotal, len(apkBytes), len(apkBytes))
	}
	if apkHits.Load() != 1 || len(installedPaths) != 1 {
		t.Fatalf("hits=%d installs=%d", apkHits.Load(), len(installedPaths))
	}

	// Second install must reuse the verified cached APK without re-downloading.
	if err := up.Install(context.Background(), nil); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	if apkHits.Load() != 1 {
		t.Fatalf("cached APK should not be re-downloaded, hits=%d", apkHits.Load())
	}
	if len(installedPaths) != 2 {
		t.Fatalf("expected 2 installer launches, got %d", len(installedPaths))
	}

	// When already on 0.2.0, Check returns nil and cleans up 0.2.0 APK.
	u.currentVer = func() string { return "0.2.0" }
	up2, err := u.Check(context.Background())
	if err != nil || up2 != nil {
		t.Fatalf("up-to-date Check got (%v, %v), want (nil, nil)", up2, err)
	}
	if _, err := os.Stat(installedPaths[0]); !os.IsNotExist(err) {
		t.Fatalf("0.2.0 cached APK should be removed once running 0.2.0")
	}
}

func TestAndroidUpdaterResumeAndFallback(t *testing.T) {
	apkBytes := []byte(strings.Repeat("LANFLOW-APK-", 16000))
	apkSum := sha256Hex(apkBytes)
	split := len(apkBytes) / 2

	// Broken proxy route serves HTML for checksums and corrupt bytes for APK.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS.txt") {
			_, _ = w.Write([]byte("<html>proxy error</html>"))
			return
		}
		_, _ = w.Write([]byte("corrupt-apk"))
	}))
	defer badSrv.Close()

	// Good direct route supports Range requests.
	var sawRange atomic.Bool
	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/download/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s  lanflow-0.3.0-android-arm64.apk\n", apkSum)
		case "/download/v0.3.0/lanflow-0.3.0-android-arm64.apk":
			if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
				start, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
				if err == nil && start > 0 && start < len(apkBytes) {
					sawRange.Store(true)
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(apkBytes)-1, len(apkBytes)))
					w.Header().Set("Content-Length", strconv.Itoa(len(apkBytes)-start))
					w.WriteHeader(http.StatusPartialContent)
					_, _ = w.Write(apkBytes[start:])
					return
				}
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(apkBytes)))
			_, _ = w.Write(apkBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer goodSrv.Close()

	// 1. Test Range resume directly on goodSrv.
	cacheDir := filepath.Join(t.TempDir(), "updates")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	partPath := filepath.Join(cacheDir, "lanflow-0.3.0-android-arm64.apk.part")
	if err := os.WriteFile(partPath, apkBytes[:split], 0o600); err != nil {
		t.Fatal(err)
	}

	var installed string
	u := &androidUpdater{
		enabled:     true,
		releaseBase: goodSrv.URL,
		cacheDir:    func() string { return cacheDir },
		currentVer:  func() string { return "0.1.27" },
		installAPK: func(_ context.Context, path string) error {
			installed = path
			return nil
		},
		httpDirect: func(time.Duration) *http.Client { return goodSrv.Client() },
	}
	up, err := u.Check(context.Background())
	if err != nil || up == nil {
		t.Fatalf("Check: up=%v err=%v", up, err)
	}
	if err := up.Install(context.Background(), nil); err != nil {
		t.Fatalf("Install resume: %v", err)
	}
	if !sawRange.Load() {
		t.Fatal("expected HTTP Range resume request")
	}
	if installed == "" {
		t.Fatal("expected installAPK to be called")
	}

	// 2. Test fallback from bad proxy (via running core) to good direct route.
	f := fake.NewInstant()
	if err := f.StartCore(); err != nil {
		t.Fatal(err)
	}
	cacheDir2 := filepath.Join(t.TempDir(), "updates2")
	u2 := &androidUpdater{
		api:         f,
		enabled:     true,
		releaseBase: goodSrv.URL,
		cacheDir:    func() string { return cacheDir2 },
		currentVer:  func() string { return "0.1.27" },
		installAPK:  func(context.Context, string) error { return nil },
		httpVia: func(int, time.Duration) *http.Client {
			return &http.Client{Transport: rewriteHostTransport{target: badSrv.URL, base: badSrv.Client().Transport}}
		},
		httpDirect: func(time.Duration) *http.Client { return goodSrv.Client() },
	}
	if f.Status().Core != model.CoreRunning {
		t.Fatal("fake core should be running to exercise httpVia first")
	}
	up2, err := u2.Check(context.Background())
	if err != nil || up2 == nil || up2.Version() != "0.3.0" {
		t.Fatalf("fallback Check: up=%v err=%v", up2, err)
	}
	if err := up2.Install(context.Background(), nil); err != nil {
		t.Fatalf("fallback Install: %v", err)
	}
}

type rewriteHostTransport struct {
	target string
	base   http.RoundTripper
}

func (r rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	u, err := http.NewRequest(req.Method, r.target+req.URL.Path, req.Body)
	if err != nil {
		return nil, err
	}
	clone.URL = u.URL
	clone.Host = u.Host
	return r.base.RoundTrip(clone)
}

func TestPhoneAndroidUpdateUI(t *testing.T) {
	mobile.SetLook(mobile.Material)
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic) })

	f := fake.NewInstant()
	e, r := testEnv(f)
	e.SetForm(env.FormPhone)
	p := New(e)
	up := &fakeUpdate{version: "0.2.0"}
	fu := &fakeUpdater{enabled: true, up: up}
	p.SetUpdater(fu, nil)
	p.tab = tabAbout

	tt := ui.NewTester(p.View, 390, 2200)
	if !tt.HasText("应用更新") || !tt.HasText("检查更新") {
		t.Fatalf("Android update rows missing: %q", tt.Texts())
	}

	// Check update -> finds 0.2.0 and offers 下载并安装.
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("有新版本 0.2.0，当前为 "+AppVersion()) || !tt.HasText("下载并安装") {
		t.Fatalf("found state missing on phone: %q", tt.Texts())
	}
	if len(r.toasts) == 0 || !strings.Contains(r.toasts[0], "下载并安装") {
		t.Fatalf("phone found toast = %q", r.toasts)
	}

	// Download & install -> system installer prompt state + 点击安装 button.
	if err := tt.Click("下载并安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if up.installs != 1 {
		t.Fatalf("installs = %d, want 1", up.installs)
	}
	if !tt.HasText("新版本 0.2.0 已下载，请在系统弹窗中点击「更新」") || !tt.HasText("点击安装") {
		t.Fatalf("installed state missing on phone: %q", tt.Texts())
	}

	// Tap 点击安装 again (re-opens installer from cache).
	if err := tt.Click("点击安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if up.installs != 2 {
		t.Fatalf("second tap installs = %d, want 2", up.installs)
	}

	// Error state shows danger message + fallback release link.
	up.installErr = errors.New("permission denied")
	if err := tt.Click("点击安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("前往发布页下载…") || !tt.HasText("更新失败：permission denied。当前版本不受影响。") {
		t.Fatalf("error state missing on phone: %q", tt.Texts())
	}

	// Cupertino (iOS) must not show in-app APK updates.
	mobile.SetLook(mobile.Cupertino)
	tt.Frame()
	if tt.HasText("应用更新") {
		t.Fatalf("iOS should not show Android APK update rows: %q", tt.Texts())
	}

	// English UI on Android Material has no Chinese in any update state.
	i18n.SetLang(i18n.EN)
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	mobile.SetLook(mobile.Material)
	pEN := New(e)
	pEN.tab = tabAbout
	upEN := &fakeUpdate{version: "0.2.0"}
	pEN.SetUpdater(&fakeUpdater{enabled: true, up: upEN}, nil)
	ttEN := ui.NewTester(pEN.View, 390, 2200)
	checkNoCJK := func(stage string) {
		t.Helper()
		for _, txt := range ttEN.Texts() {
			if txt == i18n.Autonym(i18n.ZH) {
				continue
			}
			for _, ch := range txt {
				if unicode.Is(unicode.Han, ch) {
					t.Errorf("%s: Chinese text in English Android settings UI: %q", stage, txt)
					break
				}
			}
		}
	}
	checkNoCJK("idle")
	if err := ttEN.Click(i18n.T("检查更新")); err != nil {
		t.Fatal(err)
	}
	ttEN.Frame()
	checkNoCJK("found")
	if err := ttEN.Click(i18n.T("下载并安装")); err != nil {
		t.Fatal(err)
	}
	ttEN.Frame()
	checkNoCJK("installed")
	upEN.installErr = errors.New("permission denied")
	if err := ttEN.Click(i18n.T("点击安装")); err != nil {
		t.Fatal(err)
	}
	ttEN.Frame()
	checkNoCJK("error")
}

// TestAndroidReleaseNotes checks release-notes.md is fetched by version and
// checked against SHA256SUMS.txt, and that every way it can fail still
// reports the update, with empty notes.
func TestAndroidReleaseNotes(t *testing.T) {
	apkSum := strings.Repeat("a", 64)
	notes := []byte("### 新增功能\n- 更新内容弹窗\n")
	big := []byte(strings.Repeat("x", androidNotesMax+1))
	cases := []struct {
		name      string
		sumsNotes []byte // what SHA256SUMS.txt lists for release-notes.md, nil = no line
		serve     []byte // what the server sends, nil = 404
		want      string
		wantHits  int32
	}{
		{"match", notes, notes, string(notes), 1},
		{"hash mismatch", notes, []byte("tampered"), "", 1},
		{"too large", big, big, "", 1},
		{"404", notes, nil, "", 1},
		{"no line", nil, notes, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits, latestHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest/download/SHA256SUMS.txt":
					fmt.Fprintf(w, "%s  lanflow-0.2.0-android-arm64.apk\n", apkSum)
					if tc.sumsNotes != nil {
						fmt.Fprintf(w, "%s  release-notes.md\n", sha256Hex(tc.sumsNotes))
					}
				case "/download/v0.2.0/release-notes.md":
					hits.Add(1)
					if tc.serve == nil {
						http.NotFound(w, r)
						return
					}
					_, _ = w.Write(tc.serve)
				case "/latest/download/release-notes.md":
					latestHits.Add(1)
					http.NotFound(w, r)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := &androidUpdater{
				enabled:     true,
				releaseBase: srv.URL,
				cacheDir:    func() string { return t.TempDir() },
				currentVer:  func() string { return "0.1.27" },
				installAPK:  func(context.Context, string) error { return nil },
				httpDirect:  func(time.Duration) *http.Client { return srv.Client() },
			}
			up, err := u.Check(context.Background())
			if err != nil || up == nil || up.Version() != "0.2.0" {
				t.Fatalf("Check: up=%v err=%v", up, err)
			}
			if up.Notes() != tc.want {
				t.Fatalf("Notes = %q, want %q", up.Notes(), tc.want)
			}
			if hits.Load() != tc.wantHits || latestHits.Load() != 0 {
				t.Fatalf("notes requests = %d (latest/ %d), want %d", hits.Load(), latestHits.Load(), tc.wantHits)
			}
		})
	}
}
