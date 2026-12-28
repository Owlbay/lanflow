package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"lanflow/internal/platform/helper/protocol"
)

// Policy decides which start requests the helper accepts. It is derived
// from the recorded Config and never from the client.
type Policy struct {
	Config Config
	// OwnerMatches reports whether path (a directory, symlinks already
	// resolved) is owned by the installing user. Used for the controller
	// socket's parent directory on macOS. Nil skips the check.
	OwnerMatches func(path string, uid string) (bool, error)
	// CheckController validates the controller endpoint and returns the
	// form the helper uses (on unix: its parent directory resolved, so the
	// socket hand-over later never re-resolves user-controlled symlinks).
	// Nil means the platform default (set by policy_<os>.go).
	CheckController func(p *Policy, controller string) (string, error)
	// Reload reads the config as it is now; Run sets it. Only the cores are
	// taken from it (cores), so that one registered while the helper runs
	// (Register) needs no restart.
	Reload func() (Config, error)

	mu     sync.Mutex
	latest []CoreFile // the cores of the last Reload; nil before the first
}

// NewPolicy returns a policy for c with platform defaults.
func NewPolicy(c Config) *Policy {
	return &Policy{Config: c, OwnerMatches: ownerMatches, CheckController: checkController}
}

// cores are the cores registered now. A config that cannot be read, or that
// is another installation's, changes nothing.
func (p *Policy) cores() []CoreFile {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.latest == nil {
		p.latest = p.Config.Cores()
	}
	if p.Reload != nil {
		if c, err := p.Reload(); err == nil && c.sameInstallation(p.Config) {
			p.latest = c.Cores()
		}
	}
	return p.latest
}

// core finds the registered core that bin names: by the path of the helper's
// copy, or by the path the copy was taken from while that still has the same
// content.
func (p *Policy) core(bin string) (CoreFile, error) {
	cores := p.cores()
	named := false
	for _, c := range cores {
		if samePath(filepath.Clean(bin), filepath.Clean(c.Path)) {
			return c, nil
		}
		named = named || c.Source != "" && samePath(filepath.Clean(bin), filepath.Clean(c.Source))
	}
	if !named {
		return CoreFile{}, fmt.Errorf("权限组件拒绝运行未登记的内核: %s", bin)
	}
	sum, err := sourceSHA256(bin)
	if err != nil {
		return CoreFile{}, fmt.Errorf("无法读取内核 %s: %w", bin, err)
	}
	for _, c := range cores {
		if c.Source != "" && samePath(filepath.Clean(bin), filepath.Clean(c.Source)) && strings.EqualFold(sum, c.SHA256) {
			return c, nil
		}
	}
	return CoreFile{}, errors.New("Mihomo 内核已更新，与权限组件记录的版本不一致，请重新安装权限组件")
}

// Validate checks spec and returns it with Bin replaced by the privileged
// copy and paths cleaned. WorkDir and Config stay the user's: the
// supervisor copies from them into its own work directory and runs the
// core there (stage.go), it does not run the core on them.
func (p *Policy) Validate(spec protocol.Spec) (protocol.Spec, error) {
	out := spec

	core, err := p.core(spec.Bin)
	if err != nil {
		return out, err
	}
	sum, err := FileSHA256(core.Path)
	if err != nil {
		return out, fmt.Errorf("无法读取已登记的内核 %s: %w", core.Path, err)
	}
	if !strings.EqualFold(sum, core.SHA256) {
		return out, errors.New("已登记的 Mihomo 内核校验失败，请重新安装权限组件")
	}
	out.Bin = core.Path

	dataDir, err := filepath.EvalSymlinks(p.Config.DataDir)
	if err != nil {
		return out, fmt.Errorf("数据目录不可用: %w", err)
	}

	out.WorkDir, err = p.insideDataDir(dataDir, spec.WorkDir, "工作目录")
	if err != nil {
		return out, err
	}
	if fi, err := os.Stat(out.WorkDir); err != nil || !fi.IsDir() {
		return out, fmt.Errorf("工作目录不存在或不是目录: %s", spec.WorkDir)
	}
	if err := refuseLinks(dataDir, spec.WorkDir, out.WorkDir, true, "工作目录"); err != nil {
		return out, err
	}
	out.Config, err = p.checkConfig(dataDir, spec.Config)
	if err != nil {
		return out, err
	}
	out.LogFile, err = p.insideDataDir(dataDir, spec.LogFile, "日志文件")
	if err != nil {
		return out, err
	}
	if fi, err := os.Lstat(out.LogFile); err == nil && !fi.Mode().IsRegular() {
		return out, fmt.Errorf("日志文件不是普通文件: %s", spec.LogFile)
	}

	check := p.CheckController
	if check == nil {
		check = checkController
	}
	out.Controller, err = check(p, spec.Controller)
	if err != nil {
		return out, err
	}

	out.Env, err = FilterEnv(spec.Env)
	if err != nil {
		return out, err
	}
	return out, nil
}

