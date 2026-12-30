//go:build linux && !android

package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"lanflow/internal/i18n"
)

// execCommand runs a command and returns its combined output; tests replace it.
var execCommand = runAsked

// currentUID returns the uid passed to the helper; tests replace it.
var currentUID = os.Getuid

// installedHelperBin is the root-owned helper binary invoked by systemd.
const installedHelperBin = "/usr/local/libexec/lanflow-helper"

// verifyFailed is printed by verifiedExec when the copied helper does not match.
const verifyFailed = "权限组件程序校验失败，已拒绝以管理员身份运行"

func install(ctx context.Context, o InstallOptions) error {
	if err := checkOptions(o); err != nil {
		return err
	}
	if err := checkDowngrade(ctx, o.HelperBin); err != nil {
		return err
	}
	sum, err := helperDigest(o.HelperBin)
	if err != nil {
		return err
	}
	args, err := coreArgs("install", o)
	if err != nil {
		return err
	}
	if err := runPkexec(ctx, "/bin/sh", "-c", verifiedExec(o.HelperBin, sum, args)); err != nil {
		return err
	}
	return waitInstalled(ctx, 10*time.Second)
}

func userID() (string, error) { return strconv.Itoa(currentUID()), nil }

// runInstalledHelper runs the installed helper as root.
func runInstalledHelper(ctx context.Context, args []string) error {
	return runPkexec(ctx, append([]string{installedHelperBin}, args...)...)
}

func uninstall(ctx context.Context) error {
	bin, err := helperBinary()
	if err != nil {
		return err
	}
	if bin == installedHelperBin {
		if err := runPkexec(ctx, bin, "uninstall"); err != nil {
			return err
		}
	} else {
		sum, err := helperDigest(bin)
		if err != nil {
			return err
		}
		if err := runPkexec(ctx, "/bin/sh", "-c", verifiedExec(bin, sum, []string{"uninstall"})); err != nil {
			return err
		}
	}
	return waitUninstalled(ctx, uninstallWait)
}

func checkOptions(o InstallOptions) error {
	for _, p := range []struct{ name, path string }{
		{i18n.T("权限组件"), o.HelperBin},
		{i18n.T("Mihomo 内核"), o.CoreBin},
		{i18n.T("数据目录"), o.DataDir},
	} {
		if p.path == "" || !filepath.IsAbs(p.path) {
			return fmt.Errorf(i18n.T("%s路径必须是绝对路径: %q"), p.name, p.path)
		}
	}
	if fi, err := os.Stat(o.HelperBin); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf(i18n.T("找不到权限组件程序: %s"), o.HelperBin)
	}
	if fi, err := os.Stat(o.CoreBin); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf(i18n.T("找不到 Mihomo 内核: %s"), o.CoreBin)
	}
	if fi, err := os.Stat(o.DataDir); err != nil || !fi.IsDir() {
		return fmt.Errorf(i18n.T("数据目录不存在: %s"), o.DataDir)
	}
	return nil
}

// helperBinary locates a helper executable for uninstall: the installed copy
// if present, else the bundled copy next to the app executable.
func helperBinary() (string, error) {
	for _, fixed := range []string{installedHelperBin, "/usr/libexec/lanflow-helper"} {
		if fi, err := os.Stat(fixed); err == nil && fi.Mode().IsRegular() {
			return fixed, nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	for _, c := range []string{
		filepath.Join(filepath.Dir(exe), "lanflow-helper"),
		filepath.Join(filepath.Dir(exe), "..", "libexec", "lanflow-helper"),
	} {
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			return filepath.Clean(c), nil
		}
	}
	return "", errors.New(i18n.T("找不到权限组件程序，无法移除"))
}

// verifiedExec returns a /bin/sh script, run as root via pkexec, that copies
// src into a fresh root-owned 0700 temp directory, checks its SHA-256
// against sum with sha256sum, and only then runs the verified copy.
func verifiedExec(src, sum string, args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = shellQuote(a)
	}
	return strings.Join([]string{
		"set -e",
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin; export PATH",
		"umask 077",
		`d=$(mktemp -d /var/tmp/lanflow-helper.XXXXXX)`,
		`trap 'rm -rf "$d"' EXIT`,
		`cp -- ` + shellQuote(src) + ` "$d/lanflow-helper"`,
		`chmod 0700 "$d/lanflow-helper"`,
		`s=$(sha256sum "$d/lanflow-helper" | awk '{print $1}')`,
		`if [ "$s" != ` + shellQuote(sum) + ` ]; then echo ` + shellQuote(i18n.T(verifyFailed)) + ` >&2; exit 1; fi`,
		`"$d/lanflow-helper" ` + strings.Join(quoted, " "),
	}, "; ")
}

func runPkexec(ctx context.Context, args ...string) error {
	out, err := execCommand(ctx, "pkexec", args...)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || strings.Contains(err.Error(), "executable file not found") {
			return errors.New(i18n.T("没有找到 pkexec（polkit），无法请求管理员权限操作权限组件"))
		}
		msg := strings.TrimSpace(string(out))
		if isPkexecCanceled(err, msg) {
			return ErrCanceled
		}
		if killed(ctx, err) {
			return ctx.Err() // it was not root yet: the command never ran
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 127 {
			return errors.New(i18n.T("管理员授权失败，或当前桌面环境没有运行 polkit 认证代理（pkexec 退出码 127）"))
		}
		if msg == "" {
			msg = err.Error()
		}
		ran := errors.As(err, &ee) && ee.ExitCode() > 0 && ee.ExitCode() != 127 // not authorized
		err = fmt.Errorf(i18n.T("权限组件操作失败: %s"), helperOutput(msg))
		if ran {
			err = commandFailed{err}
		}
		return err
	}
	return nil
}

// isPkexecCanceled recognizes polkit dismissal / authorization refusal:
// pkexec exits with 126 when the user dismisses the authentication dialog
// and 127 when authentication fails or no authentication agent is available.
func isPkexecCanceled(err error, out string) bool {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 126 {
		return true
	}
	lower := strings.ToLower(out)
	if strings.Contains(lower, "request dismissed") || strings.Contains(out, "用户已取消") {
		return true
	}
	if errors.As(err, &ee) && ee.ExitCode() != 127 {
		// Real helper command exit codes (1..125) must not be mistaken
		// for a polkit dismissal even if output contains "dismissed".
		return false
	}
	return strings.Contains(lower, "dismissed")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
