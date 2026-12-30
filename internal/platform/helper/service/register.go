package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// registry is where Register writes; tests use a temporary directory.
type registry struct {
	configPath string
	coreBin    string // the core Install copies; the others are named after it
	// own hands a new file to root (unix); nil leaves it as created.
	own func(path string) error
}

// register adds the core of o to the installed helper's config, beside the
// one in use, and leaves the helper and what it runs alone: the helper reads
// the config again when it is asked to start a core (Policy.cores).
//
// The core passes the checks of an installation: the digest the app took
// before the prompt, a plain file, a copy in the directory only root/SYSTEM
// writes. Nothing else of the installation changes, so the helper that runs
// must be this very version, installed for the same user and data directory;
// any other has to be installed again.
//
// The config is replaced last and in one step. Whatever fails before leaves
// the registered cores as they were. A core that is registered already is
// only checked, and copied again when its copy is damaged.
//
// keep is the path of the registered core to keep beside the new one (the
// running one); without it the one registered last stays.
func (r registry) register(o InstallOptions, keep string, logf Logf) (err error) {
	if err := o.check(); err != nil {
		return err
	}
	dataDir, err := resolveDataDir(o.DataDir, o.UID)
	if err != nil {
		return err
	}
	cfg, err := LoadConfig(r.configPath)
	if err != nil {
		return fmt.Errorf("无法读取权限组件的配置，请重新安装权限组件: %w", err)
	}
	if !cfg.sameInstallation(Config{UID: o.UID, DataDir: dataDir, HelperVersion: o.Version}) {
		return errors.New("已安装的权限组件不是为当前用户和数据目录安装的同一版本，请重新安装权限组件")
	}

	src := filepath.Clean(o.CoreBin)
	dst := r.addedCore(o.CoreSHA256)
	tmp, sum, err := stageFile(src, filepath.Dir(r.coreBin), 0o755, o.CoreSHA256)
	if err != nil {
		return fmt.Errorf("复制 Mihomo 内核失败: %w", err)
	}
	defer os.Remove(tmp) // nothing once it is in place
	if err := r.handOver(tmp); err != nil {
		return err
	}
	fresh := true // dst is not a registered core's
	next := CoreFile{Path: dst, Source: src, SHA256: sum}
	var others []CoreFile
	for _, c := range cfg.Cores() {
		fresh = fresh && c.Path != dst
		if !strings.EqualFold(c.SHA256, sum) {
			others = append(others, c)
		} else if intact(c) {
			next.Path = c.Path
		}
	}
	if next.Path == dst && !intact(next) {
		if err := os.Rename(tmp, dst); err != nil {
			return fmt.Errorf("复制 Mihomo 内核失败: %w", err)
		}
	} else if next.Path != dst {
		// Reusing an intact copy: re-apply ownership/labels in case a previous
		// install or relabel left stale metadata.
		if err := r.handOver(next.Path); err != nil {
			return err
		}
	}

	cfg.Core, cfg.CoreSource, cfg.SHA256, cfg.Also = next.Path, next.Source, next.SHA256, kept(others, keep)
	if err := r.save(cfg); err != nil {
		if fresh {
			_ = os.Remove(dst)
		}
		return fmt.Errorf("写入配置失败: %w", err)
	}
	logf("registered %s (sha256 %s)", next.Path, next.SHA256)
	r.prune(cfg, logf)
	return nil
}

// kept are the cores that stay registered beside a new one.
func kept(cores []CoreFile, keep string) []CoreFile {
	var out []CoreFile
	for _, c := range cores {
		if !intact(c) {
			continue
		}
		if keep != "" && samePath(c.Path, filepath.Clean(keep)) {
			out = append([]CoreFile{c}, out...)
		} else {
			out = append(out, c)
		}
	}
	return out[:min(len(out), maxCores-1)]
}

// intact reports whether the copy of c is what was registered.
func intact(c CoreFile) bool {
	fi, err := os.Lstat(c.Path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	sum, err := FileSHA256(c.Path)
	return err == nil && strings.EqualFold(sum, c.SHA256)
}

func (r registry) handOver(path string) error {
	if r.own == nil {
		return nil
	}
	return r.own(path)
}

// save replaces the config in one step: the helper may read it at any time.
func (r registry) save(cfg Config) error {
	b, err := encodeConfig(cfg)
	if err != nil {
		return err
	}
	tmp, err := stageBytes(filepath.Dir(r.configPath), b, 0o644)
	if err != nil {
		return err
	}
	if err = r.handOver(tmp); err == nil {
		// Windows refuses while the helper has the file open.
		for range 20 {
			if err = os.Rename(tmp, r.configPath); err == nil {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	_ = os.Remove(tmp)
	return err
}

// addedCore is the path of a core with the digest sum: another content is
// another file, so that nothing replaces a core that runs.
func (r registry) addedCore(sum string) string {
	name, exe := strings.CutSuffix(r.coreBin, ".exe")
	name += "-" + strings.ToLower(sum)
	if exe {
		name += ".exe"
	}
	return name
}

// managed reports whether path is where a core of this helper is, registered
// or not. Also matches when the parent directory is reached via a symlink
// (e.g. /usr/local -> ../var/usrlocal on Fedora Atomic/Silverblue).
func (r registry) managed(path string) bool {
	if r.matchesCore(path, r.coreBin) {
		return true
	}
	if realDir, err := filepath.EvalSymlinks(filepath.Dir(r.coreBin)); err == nil && realDir != filepath.Dir(r.coreBin) {
		return r.matchesCore(path, filepath.Join(realDir, filepath.Base(r.coreBin)))
	}
	return false
}

func (r registry) matchesCore(path, baseCore string) bool {
	if path == baseCore {
		return true
	}
	sum := strings.TrimSuffix(path, ".exe")
	sum = sum[max(0, len(sum)-sha256.Size*2):]
	if !validSHA256(sum) {
		return false
	}
	name, exe := strings.CutSuffix(baseCore, ".exe")
	want := name + "-" + strings.ToLower(sum)
	if exe {
		want += ".exe"
	}
	return path == want
}

// prune removes the cores cfg does not name. One that still runs may stay
// (Windows) until the next time.
func (r registry) prune(cfg Config, logf Logf) {
	used := map[string]bool{}
	for _, c := range cfg.Cores() {
		used[c.Path] = true
	}
	dir := filepath.Dir(r.coreBin)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if used[p] || !r.managed(p) {
			continue
		}
		if err := os.Remove(p); err != nil {
			logf("remove %s: %v", p, err)
		}
	}
}
