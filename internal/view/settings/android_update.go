package settings

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/netx"
	"lanflow/internal/platform/tunnel"
)

const (
	androidCheckTimeout    = 20 * time.Second
	androidDownloadTimeout = 15 * time.Minute
	androidChecksumsMax    = 1 << 20   // 1 MB safety limit for SHA256SUMS.txt
	androidMaxAPKSize      = 256 << 20 // 256 MB safety limit for an APK
	androidProgressStep    = 64 << 10  // report progress every 64 KB
	androidNotesMax        = 256 << 10 // 256 KB safety limit for release-notes.md
	androidNotesAsset      = "release-notes.md"
)

// androidReleaseBase is the GitHub Releases base URL; tests override it.
var androidReleaseBase = "https://github.com/Owlbay/lanflow/releases"

var (
	checksumLineRe = regexp.MustCompile(`^([0-9a-fA-F]{64})\s+\*?(\S+)$`)
	androidAPKRe   = regexp.MustCompile(`^lanflow-([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)-android-arm64\.apk$`)
)

// androidUpdater implements Updater for Android APK releases published on
// GitHub Releases (Option B: reads releases/latest/download/SHA256SUMS.txt,
// downloads the arm64 APK with proxy/mirror/direct fallback and resume,
// verifies SHA-256, and hands the cached APK to Android's system installer).
type androidUpdater struct {
	api         app.API
	enabled     bool
	releaseBase string
	cacheDir    func() string
	currentVer  func() string
	installAPK  func(ctx context.Context, path string) error
	httpVia     func(port int, timeout time.Duration) *http.Client
	httpDirect  func(timeout time.Duration) *http.Client
}

func newAndroidUpdater(api app.API) *androidUpdater {
	return &androidUpdater{
		api:         api,
		enabled:     runtime.GOOS == "android",
		releaseBase: androidReleaseBase,
		cacheDir:    androidUpdateCacheDir,
		currentVer:  AppVersion,
		installAPK:  installAndroidAPK,
		httpVia:     netx.ViaPort,
		httpDirect:  netx.Direct,
	}
}

func androidUpdateCacheDir() string {
	// On Android, MyGo's HostImpl sets XDG_CACHE_HOME and TMPDIR to
	// Context.cacheDir, which is exposed by MyGo's FileProvider (<cache-path>).
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "updates")
	}
	return filepath.Join(os.TempDir(), "updates")
}

func installAndroidAPK(ctx context.Context, path string) error {
	inst, ok := tunnel.Current().(tunnel.APKInstaller)
	if !ok {
		return i18n.Error("当前构建不支持应用内安装 APK")
	}
	return inst.InstallAPK(ctx, path)
}

// CleanupAndroidUpdateCache removes cached APKs whose version is at or below
// the currently running version. Safe to call on launch on Android.
func CleanupAndroidUpdateCache() {
	if runtime.GOOS != "android" {
		return
	}
	cleanupOldAPKCache(androidUpdateCacheDir(), AppVersion())
}

