// Importing from outside the window: lanflow:// and clash:// links, and
// YAML files dropped on it.

package view

import (
	"log"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
	"lanflow/internal/view/subs"
)

// OpenImportLink shows the window and opens the import-from-link dialog
// with rawURL prefilled; nothing is imported until the user confirms.
// It accepts the app's own deep links and the Clash convention:
//
//	lanflow://import?url=<subscription>&name=<name>
//	clash://install-config?url=<subscription>&name=<name>
//
// Anything else is ignored. It is safe from any goroutine.
func (s *Shell) OpenImportLink(rawURL string) {
	target, name, ok := ParseImportLink(rawURL)
	if !ok {
		log.Printf("lanflow: ignoring link %q", rawURL)
		return
	}
	s.post(func() { s.navigate(env.Subs, env.ImportURLArg(target, name)) })
	s.ShowWindow()
}

// ParseImportLink extracts the subscription URL (http/https) and optional
// name from a lanflow:// or clash:// link.
func ParseImportLink(rawURL string) (target, name string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "lanflow":
		if h := strings.ToLower(u.Host + u.Path); h != "import" && h != "import/" && h != "install-config" && h != "install-config/" {
			return "", "", false
		}
	case "clash", "clashmeta", "mihomo":
		if h := strings.ToLower(u.Host + u.Path); h != "install-config" && h != "install-config/" {
			return "", "", false
		}
	default:
		return "", "", false
	}
	q := u.Query()
	target = strings.TrimSpace(q.Get("url"))
	t, err := url.Parse(target)
	if err != nil || (t.Scheme != "http" && t.Scheme != "https") || t.Host == "" {
		return "", "", false
	}
	return target, strings.TrimSpace(q.Get("name")), true
}

// dropOverlay highlights the window while YAML files are dragged over it.
func (s *Shell) dropOverlay(c *ui.Context) {
	k := env.Tokens(c)
	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Left(12).Top(12).Right(12).Bottom(12).Center().Gap(6).Radius(env.Sizes(c).CardRadius).
			Border(2, k.Accent).BorderStyle(ui.BorderDashed).Background(k.Bg.Alpha(env.FadeDrop)).PassThrough().Children(func() {
			ui.Box(c).TextColor(k.AccentText).Children(func() { s.env.Kit.Icon(c, "down", 28) })
			env.Text(c, env.TextSection, i18n.T("松开以导入"))
			env.Text(c, env.TextCaption, i18n.T("支持 .yaml / .yml 文件")).TextColor(k.Muted)
		})
	})
}

// importFiles imports dropped YAML files as subscriptions.
func (s *Shell) importFiles(paths []string) {
	var yaml []string
	for _, p := range paths {
		switch strings.ToLower(filepath.Ext(p)) {
		case ".yaml", ".yml":
			yaml = append(yaml, p)
		}
	}
	if len(yaml) == 0 {
		s.toast(env.Note{Level: env.Attention, Title: i18n.T("文件没有导入"), Detail: i18n.T("只能导入 .yaml / .yml 配置文件")})
		return
	}
	// Without a subscription yet, the first dropped file becomes the
	// current one and, but on a phone, starts the core, like the other import paths
	// (docs/design.md §8.1: Toast「已导入并启动」).
	none := !s.api.Status().HasSubscriptions
	s.navigate(env.Subs, "")
	s.env.FlushUndo()
	for i, path := range yaml {
		var r subs.Imported
		s.env.WithKey(env.KeyWork{Do: func() (err error) {
			r, err = subs.ImportFile(s.env, path, none && i == 0)
			return err
		}, Refused: func(err error, again func()) { s.env.NoteRefused("import:"+path, err, again) }, Done: func(err error) { subs.ToastFile(s.env, path, r, err, s.Page() == env.Subs) }})
	}
}
