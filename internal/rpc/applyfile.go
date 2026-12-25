package rpc

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// maxApplyFile is the largest lanflow.yaml an agent's ApplyConfigFile is
// checked for (app.ApplyConfigFile refuses larger ones as well).
const maxApplyFile = 8 << 20

// applyFileRefuses refuses an agent's ApplyConfigFile that PatchSettings
// would refuse: loading a lanflow.yaml is a settings write too, and the
// high-impact confirmation it gets must not open the settings no agent
// may change (patchLocked: the backup server, the report service, where
// the core comes from). A dry run only reads and stays allowed.
//
// A ctl away from a terminal (a script, an agent running `lanflow ctl`)
// is held to the sync folder like MCP (mcpRefuses): it would choose
// which local file Lanflow reads.
//
// While the sync file has a change waiting for the user's confirmation
// (ConfigSyncStatus.Pending), no agent loads the sync file itself: that
// would confirm the change, which only the window does (ConfirmSyncFile
// is LevelUI; specs/sync-integrity decision 12).
func (s *Server) applyFileRefuses(ss *session, name string, args []reflect.Value) error {
	if name == "ExportATrustConfig" {
		return exportPathRefuses(args)
	}
	if name != "ApplyConfigFile" || len(args) != 2 || args[0].Kind() != reflect.String || args[1].Kind() != reflect.Bool {
		return nil
	}
	path, dry := args[0].String(), args[1].Bool()
	st := s.o.API.ConfigSyncStatus()
	syncPath := st.Path
	id := ss.identity()
	ss.mu.Lock()
	interactive := ss.interactive
	ss.mu.Unlock()
	if id.Kind == KindCtl && !interactive && path != "" && !besideSyncFile(path, syncPath) {
		return denied("非交互的 lanflow ctl 只能加载同步目录里的配置文件：请把文件放在 lanflow.yaml 所在的目录，或在终端里运行 lanflow ctl config sync apply")
	}
	if dry {
		return nil
	}
	if strings.TrimSpace(path) == "" {
		path = syncPath
	}
	if st.Pending != nil && isSyncFile(path, syncPath) {
		return denied("同步文件有待确认的改动：只能在 Lanflow 窗口的「设置 › 同步 › 配置同步」中查看并加载")
	}
	locked, err := lockedInFile(path, s.o.API.Settings())
	if err != nil {
		return nil // app.ApplyConfigFile reports why the file cannot be read
	}
	if len(locked) > 0 {
		return denied("这份配置文件会修改 agent 不能修改的设置（%s）：请在 Lanflow 窗口中加载它", strings.Join(locked, ", "))
	}
	return nil
}

// isSyncFile reports whether path names the sync file syncFile, links
// followed (case-insensitively on Windows). An empty path is the sync
// file (ApplyConfigFile loads it then).
func isSyncFile(path, syncFile string) bool {
	if syncFile == "" {
		return false
	}
	if strings.TrimSpace(path) == "" {
		return true
	}
	resolve := func(p string) string {
		p = filepath.Clean(p)
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		// not there (yet): its folder, links followed
		if d, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
			return filepath.Join(d, filepath.Base(p))
		}
		return p
	}
	a, b := resolve(path), resolve(syncFile)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// lockedInFile lists the settings of patchLocked that loading the
// lanflow.yaml at path would change, computed the way the service plans
// the load (planDoc): the file's settings, this machine's local items
// kept, normalized.
func lockedInFile(path string, cur model.Settings) ([]string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, fmt.Errorf("no file")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxApplyFile {
		return nil, fmt.Errorf("too large")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := syncfile.Decode(data, app.DefaultSettings())
	if err != nil {
		return nil, err
	}
	cur = app.NormalizeSettings(cur) // as the service holds them
	next := app.NormalizeSettings(syncfile.KeepLocal(doc.Settings, cur))
	var out []string
	for _, p := range model.SettingsChanged(cur, next) {
		if pathIn(p, patchLocked) {
			out = append(out, p)
		}
	}
	return out, nil
}

// exportPathRefuses holds an agent's ExportATrustConfig to a YAML file:
// the agent names the path, and the export must not overwrite a file of
// another kind (a shell profile, a key). The service does not follow a
// symbolic link either (app.WriteATrustConfig).
func exportPathRefuses(args []reflect.Value) error {
	if len(args) != 1 || args[0].Kind() != reflect.String {
		return nil
	}
	switch strings.ToLower(filepath.Ext(args[0].String())) {
	case ".yaml", ".yml":
		return nil
	}
	return denied("agent 只能把 aTrust 配置导出为 .yaml 或 .yml 文件")
}
