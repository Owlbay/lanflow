package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/view/env"
)

// 缓存 row of 设置 › 数据: the sizes of what Lanflow caches on disk (proxy
// group and application icons, the core's release lists and cache.db,
// rotated logs) and 「清理缓存」. A backend offers it through an optional
// interface (app.Service does); without it the row is not shown.

// cacheAPI is the optional service side of the row.
type cacheAPI interface {
	CacheUsage() []app.CacheItem
	CleanCaches() (freed int64, err error)
}

// cacheState is the row's state, UI thread only. The sizes are read off
// the UI thread (the listing walks the cache directories), once each
// time the row comes into view (loaded is cleared when the tab or the
// page is left) and again after a cleaning; there is no polling.
type cacheState struct {
	items   []app.CacheItem
	lang    string // that their names are in
	loaded  bool   // items are as of this showing of the row
	loading bool
	busy    bool // 清理缓存 runs
}

// loadCaches reads the sizes in the background.
func (p *Page) loadCaches(api cacheAPI) {
	cs := &p.caches
	if cs.loading {
		return
	}
	cs.loading = true
	lang := i18n.Lang()
	var items []app.CacheItem
	p.e.Then(func() error {
		items = api.CacheUsage()
		if items == nil {
			items = []app.CacheItem{}
		}
		return nil
	}, func(error) {
		cs.items, cs.lang, cs.loaded, cs.loading = items, lang, true, false
	})
}

// Hidden is called by the shell when the page goes out of sight: the
// cache sizes are read again when it shows next, and closed modal/preview
// buffers are released.
func (p *Page) Hidden() {
	p.caches.loaded = false
	if !p.rt.open {
		p.rt.lines = nil
	}
	if !p.ov.open {
		p.ov.state, p.ov.diff, p.ov.saved = nil, nil, ""
	}
	p.menuBar.mu.Lock()
	p.menuBar.key, p.menuBar.src, p.menuBar.w = "", nil, 0
	p.menuBar.mu.Unlock()
	if p.f2.wifi != nil && !p.f2.wifi.open {
		p.f2.wifi = nil // 添加规则… does not open its form over another page
	}
	p.clearAndroidAppIcons()
}

// cacheRow draws the row.
func (p *Page) cacheRow(c *ui.Context) {
	api, ok := p.e.API.(cacheAPI)
	if !ok {
		return
	}
	e := p.e
	cs := &p.caches
	if cs.lang != i18n.Lang() {
		cs.items, cs.loaded = nil, false
	}
	if !cs.loaded && !cs.busy {
		p.loadCaches(api)
	}
	desc := cacheSummary(cs.items, env.FormOf(c) == env.FormPhone)
	if cs.items == nil {
		desc = i18n.T("正在读取…")
	}
	e.Kit.Row(c, i18n.T("缓存"), desc, func() {
		env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("清理缓存"), Disabled: cs.busy || cs.items == nil,
			OnClick: func() { p.cleanCaches(api) }})
	})
}

// cleanCaches runs 清理缓存 off the UI thread and toasts what it freed.
func (p *Page) cleanCaches(api cacheAPI) {
	e := p.e
	cs := &p.caches
	cs.busy = true
	away := p.away()
	var freed int64
	e.Then(func() (err error) {
		freed, err = api.CleanCaches()
		return err
	}, func(err error) {
		cs.busy, cs.loaded = false, false // read again: the sizes changed
		if err != nil {
			e.Failed(i18n.T("缓存没有清理"), err)
			return
		}
		switch {
		case freed == 0: // the row stays as it was
			e.Toast(i18n.T("没有可清理的缓存"), false)
		case away(): // else the row tells what is left
			e.Toast(i18n.Tf("已清理 %s", env.FmtBytes(freed)), false)
		}
	})
}

// cacheSummary is the row's description: each cache with a size, then
// the total, e.g. 「图标 1.2 MB · 内核缓存 128.0 KB · 共 1.3 MB」, or the total
// alone, for a phone, where the caches would take several lines.
func cacheSummary(items []app.CacheItem, brief bool) string {
	var parts []string
	var total int64
	for _, it := range items {
		total += it.Bytes
		if it.Bytes > 0 {
			parts = append(parts, it.Name+" "+env.FmtBytes(it.Bytes))
		}
	}
	if total == 0 {
		return i18n.T("没有可清理的缓存")
	}
	all := i18n.Tf("共 %s", env.FmtBytes(total))
	if brief {
		return all
	}
	parts = append(parts, all)
	return strings.Join(parts, " · ")
}
