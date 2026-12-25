package sysproxy

//lint:file-ignore U1000 some of this file is used on Linux only.

// The KDE Plasma system proxy (~/.config/kioslaverc [Proxy Settings]),
// updated via kwriteconfig6/kwriteconfig5 and read via
// kreadconfig6/kreadconfig5, then announced over D-Bus
// (org.kde.KIO.Scheduler.reparseSlaveConfiguration). Platform-independent
// so it can be unit tested on any host; sysproxy_linux.go and
// snapshot_linux.go wire it to the system.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"lanflow/internal/i18n"
)

const (
	kdeConfigFile = "kioslaverc"
	kdeGroup      = "Proxy Settings"
	kdeSaveOS     = "linux-kde"

	kdeTypeNone   = "0"
	kdeTypeManual = "1"
	kdeTypePAC    = "2"
	kdeTypeWPAD   = "3"
	kdeTypeEnv    = "4"

	kdeKeyType      = "ProxyType"
	kdeKeyHTTP      = "httpProxy"
	kdeKeyHTTPS     = "httpsProxy"
	kdeKeySOCKS     = "socksProxy"
	kdeKeyNoProxy   = "NoProxyFor"
	kdeKeyPACScript = "Proxy Config Script"
)

// pathFinder resolves an executable name on PATH; tests replace it.
type pathFinder func(file string) (string, error)

// kdeSaved is the snapshot of kioslaverc [Proxy Settings].
type kdeSaved struct {
	OS         string `json:"os"`
	ProxyType  string `json:"proxyType"`
	HTTPProxy  string `json:"httpProxy,omitempty"`
	HTTPSProxy string `json:"httpsProxy,omitempty"`
	SOCKSProxy string `json:"socksProxy,omitempty"`
	NoProxyFor string `json:"noProxyFor,omitempty"`
	PACURL     string `json:"pac,omitempty"`
}

func kdePickTool(look pathFinder, candidates ...string) string {
	for _, name := range candidates {
		if _, err := look(name); err == nil {
			return name
		}
	}
	return ""
}

func kdeReadTool(look pathFinder) (string, error) {
	if tool := kdePickTool(look, "kreadconfig6", "kreadconfig5"); tool != "" {
		return tool, nil
	}
	return "", errors.New(i18n.T("没有找到 kreadconfig6/kreadconfig5：当前 KDE 桌面缺少配置工具，请在系统设置或浏览器中手动填写代理地址"))
}

func kdeWriteTool(look pathFinder) (string, error) {
	if tool := kdePickTool(look, "kwriteconfig6", "kwriteconfig5"); tool != "" {
		return tool, nil
	}
	return "", errors.New(i18n.T("没有找到 kwriteconfig6/kwriteconfig5：当前 KDE 桌面缺少配置工具，请在系统设置或浏览器中手动填写代理地址"))
}

func kdeReadKey(ctx context.Context, run executor, tool, key string) (string, error) {
	out, err := run(ctx, tool, "--file", kdeConfigFile, "--group", kdeGroup, "--key", key)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(lastLine(out)), nil
}

func kdeWriteKey(ctx context.Context, run executor, tool, key, val string) error {
	_, err := run(ctx, tool, "--file", kdeConfigFile, "--group", kdeGroup, "--key", key, val)
	return err
}

