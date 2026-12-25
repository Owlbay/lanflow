package sysproxy

//lint:file-ignore U1000 some of this file is used on Linux only.

// The XFCE system proxy backend. Uses xfconf-query (channel xfce4-proxy)
// when available and also mirrors to / falls back to GNOME gsettings
// (org.gnome.system.proxy) when installed, since Chromium, Firefox and
// GTK/GLib applications on XFCE read GNOME's proxy schema. Platform-
// independent so it can be unit tested on any host.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"lanflow/internal/i18n"
)

const (
	xfconfQuery = "xfconf-query"
	xfceChannel = "xfce4-proxy"
	xfceSaveOS  = "linux-xfce"

	xfcePropMode   = "/mode"
	xfcePropPAC    = "/autoconfig-url"
	xfcePropIgnore = "/ignore-hosts"
)

type xfceSaved struct {
	OS      string                `json:"os"`
	HasXf   bool                  `json:"hasXfconf,omitempty"`
	Mode    string                `json:"mode,omitempty"`
	PACURL  string                `json:"pac,omitempty"`
	Ignore  []string              `json:"ignore,omitempty"`
	Proxies map[string]gnomeProxy `json:"proxies,omitempty"`
	Gnome   *gnomeSaved           `json:"gnome,omitempty"`
}

func hasTool(look pathFinder, name string) bool {
	if look == nil {
		return false
	}
	_, err := look(name)
	return err == nil
}

func xfconfGetKey(ctx context.Context, run executor, prop string) (string, error) {
	out, err := run(ctx, xfconfQuery, "-c", xfceChannel, "-p", prop)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "does not exist") {
			return "", nil
		}
		if strings.Contains(msg, "executable file not found") {
			return "", errors.New(i18n.T("没有找到 xfconf-query：当前 XFCE 桌面缺少配置工具，请在应用或浏览器中手动填写代理地址"))
		}
		return "", err
	}
	return strings.TrimSpace(lastLine(out)), nil
}

func xfconfSetString(ctx context.Context, run executor, prop, val string) error {
	_, err := run(ctx, xfconfQuery, "-c", xfceChannel, "-p", prop, "-n", "-t", "string", "-s", val)
	if err != nil && strings.Contains(err.Error(), "executable file not found") {
		return errors.New(i18n.T("没有找到 xfconf-query：当前 XFCE 桌面缺少配置工具，请在应用或浏览器中手动填写代理地址"))
	}
	return err
}

func xfconfSetInt(ctx context.Context, run executor, prop string, val int) error {
	_, err := run(ctx, xfconfQuery, "-c", xfceChannel, "-p", prop, "-n", "-t", "int", "-s", strconv.Itoa(val))
	if err != nil && strings.Contains(err.Error(), "executable file not found") {
		return errors.New(i18n.T("没有找到 xfconf-query：当前 XFCE 桌面缺少配置工具，请在应用或浏览器中手动填写代理地址"))
	}
	return err
}

func xfconfSet(ctx context.Context, run executor, host string, port int, bypass []string) error {
	for _, p := range gnomeProxies {
		if err := xfconfSetString(ctx, run, "/"+p+"/host", host); err != nil {
			return err
		}
		if err := xfconfSetInt(ctx, run, "/"+p+"/port", port); err != nil {
			return err
		}
	}
	if err := xfconfSetString(ctx, run, xfcePropIgnore, strings.Join(gnomeBypass(bypass), ",")); err != nil {
		return err
	}
	return xfconfSetString(ctx, run, xfcePropMode, gnomeModeHand)
}

func xfconfClear(ctx context.Context, run executor) error {
	mode, err := xfconfGetKey(ctx, run, xfcePropMode)
	if err != nil {
		return err
	}
	if mode != gnomeModeHand {
		return nil
	}
	return xfconfSetString(ctx, run, xfcePropMode, gnomeModeNone)
}

func xfconfSetPAC(ctx context.Context, run executor, pacURL string) error {
	if pacURL == "" {
		mode, err := xfconfGetKey(ctx, run, xfcePropMode)
		if err != nil {
			return err
		}
		if mode != gnomeModeAuto {
			return nil
		}
		return xfconfSetString(ctx, run, xfcePropMode, gnomeModeNone)
	}
	if err := xfconfSetString(ctx, run, xfcePropPAC, pacURL); err != nil {
		return err
	}
	return xfconfSetString(ctx, run, xfcePropMode, gnomeModeAuto)
}