// ValidateConfig checks a config path alone, as Validate does, and returns
// it with symlinks resolved.
func (p *Policy) ValidateConfig(config string) (string, error) {
	dataDir, err := filepath.EvalSymlinks(p.Config.DataDir)
	if err != nil {
		return "", fmt.Errorf("数据目录不可用: %w", err)
	}
	return p.checkConfig(dataDir, config)
}

// checkConfig requires config to be a regular file inside dataDir that is
// not reached through a link.
func (p *Policy) checkConfig(dataDir, config string) (string, error) {
	resolved, err := p.insideDataDir(dataDir, config, "配置文件")
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(resolved); err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("配置文件不存在或不是普通文件: %s", config)
	}
	if err := refuseLinks(dataDir, config, resolved, false, "配置文件"); err != nil {
		return "", err
	}
	return resolved, nil
}

// insideDataDir cleans path, resolves symlinks (of the deepest existing
// prefix, so a not-yet-created log file still validates) and requires the
// result to be dataDir or below it.
func (p *Policy) insideDataDir(dataDir, path, what string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%s未指定", what)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s必须是绝对路径: %s", what, path)
	}
	resolved, err := resolvePath(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("%s路径无效: %w", what, err)
	}
	if !isWithin(dataDir, resolved) {
		return "", fmt.Errorf("%s必须位于 Lanflow 数据目录内: %s", what, path)
	}
	return resolved, nil
}

// refuseLinks refuses a work dir or config that is reached through a
// symbolic link (or, on Windows, any reparse point) inside the data
// directory. The helper reads these paths as root/SYSTEM and the user
// owns them: a link there is how a privileged process gets pointed at
// another place, so none is accepted, even one that resolves to somewhere
// inside the data directory right now.
//
// given is the path of the request and resolved its symlink-free form.
// Links above the data directory (a linked home directory) are the
// user's own layout and stay allowed: the part of given below the data
// directory must name resolved literally. verifyNoLinks then walks the
// resolved path without following links.
//
// This is an early, readable refusal, not the protection: the user can
// still swap a directory for a link after this check. What protects is
// that every later read goes through openUserFile, which follows no link,
// and that Mihomo runs in the helper's own directory (stage.go).
func refuseLinks(dataDir, given, resolved string, dir bool, what string) error {
	given = filepath.Clean(given)
	below, ok := "", false
	for prefix := given; ; prefix = filepath.Dir(prefix) {
		if r, err := filepath.EvalSymlinks(prefix); err == nil && samePath(r, dataDir) {
			below, ok = given[len(prefix):], true
			// Keep going: the shortest such prefix is the data directory
			// as the request names it.
		}
		if filepath.Dir(prefix) == prefix {
			break
		}
	}
	if !ok || !samePath(filepath.Join(dataDir, below), resolved) {
		return fmt.Errorf("%s路径中不能有符号链接: %s", what, given)
	}
	if err := verifyNoLinks(dataDir, resolved, dir); err != nil {
		return fmt.Errorf("%s路径中不能有符号链接: %w", what, err)
	}
	return nil
}

// resolvePath is EvalSymlinks that tolerates a missing final components:
// the longest existing prefix is resolved and the rest appended.
func resolvePath(path string) (string, error) {
	var rest []string
	cur := path
	for {
		r, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{r}, rest...)
			return filepath.Join(parts...), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// isWithin reports whether path equals dir or is below it.
func isWithin(dir, path string) bool {
	dir = filepath.Clean(dir)
	path = filepath.Clean(path)
	if samePath(dir, path) {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return hasPathPrefix(path, dir)
}

// Environment policy. Only an exact list of harmless tuning variables is
// passed to the root Mihomo. Everything else is refused, in particular
// SAFE_PATHS / SKIP_SAFE_PATH_CHECK (they widen the paths Mihomo may read
// and write as root), every CLASH_* variable (post-up/down scripts run as
// root, controller/secret/config overrides), DYLD_*, LD_*, PATH, GODEBUG.
var allowedEnv = map[string]bool{
	"DISABLE_LOOPBACK_DETECTOR": true,
	"GOGC":                      true,
	"GOMEMLIMIT":                true,
}

// FilterEnv returns the subset of env the helper passes to Mihomo, or an
// error naming the first refused variable.
func FilterEnv(env []string) ([]string, error) {
	var out []string
	for _, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("环境变量格式错误: %q", kv)
		}
		if !envAllowed(key) {
			return nil, fmt.Errorf("权限组件不允许传递环境变量 %s", key)
		}
		out = append(out, kv)
	}
	return out, nil
}

func envAllowed(key string) bool { return allowedEnv[key] }

func sourceSHA256(path string) (string, error) {
	f, err := openSource(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, 256<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