// kdeNotify tells running KIO workers to reload kioslaverc. Best-effort:
// missing dbus-send/qdbus or a headless session does not fail the write.
func kdeNotify(ctx context.Context, run executor, look pathFinder) {
	if tool := kdePickTool(look, "dbus-send"); tool != "" {
		_, _ = run(ctx, tool, "--type=signal", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:")
		return
	}
	if tool := kdePickTool(look, "qdbus6", "qdbus"); tool != "" {
		_, _ = run(ctx, tool, "org.kde.KIO.Scheduler", "/KIO/Scheduler", "org.kde.KIO.Scheduler.reparseSlaveConfiguration", "")
	}
}

func kdeBypass(bypass []string) []string {
	out := make([]string, 0, len(bypass))
	for _, b := range bypass {
		if b = strings.TrimSpace(b); b != "" && b != "<local>" {
			out = append(out, b)
		}
	}
	return out
}

func parseKDENoProxy(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parseKDEProxyURL parses a kioslaverc proxy entry, accepting both the
// standard URL form ("http://127.0.0.1:7890", "socks://[::1]:7890") and
// legacy space-separated form ("http://127.0.0.1 7890", "127.0.0.1 7890").
func parseKDEProxyURL(raw string) (string, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0
	}
	// Legacy KDE format: "http://host port" or "host port".
	if fields := strings.Fields(raw); len(fields) == 2 {
		if port, err := strconv.Atoi(fields[1]); err == nil && port > 0 && port <= 65535 {
			hostPart := fields[0]
			if strings.Contains(hostPart, "://") {
				if u, err := url.Parse(hostPart); err == nil && u.Hostname() != "" {
					return u.Hostname(), port
				}
			}
			hostPart = strings.Trim(hostPart, "[]")
			if hostPart != "" {
				return hostPart, port
			}
		}
	}
	toParse := raw
	if !strings.Contains(toParse, "://") {
		toParse = "http://" + toParse
	}
	u, err := url.Parse(toParse)
	if err != nil {
		return "", 0
	}
	host := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if host == "" || err != nil || port <= 0 || port > 65535 {
		return "", 0
	}
	return host, port
}

func kdeSet(ctx context.Context, run executor, look pathFinder, host string, port int, bypass []string) error {
	if host == "" || port <= 0 || port > 65535 {
		return fmt.Errorf(i18n.T("代理地址无效：%s"), net.JoinHostPort(host, strconv.Itoa(port)))
	}
	wtool, err := kdeWriteTool(look)
	if err != nil {
		return fmt.Errorf(i18n.T("设置系统代理失败：%w"), err)
	}
	hp := net.JoinHostPort(host, strconv.Itoa(port))
	writes := [][2]string{
		{kdeKeyHTTP, "http://" + hp},
		{kdeKeyHTTPS, "http://" + hp},
		{kdeKeySOCKS, "socks://" + hp},
		{kdeKeyNoProxy, strings.Join(kdeBypass(bypass), ",")},
		// ProxyType last so KIO sees the full configuration atomically.
		{kdeKeyType, kdeTypeManual},
	}
	for _, kv := range writes {
		if err := kdeWriteKey(ctx, run, wtool, kv[0], kv[1]); err != nil {
			return fmt.Errorf(i18n.T("设置系统代理失败：%w"), err)
		}
	}
	kdeNotify(ctx, run, look)
	return nil
}

func kdeClear(ctx context.Context, run executor, look pathFinder) error {
	rtool, err := kdeReadTool(look)
	if err != nil {
		return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), err)
	}
	pt, err := kdeReadKey(ctx, run, rtool, kdeKeyType)
	if err != nil {
		return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), err)
	}
	if pt != kdeTypeManual {
		return nil // off already, or PAC/WPAD/Env, which Clear leaves alone
	}
	wtool, err := kdeWriteTool(look)
	if err != nil {
		return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), err)
	}
	if err := kdeWriteKey(ctx, run, wtool, kdeKeyType, kdeTypeNone); err != nil {
		return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), err)
	}
	kdeNotify(ctx, run, look)
	return nil
}

func kdeSetPAC(ctx context.Context, run executor, look pathFinder, pacURL string) error {
	if pacURL == "" {
		rtool, err := kdeReadTool(look)
		if err != nil {
			return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), err)
		}
		pt, err := kdeReadKey(ctx, run, rtool, kdeKeyType)
		if err != nil {
			return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), err)
		}
		if pt != kdeTypePAC {
			return nil
		}
		wtool, err := kdeWriteTool(look)
		if err != nil {
			return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), err)
		}
		if err := kdeWriteKey(ctx, run, wtool, kdeKeyType, kdeTypeNone); err != nil {
			return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), err)
		}
		kdeNotify(ctx, run, look)
		return nil
	}
	wtool, err := kdeWriteTool(look)
	if err != nil {
		return fmt.Errorf(i18n.T("设置自动代理配置失败：%w"), err)
	}
	if err := kdeWriteKey(ctx, run, wtool, kdeKeyPACScript, pacURL); err != nil {
		return fmt.Errorf(i18n.T("设置自动代理配置失败：%w"), err)
	}
	if err := kdeWriteKey(ctx, run, wtool, kdeKeyType, kdeTypePAC); err != nil {
		return fmt.Errorf(i18n.T("设置自动代理配置失败：%w"), err)
	}
	kdeNotify(ctx, run, look)
	return nil
}