func xfconfReadProxy(ctx context.Context, run executor, proto string) (gnomeProxy, error) {
	h, err := xfconfGetKey(ctx, run, "/"+proto+"/host")
	if err != nil {
		return gnomeProxy{}, err
	}
	pv, err := xfconfGetKey(ctx, run, "/"+proto+"/port")
	if err != nil {
		return gnomeProxy{}, err
	}
	port, _ := strconv.Atoi(strings.TrimSpace(pv))
	return gnomeProxy{Host: h, Port: port}, nil
}

func xfconfGet(ctx context.Context, run executor) (State, error) {
	mode, err := xfconfGetKey(ctx, run, xfcePropMode)
	if err != nil {
		return State{}, err
	}
	var st State
	switch mode {
	case gnomeModeHand:
		for _, p := range gnomeProxies {
			pr, err := xfconfReadProxy(ctx, run, p)
			if err != nil {
				return State{}, err
			}
			if pr.Host != "" && pr.Port > 0 {
				st.Enabled, st.Host, st.Port = true, pr.Host, pr.Port
				break
			}
		}
		v, err := xfconfGetKey(ctx, run, xfcePropIgnore)
		if err != nil {
			return State{}, err
		}
		st.Bypass = parseKDENoProxy(v)
	case gnomeModeAuto:
		v, err := xfconfGetKey(ctx, run, xfcePropPAC)
		if err != nil {
			return State{}, err
		}
		st.PACURL = v
	}
	return st, nil
}

func xfconfRead(ctx context.Context, run executor) (xfceSaved, error) {
	s := xfceSaved{OS: xfceSaveOS, HasXf: true, Proxies: map[string]gnomeProxy{}}
	mode, err := xfconfGetKey(ctx, run, xfcePropMode)
	if err != nil {
		return s, err
	}
	if mode == "" {
		mode = gnomeModeNone
	}
	s.Mode = mode
	pac, err := xfconfGetKey(ctx, run, xfcePropPAC)
	if err != nil {
		return s, err
	}
	s.PACURL = pac
	ign, err := xfconfGetKey(ctx, run, xfcePropIgnore)
	if err != nil {
		return s, err
	}
	s.Ignore = parseKDENoProxy(ign)
	for _, p := range gnomeProxies {
		pr, err := xfconfReadProxy(ctx, run, p)
		if err != nil {
			return s, err
		}
		s.Proxies[p] = pr
	}
	return s, nil
}

func xfconfRestoreState(ctx context.Context, run executor, s xfceSaved) error {
	for _, p := range gnomeProxies {
		pr := s.Proxies[p]
		if err := xfconfSetString(ctx, run, "/"+p+"/host", pr.Host); err != nil {
			return err
		}
		if err := xfconfSetInt(ctx, run, "/"+p+"/port", pr.Port); err != nil {
			return err
		}
	}
	if err := xfconfSetString(ctx, run, xfcePropIgnore, strings.Join(s.Ignore, ",")); err != nil {
		return err
	}
	if err := xfconfSetString(ctx, run, xfcePropPAC, s.PACURL); err != nil {
		return err
	}
	mode := s.Mode
	switch mode {
	case gnomeModeNone, gnomeModeHand, gnomeModeAuto:
	default:
		mode = gnomeModeNone
	}
	return xfconfSetString(ctx, run, xfcePropMode, mode)
}

var errXFCEUnavailable = i18n.Error("没有找到 xfconf-query 或 gsettings：当前 XFCE 桌面不支持由 Lanflow 设置系统代理，请在应用或浏览器中手动填写代理地址")

func xfceSet(ctx context.Context, run executor, look pathFinder, host string, port int, bypass []string) error {
	if host == "" || port <= 0 || port > 65535 {
		return fmt.Errorf(i18n.T("代理地址无效：%s"), net.JoinHostPort(host, strconv.Itoa(port)))
	}
	xf, gs := hasTool(look, xfconfQuery), hasTool(look, gsettings)
	if !xf && !gs {
		return fmt.Errorf(i18n.T("设置系统代理失败：%w"), errXFCEUnavailable)
	}
	if xf {
		if err := xfconfSet(ctx, run, host, port, bypass); err != nil {
			return fmt.Errorf(i18n.T("设置系统代理失败：%w"), err)
		}
		if gs {
			// Best-effort mirror to GNOME gsettings so Chromium/Firefox/GLib
			// apps on XFCE pick up the proxy immediately.
			_ = gnomeSet(ctx, run, host, port, bypass)
		}
		return nil
	}
	return gnomeSet(ctx, run, host, port, bypass)
}

