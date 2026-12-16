package rpc

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
func (s *Server) applyFileRefuses(ss *session, name string, args []reflect.Value) error {
	if name == "ExportATrustConfig" {
		return exportPathRefuses(args)
	}
	if name != "ApplyConfigFile" || len(args) != 2 || args[0].Kind() != reflect.String || args[1].Kind() != reflect.Bool {
		return nil
	}
	path, dry := args[0].String(), args[1].Bool()
	syncPath := s.o.API.ConfigSyncStatus().Path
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
	locked, err := lockedInFile(path, s.o.API.Settings())
	if err != nil {
		return nil // app.ApplyConfigFile reports why the file cannot be read
	}
	if len(locked) > 0 {
		return denied("这份配置文件会修改 agent 不能修改的设置（%s）：请在澜流窗口中加载它", strings.Join(locked, ", "))
	}
	return nil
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
