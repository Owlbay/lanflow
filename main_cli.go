package main

import (
	"context"
	"time"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/ctl"
	"lanflow/internal/mcp"
	"lanflow/internal/rpc"
)

// runSubcommand handles `lanflow ctl …` and `lanflow mcp`: clients of the
// running app's local interface (internal/rpc), started from a terminal
// or by an agent; `lanflow capture-agent`, the decryption process the
// window starts (main_capture.go); and the internal `__proxy-guard` watcher
// on Windows. They never open a window or take the single-instance lock.
// ok is false for a normal launch.
func runSubcommand(args []string) (code int, ok bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "ctl":
		attachParentConsole()
		return ctl.Main(args[1:], ctl.Env{Version: mygo.App.Version()}), true
	case "mcp":
		return mcp.Main(mygo.App.Version()), true
	case "capture-agent":
		return captureAgentMain(), true // main_capture.go
	case app.ProxyGuardSubcommand:
		return app.RunProxyGuard(args[1:], func(dataDir string) bool {
			c, err := rpc.Dial(context.Background(), rpc.DialOptions{
				DataDir: dataDir,
				Client:  rpc.KindCtl,
				Timeout: 500 * time.Millisecond,
			})
			if err != nil {
				return false
			}
			_ = c.Close()
			return true
		}), true
	}
	return 0, false
}