func kdeGet(ctx context.Context, run executor, look pathFinder) (State, error) {
	fail := func(err error) (State, error) {
		return State{}, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), err)
	}
	rtool, err := kdeReadTool(look)
	if err != nil {
		return fail(err)
	}
	pt, err := kdeReadKey(ctx, run, rtool, kdeKeyType)
	if err != nil {
		return fail(err)
	}
	var st State
	switch pt {
	case kdeTypeManual:
		for _, k := range []string{kdeKeyHTTP, kdeKeyHTTPS, kdeKeySOCKS} {
			v, err := kdeReadKey(ctx, run, rtool, k)
			if err != nil {
				return fail(err)
			}
			if h, p := parseKDEProxyURL(v); h != "" && p > 0 {
				st.Enabled, st.Host, st.Port = true, h, p
				break
			}
		}
		v, err := kdeReadKey(ctx, run, rtool, kdeKeyNoProxy)
		if err != nil {
			return fail(err)
		}
		st.Bypass = parseKDENoProxy(v)
	case kdeTypePAC:
		v, err := kdeReadKey(ctx, run, rtool, kdeKeyPACScript)
		if err != nil {
			return fail(err)
		}
		st.PACURL = v
	}
	return st, nil
}

func kdeRead(ctx context.Context, run executor, look pathFinder) (kdeSaved, error) {
	s := kdeSaved{OS: kdeSaveOS}
	rtool, err := kdeReadTool(look)
	if err != nil {
		return s, err
	}
	keys := []struct {
		key string
		dst *string
	}{
		{kdeKeyType, &s.ProxyType},
		{kdeKeyHTTP, &s.HTTPProxy},
		{kdeKeyHTTPS, &s.HTTPSProxy},
		{kdeKeySOCKS, &s.SOCKSProxy},
		{kdeKeyNoProxy, &s.NoProxyFor},
		{kdeKeyPACScript, &s.PACURL},
	}
	for _, it := range keys {
		v, err := kdeReadKey(ctx, run, rtool, it.key)
		if err != nil {
			return s, err
		}
		*it.dst = v
	}
	if s.ProxyType == "" {
		s.ProxyType = kdeTypeNone
	}
	return s, nil
}

func kdeSnapshot(ctx context.Context, run executor, look pathFinder) (Saved, error) {
	s, err := kdeRead(ctx, run, look)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), err)
	}
	return json.Marshal(s)
}

func kdeRestore(ctx context.Context, run executor, look pathFinder, saved Saved) error {
	var s kdeSaved
	if err := json.Unmarshal(saved, &s); err != nil || s.OS != kdeSaveOS {
		return errors.New(i18n.T("系统代理快照无法识别"))
	}
	fail := func(err error) error { return fmt.Errorf(i18n.T("恢复系统代理失败：%w"), err) }
	wtool, err := kdeWriteTool(look)
	if err != nil {
		return fail(err)
	}
	pt := s.ProxyType
	switch pt {
	case kdeTypeNone, kdeTypeManual, kdeTypePAC, kdeTypeWPAD, kdeTypeEnv:
	default:
		pt = kdeTypeNone
	}
	writes := [][2]string{
		{kdeKeyHTTP, s.HTTPProxy},
		{kdeKeyHTTPS, s.HTTPSProxy},
		{kdeKeySOCKS, s.SOCKSProxy},
		{kdeKeyNoProxy, s.NoProxyFor},
		{kdeKeyPACScript, s.PACURL},
		{kdeKeyType, pt},
	}
	for _, kv := range writes {
		if err := kdeWriteKey(ctx, run, wtool, kv[0], kv[1]); err != nil {
			return fail(err)
		}
	}
	kdeNotify(ctx, run, look)
	return nil
}
