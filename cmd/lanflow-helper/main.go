// Command lanflow-helper is the privileged service that runs Mihomo for
// TUN mode. See internal/platform/helper for the contract.
//
// Usage:
//
//	lanflow-helper run                                     service entry (launchd / systemd / SCM)
//	lanflow-helper install --core <path> --core-sha256 <hex> --data-dir <dir> --uid <uid|sid> [--allow-downgrade]
//	lanflow-helper register --core <path> --core-sha256 <hex> --data-dir <dir> --uid <uid|sid> [--keep <path>]
//	lanflow-helper uninstall
//	lanflow-helper version
//
// register adds a core to the installed helper without restarting it. install,
// register and uninstall must run elevated; the app invokes them through
// osascript (macOS), pkexec (Linux), or ShellExecute "runas" (Windows). --core names a file
// the user can rewrite, so install and register only accept a copy with the digest
// the app took before asking for administrator rights (--core-sha256), and
// refuse to run without one.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"lanflow/internal/platform/helper/protocol"
	"lanflow/internal/platform/helper/service"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	ctx := context.Background()
	if os.Args[1] != "run" {
		// Lanflow may be gone, and with it who reads stderr: a line written
		// there must not kill what is replacing files as root.
		signal.Ignore(syscall.SIGPIPE)
	}
	var err error
	switch os.Args[1] {
	case "version", "-v", "--version":
		fmt.Printf("lanflow-helper %s (protocol %d)\n", version, protocol.Version)
		return
	case "run":
		if os.Getenv("GOMEMLIMIT") == "" && os.Getenv("GOGC") == "" {
			debug.SetMemoryLimit(16 << 20)
			debug.SetGCPercent(30)
		}
		logger, closeLog := openLogger(service.LogPath)
		defer closeLog()
		logger.Printf("lanflow-helper %s starting", version)
		err = service.Run(ctx, version, logger.Printf)
	case "install":
		var o service.InstallOptions
		if o, err = parseInstall(os.Args[2:], os.Stderr); err != nil {
			os.Exit(2)
		}
		logger, closeLog := openLogger(filepath.Join(service.LogDir, "install.log"))
		defer closeLog()
		logger.Printf("install %s core=%s sha256=%s dataDir=%s uid=%s", version, o.CoreBin, o.CoreSHA256, o.DataDir, o.UID)
		if err = service.Install(ctx, o, logger.Printf); err != nil {
			logger.Printf("install failed: %v", err)
		} else {
			logger.Printf("install ok")
		}
	case "register":
		o, keep, perr := parseRegister(os.Args[2:], os.Stderr)
		if perr != nil {
			os.Exit(2)
		}
		logger, closeLog := openLogger(filepath.Join(service.LogDir, "install.log"))
		defer closeLog()
		logger.Printf("register %s core=%s sha256=%s dataDir=%s uid=%s keep=%s", version, o.CoreBin, o.CoreSHA256, o.DataDir, o.UID, keep)
		if err = service.Register(ctx, o, keep, logger.Printf); err != nil {
			logger.Printf("register failed: %v", err)
		}
	case "uninstall":
		logger, closeLog := openLogger(filepath.Join(service.LogDir, "install.log"))
		logger.Printf("uninstall %s", version)
		if err = service.Uninstall(ctx, logger.Printf); err != nil {
			logger.Printf("uninstall failed: %v", err)
			closeLog()
		} else {
			logger.Printf("uninstall ok")
			// Close install.log before removing LogDir so Windows does not
			// fail RemoveDirectory with ERROR_DIR_NOT_EMPTY.
			closeLog()
			service.CleanupLogDir()
		}
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lanflow-helper:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: lanflow-helper run | install --core <path> --core-sha256 <hex> --data-dir <dir> --uid <uid> [--allow-downgrade] | register --core <path> --core-sha256 <hex> --data-dir <dir> --uid <uid> [--keep <path>] | uninstall | version")
}

// parseInstall reads the arguments of `lanflow-helper install`; flag
// errors go to errOut. Values are checked by service.Install.
func parseInstall(args []string, errOut io.Writer) (service.InstallOptions, error) {
	return parseCore("install", args, errOut, func(fs *flag.FlagSet, o *service.InstallOptions) {
		fs.BoolVar(&o.AllowDowngrade, "allow-downgrade", false, "replace a newer installed helper")
	})
}

// parseRegister is parseInstall for `lanflow-helper register`.
func parseRegister(args []string, errOut io.Writer) (o service.InstallOptions, keep string, err error) {
	o, err = parseCore("register", args, errOut, func(fs *flag.FlagSet, _ *service.InstallOptions) {
		fs.StringVar(&keep, "keep", "", "registered core to keep beside the new one")
	})
	return o, keep, err
}

// parseCore reads what install and register share, and what more adds.
func parseCore(name string, args []string, errOut io.Writer, more func(*flag.FlagSet, *service.InstallOptions)) (service.InstallOptions, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	var o service.InstallOptions
	more(fs, &o)
	fs.StringVar(&o.CoreBin, "core", "", "Mihomo binary to allow")
	fs.StringVar(&o.CoreSHA256, "core-sha256", "", "hex SHA-256 the copied Mihomo binary must have")
	fs.StringVar(&o.DataDir, "data-dir", "", "user's Lanflow data directory")
	fs.StringVar(&o.UID, "uid", "", "installing user's uid (macOS) or SID (Windows)")
	if err := fs.Parse(args); err != nil {
		return service.InstallOptions{}, err
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("unexpected argument %q", fs.Arg(0))
		fmt.Fprintln(errOut, err)
		return service.InstallOptions{}, err
	}
	o.Version = version
	return o, nil
}

// newLogger logs to stderr and to path.
func newLogger(path string) *log.Logger {
	l, _ := openLogger(path)
	return l
}

// openLogger logs to stderr and to path, returning a close function for the
// opened log file (if any). Under launchd stderr already is LogPath, so the
// file is skipped there to avoid duplicate lines; under the Windows SCM there
// is no console (stderr writes fail with ERROR_INVALID_HANDLE), so errors
// from a writer must not stop subsequent writers.
func openLogger(path string) (*log.Logger, func()) {
	noop := func() {}
	if fi, err := os.Stderr.Stat(); err == nil && fi.Mode().IsRegular() && path == service.LogPath {
		return log.New(os.Stderr, "", log.LstdFlags), noop
	}
	writers := []io.Writer{os.Stderr}
	// LogDir is created (or re-secured) for SYSTEM/root only, and the
	// file is opened without following links: install runs elevated, so a
	// log path redirected by an unprivileged user must not be written.
	if err := service.PrepareLogDir(); err != nil {
		fmt.Fprintln(os.Stderr, "lanflow-helper: log dir:", err)
	} else if f, err := service.OpenAdminLog(path); err == nil {
		writers = append(writers, f)
		return log.New(tolerantMultiWriter(writers...), "", log.LstdFlags), func() { _ = f.Close() }
	} else {
		fmt.Fprintln(os.Stderr, "lanflow-helper: log file:", err)
	}
	return log.New(tolerantMultiWriter(writers...), "", log.LstdFlags), noop
}

type tolerantWriter struct {
	writers []io.Writer
}

func tolerantMultiWriter(writers ...io.Writer) io.Writer {
	return tolerantWriter{writers: writers}
}

func (t tolerantWriter) Write(p []byte) (int, error) {
	for _, w := range t.writers {
		_, _ = w.Write(p)
	}
	return len(p), nil
}