func xfceClear(ctx context.Context, run executor, look pathFinder) error {
	xf, gs := hasTool(look, xfconfQuery), hasTool(look, gsettings)
	if !xf && !gs {
		return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), errXFCEUnavailable)
	}
	if xf {
		if err := xfconfClear(ctx, run); err != nil {
			return fmt.Errorf(i18n.T("关闭系统代理失败：%w"), err)
		}
		if gs {
			_ = gnomeClear(ctx, run)
		}
		return nil
	}
	return gnomeClear(ctx, run)
}

func xfceSetPAC(ctx context.Context, run executor, look pathFinder, pacURL string) error {
	xf, gs := hasTool(look, xfconfQuery), hasTool(look, gsettings)
	if !xf && !gs {
		if pacURL == "" {
			return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), errXFCEUnavailable)
		}
		return fmt.Errorf(i18n.T("设置自动代理配置失败：%w"), errXFCEUnavailable)
	}
	if xf {
		if err := xfconfSetPAC(ctx, run, pacURL); err != nil {
			if pacURL == "" {
				return fmt.Errorf(i18n.T("关闭自动代理配置失败：%w"), err)
			}
			return fmt.Errorf(i18n.T("设置自动代理配置失败：%w"), err)
		}
		if gs {
			_ = gnomeSetPAC(ctx, run, pacURL)
		}
		return nil
	}
	return gnomeSetPAC(ctx, run, pacURL)
}

func xfceGet(ctx context.Context, run executor, look pathFinder) (State, error) {
	xf, gs := hasTool(look, xfconfQuery), hasTool(look, gsettings)
	if !xf && !gs {
		return State{}, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), errXFCEUnavailable)
	}
	if xf {
		st, err := xfconfGet(ctx, run)
		if err != nil {
			return State{}, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), err)
		}
		if !st.Enabled && st.PACURL == "" && gs {
			if gst, gerr := gnomeGet(ctx, run); gerr == nil && (gst.Enabled || gst.PACURL != "") {
				return gst, nil
			}
		}
		return st, nil
	}
	return gnomeGet(ctx, run)
}

func xfceSnapshot(ctx context.Context, run executor, look pathFinder) (Saved, error) {
	xf, gs := hasTool(look, xfconfQuery), hasTool(look, gsettings)
	if !xf && !gs {
		return nil, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), errXFCEUnavailable)
	}
	var saved xfceSaved
	if xf {
		var err error
		saved, err = xfconfRead(ctx, run)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), err)
		}
		if gs {
			if g, gerr := gnomeRead(ctx, run); gerr == nil {
				saved.Gnome = &g
			}
		}
		return json.Marshal(saved)
	}
	g, err := gnomeRead(ctx, run)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法读取系统代理设置：%w"), err)
	}
	saved = xfceSaved{OS: xfceSaveOS, Gnome: &g}
	return json.Marshal(saved)
}

func xfceRestore(ctx context.Context, run executor, look pathFinder, raw Saved) error {
	var s xfceSaved
	if err := json.Unmarshal(raw, &s); err != nil || s.OS != xfceSaveOS {
		return errors.New(i18n.T("系统代理快照无法识别"))
	}
	if !s.HasXf && s.Gnome == nil {
		return errors.New(i18n.T("系统代理快照无法识别"))
	}
	if s.HasXf {
		if !hasTool(look, xfconfQuery) {
			return fmt.Errorf(i18n.T("恢复系统代理失败：%w"), errXFCEUnavailable)
		}
		if err := xfconfRestoreState(ctx, run, s); err != nil {
			return fmt.Errorf(i18n.T("恢复系统代理失败：%w"), err)
		}
		if s.Gnome != nil && hasTool(look, gsettings) {
			if gb, err := json.Marshal(s.Gnome); err == nil {
				_ = gnomeRestore(ctx, run, gb)
			}
		}
		return nil
	}
	gb, err := json.Marshal(s.Gnome)
	if err != nil {
		return fmt.Errorf(i18n.T("恢复系统代理失败：%w"), err)
	}
	return gnomeRestore(ctx, run, gb)
}