func cleanupOldAPKCache(dir, currentVer string) {
	if dir == "" || currentVer == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		base := strings.TrimSuffix(name, ".part")
		m := androidAPKRe.FindStringSubmatch(base)
		if m == nil {
			continue
		}
		if compareSemver(m[1], currentVer) <= 0 {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func (u *androidUpdater) Enabled() bool { return u.enabled }

type routeAttempt struct {
	client *http.Client
	url    string
}

func (u *androidUpdater) routes(rawURL string, timeout time.Duration) []routeAttempt {
	var out []routeAttempt
	if u.api != nil {
		if u.api.Status().Core == model.CoreRunning {
			if port := u.api.Settings().MixedPort; port > 0 && u.httpVia != nil {
				out = append(out, routeAttempt{client: u.httpVia(port, timeout), url: rawURL})
			}
		}
		if mirror := strings.TrimSpace(u.api.Settings().DownloadMirror); mirror != "" && u.httpDirect != nil {
			if murl := app.MirrorURL(mirror, rawURL); murl != rawURL {
				out = append(out, routeAttempt{client: u.httpDirect(timeout), url: murl})
			}
		}
	}
	if u.httpDirect != nil {
		out = append(out, routeAttempt{client: u.httpDirect(timeout), url: rawURL})
	}
	return out
}

func (u *androidUpdater) Check(ctx context.Context) (Update, error) {
	if !u.enabled {
		return nil, mygo.ErrUpdatesDisabled
	}
	cur := strings.TrimSpace(u.currentVer())
	cleanupOldAPKCache(u.cacheDir(), cur)

	rawURL := strings.TrimRight(u.releaseBase, "/") + "/latest/download/SHA256SUMS.txt"
	attempts := u.routes(rawURL, androidCheckTimeout)
	var lastErr error
	for _, a := range attempts {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		body, err := fetchChecksums(ctx, a.client, a.url)
		if err != nil {
			lastErr = err
			continue
		}
		asset, ver, sum, found, err := parseAndroidAPKChecksum(body)
		if err != nil {
			lastErr = err
			continue
		}
		if !found || compareSemver(ver, cur) <= 0 {
			return nil, nil
		}
		return &androidUpdate{
			updater: u,
			version: ver,
			asset:   asset,
			sha256:  sum,
			notes:   u.fetchReleaseNotes(ctx, ver, checksumOf(body, androidNotesAsset)),
		}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no HTTP route available")
	}
	return nil, lastErr
}

func fetchChecksums(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	data, err := fetchCapped(ctx, client, rawURL, androidChecksumsMax)
	if errors.Is(err, errTooLarge) {
		return nil, errors.New("SHA256SUMS.txt too large")
	}
	return data, err
}

var errTooLarge = errors.New("file too large")

// fetchReleaseNotes downloads release-notes.md of version over the same
// routes as the APK and checks it against sum, its line in SHA256SUMS.txt
// (specs/update-notes-dialog §3). Notes are extra: any failure is logged
// and gives "", so the update is still offered. No line, no request: the
// releases before 0.1.38 have no notes.
func (u *androidUpdater) fetchReleaseNotes(ctx context.Context, version, sum string) string {
	if sum == "" {
		return ""
	}
	// By version, not latest/: latest may have moved since SHA256SUMS.txt.
	rawURL := fmt.Sprintf("%s/download/v%s/%s", strings.TrimRight(u.releaseBase, "/"), version, androidNotesAsset)
	lastErr := errors.New("no HTTP route available")
	for _, a := range u.routes(rawURL, androidCheckTimeout) {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		data, err := fetchCapped(ctx, a.client, a.url, androidNotesMax)
		if err != nil {
			lastErr = err
			continue
		}
		if sha256Sum(data) != sum {
			lastErr = errors.New("SHA-256 mismatch")
			continue
		}
		return string(data)
	}
	log.Printf("lanflow: update notes %s: %v", version, lastErr)
	return ""
}

// fetchCapped GETs rawURL and returns its body, failing with errTooLarge
// past limit bytes.
func fetchCapped(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lanflow")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

// checksumOf returns the lower-case SHA-256 that SHA256SUMS.txt gives for
// the file name, "" when it has no such line.
func checksumOf(body []byte, name string) string {
	sc := bufio.NewScanner(strings.NewReader(string(body)))
	for sc.Scan() {
		m := checksumLineRe.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if m != nil && filepath.Base(m[2]) == name {
			return strings.ToLower(m[1])
		}
	}
	return ""
}

func sha256Sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// parseAndroidAPKChecksum parses SHA256SUMS.txt and returns the highest-version
// Android arm64 APK entry. It returns an error when body does not contain any
// valid sha256sum line (e.g. a mirror returned an HTML error page), and
// found=false when the file is valid but has no Android APK.
func parseAndroidAPKChecksum(body []byte) (asset, version, sum string, found bool, err error) {
	validLines := 0
	sc := bufio.NewScanner(strings.NewReader(string(body)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		m := checksumLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		validLines++
		file := filepath.Base(m[2])
		am := androidAPKRe.FindStringSubmatch(file)
		if am == nil {
			continue
		}
		if !found || compareSemver(am[1], version) > 0 {
			asset = file
			version = am[1]
			sum = strings.ToLower(m[1])
			found = true
		}
	}
	if validLines == 0 {
		return "", "", "", false, errors.New("invalid SHA256SUMS.txt")
	}
	return asset, version, sum, found, nil
}

type androidUpdate struct {
	updater *androidUpdater
	version string
	asset   string
	sha256  string
	notes   string // release-notes.md, checked; "" when missing or bad
}

func (u *androidUpdate) Version() string { return u.version }
func (u *androidUpdate) Notes() string   { return u.notes }

func (u *androidUpdate) Install(ctx context.Context, progress func(downloaded, total int64)) error {
	dir := u.updater.cacheDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	finalPath := filepath.Join(dir, u.asset)
	partPath := finalPath + ".part"

	// Fast path: reuse an already downloaded & verified APK (e.g. user tapped
	// Cancel on the system installer, or returned after granting unknown-sources).
	if fi, err := os.Stat(finalPath); err == nil && fi.Mode().IsRegular() {
		if sum, err := fileSHA256(finalPath); err == nil && sum == u.sha256 {
			if progress != nil {
				progress(fi.Size(), fi.Size())
			}
			return u.updater.installAPK(ctx, finalPath)
		}
		_ = os.Remove(finalPath)
	}

	rawURL := fmt.Sprintf("%s/download/v%s/%s", strings.TrimRight(u.updater.releaseBase, "/"), u.version, u.asset)
	attempts := u.updater.routes(rawURL, androidDownloadTimeout)
	var lastErr error
	downloaded := false
	for _, a := range attempts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := downloadAPKWithResume(ctx, a.client, a.url, partPath, progress)
		if err != nil {
			lastErr = err
			continue
		}
		sum, err := fileSHA256(partPath)
		if err != nil {
			lastErr = err
			_ = os.Remove(partPath)
			continue
		}
		if sum != u.sha256 {
			lastErr = i18n.Error("安装包 SHA-256 校验不匹配")
			_ = os.Remove(partPath)
			continue
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			_ = os.Remove(partPath)
			return err
		}
		downloaded = true
		break
	}
	if !downloaded {
		if lastErr == nil {
			lastErr = errors.New("no HTTP route available")
		}
		return lastErr
	}
	return u.updater.installAPK(ctx, finalPath)
}

func downloadAPKWithResume(ctx context.Context, client *http.Client, rawURL, partPath string, progress func(done, total int64)) error {
	for attempt := range 2 {
		var offset int64
		if fi, err := os.Stat(partPath); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() < androidMaxAPKSize {
			offset = fi.Size()
		} else if err == nil {
			_ = os.Remove(partPath)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "Lanflow")
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 && attempt == 0 {
			resp.Body.Close()
			_ = os.Remove(partPath)
			continue
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			code := resp.StatusCode
			resp.Body.Close()
			return fmt.Errorf("HTTP %d", code)
		}

		var (
			f     *os.File
			done  int64
			total int64
		)
		if resp.StatusCode == http.StatusPartialContent && offset > 0 {
			f, err = os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND, 0o600)
			done = offset
			if resp.ContentLength > 0 {
				total = offset + resp.ContentLength
			}
		} else {
			f, err = os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			done = 0
			if resp.ContentLength > 0 {
				total = resp.ContentLength
			}
		}
		if err != nil {
			resp.Body.Close()
			return err
		}
		if total > androidMaxAPKSize {
			f.Close()
			resp.Body.Close()
			_ = os.Remove(partPath)
			return i18n.Error("安装包体积异常过大")
		}
		if progress != nil {
			progress(done, total)
		}

		buf := make([]byte, 32<<10)
		lastReport := done
		var copyErr error
		remaining := androidMaxAPKSize - done + 1
		lr := io.LimitReader(resp.Body, remaining)
		for {
			n, rerr := lr.Read(buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					copyErr = werr
					break
				}
				done += int64(n)
				if done > androidMaxAPKSize {
					copyErr = i18n.Error("安装包体积异常过大")
					break
				}
				if progress != nil && done-lastReport >= androidProgressStep {
					lastReport = done
					progress(done, total)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				copyErr = rerr
				break
			}
		}
		resp.Body.Close()
		if cerr := f.Close(); copyErr == nil {
			copyErr = cerr
		}
		if copyErr != nil {
			if done > androidMaxAPKSize {
				_ = os.Remove(partPath)
			}
			return copyErr
		}
		if done == 0 {
			_ = os.Remove(partPath)
			return i18n.Error("下载的安装包为空")
		}
		if progress != nil {
			progress(done, max(total, done))
		}
		return nil
	}
	return errors.New("download retry exhausted")
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// compareSemver compares two semantic version strings (with optional leading
// "v" and optional pre-release suffix). Returns -1, 0, or 1.
func compareSemver(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := range 3 {
		if pa.nums[i] != pb.nums[i] {
			if pa.nums[i] < pb.nums[i] {
				return -1
			}
			return 1
		}
	}
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	sa := strings.Split(pa.pre, ".")
	sb := strings.Split(pb.pre, ".")
	for i := 0; i < len(sa) && i < len(sb); i++ {
		if sa[i] == sb[i] {
			continue
		}
		na, erra := strconv.Atoi(sa[i])
		nb, errb := strconv.Atoi(sb[i])
		switch {
		case erra == nil && errb == nil:
			if na < nb {
				return -1
			}
			return 1
		case erra == nil:
			return -1
		case errb == nil:
			return 1
		default:
			if sa[i] < sb[i] {
				return -1
			}
			return 1
		}
	}
	if len(sa) < len(sb) {
		return -1
	}
	if len(sa) > len(sb) {
		return 1
	}
	return 0
}

type semver struct {
	nums [3]int
	pre  string
}

func parseSemver(raw string) semver {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var out semver
	if i := strings.IndexByte(s, '-'); i >= 0 {
		out.pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 {
			out.nums[i] = n
		}
	}
	return out
}
