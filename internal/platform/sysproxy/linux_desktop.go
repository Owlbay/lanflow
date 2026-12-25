package sysproxy

//lint:file-ignore U1000 some of this file is used on Linux only.

// Linux desktop environment detection and dispatch across GNOME/Cinnamon/
// MATE/Budgie (gsettings), KDE Plasma (kwriteconfig/kreadconfig + D-Bus)
// and XFCE (xfconf-query with GNOME gsettings fallback).

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"lanflow/internal/i18n"
)

type linuxDesktop int

const (
	desktopGNOME linuxDesktop = iota
	desktopKDE
	desktopXFCE
)

// detectLinuxDesktop chooses the Linux system proxy backend from
// XDG_CURRENT_DESKTOP and DESKTOP_SESSION. Unknown or empty desktop
// environments default to GNOME gsettings, which Chromium, Firefox and
// GLib-based apps read across Linux desktops.
func detectLinuxDesktop(xdgCurrent, desktopSession string) linuxDesktop {
	for _, raw := range []string{xdgCurrent, desktopSession} {
		for _, tok := range strings.Split(raw, ":") {
			t := strings.ToLower(strings.TrimSpace(tok))
			if t == "" {
				continue
			}
			switch {
			case t == "kde" || t == "plasma" || strings.Contains(t, "kde") || strings.Contains(t, "plasma"):
				return desktopKDE
			case t == "xfce" || t == "xubuntu" || strings.Contains(t, "xfce"):
				return desktopXFCE
			case t == "gnome" || t == "cinnamon" || t == "x-cinnamon" || t == "mate" || t == "budgie" || t == "unity" || t == "pantheon" || t == "pop":
				return desktopGNOME
			}
		}
	}
	return desktopGNOME
}

func currentLinuxDesktop() linuxDesktop {
	return detectLinuxDesktop(os.Getenv("XDG_CURRENT_DESKTOP"), os.Getenv("DESKTOP_SESSION"))
}

func linuxSet(ctx context.Context, desktop linuxDesktop, run executor, look pathFinder, host string, port int, bypass []string) error {
	switch desktop {
	case desktopKDE:
		return kdeSet(ctx, run, look, host, port, bypass)
	case desktopXFCE:
		return xfceSet(ctx, run, look, host, port, bypass)
	default:
		return gnomeSet(ctx, run, host, port, bypass)
	}
}

func linuxClear(ctx context.Context, desktop linuxDesktop, run executor, look pathFinder) error {
	switch desktop {
	case desktopKDE:
		return kdeClear(ctx, run, look)
	case desktopXFCE:
		return xfceClear(ctx, run, look)
	default:
		return gnomeClear(ctx, run)
	}
}

func linuxSetPAC(ctx context.Context, desktop linuxDesktop, run executor, look pathFinder, pacURL string) error {
	switch desktop {
	case desktopKDE:
		return kdeSetPAC(ctx, run, look, pacURL)
	case desktopXFCE:
		return xfceSetPAC(ctx, run, look, pacURL)
	default:
		return gnomeSetPAC(ctx, run, pacURL)
	}
}

func linuxGet(ctx context.Context, desktop linuxDesktop, run executor, look pathFinder) (State, error) {
	switch desktop {
	case desktopKDE:
		return kdeGet(ctx, run, look)
	case desktopXFCE:
		return xfceGet(ctx, run, look)
	default:
		return gnomeGet(ctx, run)
	}
}

func linuxSnapshot(ctx context.Context, desktop linuxDesktop, run executor, look pathFinder) (Saved, error) {
	switch desktop {
	case desktopKDE:
		return kdeSnapshot(ctx, run, look)
	case desktopXFCE:
		return xfceSnapshot(ctx, run, look)
	default:
		return gnomeSnapshot(ctx, run)
	}
}

// linuxRestore dispatches based on the snapshot's recorded "os" tag so
// restoring still targets the backend that produced the snapshot.
func linuxRestore(ctx context.Context, run executor, look pathFinder, saved Saved) error {
	var header struct {
		OS string `json:"os"`
	}
	if err := json.Unmarshal(saved, &header); err != nil {
		return errors.New(i18n.T("系统代理快照无法识别"))
	}
	switch header.OS {
	case gnomeSaveOS:
		return gnomeRestore(ctx, run, saved)
	case kdeSaveOS:
		return kdeRestore(ctx, run, look, saved)
	case xfceSaveOS:
		return xfceRestore(ctx, run, look, saved)
	default:
		return errors.New(i18n.T("系统代理快照无法识别"))
	}
}
