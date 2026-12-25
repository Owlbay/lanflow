// Package i18n is the message catalog of Lanflow (docs/design.md §5.8
// 「语言」). The source language is Simplified Chinese: a message's key is
// its Chinese text, so call sites stay readable, and the files en_*.go,
// ja_*.go and ko_*.go map each key to a translation. T looks a key up in
// the language the whole process shows, which the service sets from
// Settings.Language (and the shell follows), so the view, the tray and the
// service's own error and notice texts switch together, without a restart.
//
//	ui.Text(c, i18n.T("代理端口"))
//	fmt.Errorf(i18n.T("端口 %d 已被占用"), port)   // or i18n.Tf
//
// Names from data (proxies, groups, subscriptions, rule payloads, the
// core's log lines, YAML) are never translated.
package i18n

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Language codes as Settings.Language stores them.
const (
	ZH = "zh"
	EN = "en"
	JA = "ja"
	KO = "ko"
)

// Languages lists the codes the app ships, source language first.
var Languages = []string{ZH, EN}

// pending lists the languages being translated: SetLang shows them, but
// they are not in Languages, so the app neither offers nor picks them, and
// the catalog test lets keys be missing. A finished one moves to Languages.
var pending = []string{JA, KO}

// catalog is one language: its names and its table. The files <code>_*.go
// register lazy loaders, so a process fills only the tables of the
// languages it shows; one in Chinese (the command line, the background
// service) fills none.
type catalog struct {
	code     string
	tag      string   // BCP 47, for MyGo
	autonym  string   // the language's name in itself
	fallback *catalog // says the keys this one lacks; nil: the Chinese key

	loaders []func() map[string]string
	once    sync.Once
	entries map[string]string // Chinese key to translation

	wireLoaders   []func() map[string]string // message.go
	wireOnce      sync.Once
	wireTemplates []template
	messages      messageCache
}

var (
	english  = &catalog{code: EN, tag: "en", autonym: "English"}
	catalogs = []*catalog{
		{code: ZH, tag: "zh-Hans", autonym: "简体中文"},
		english,
		{code: JA, tag: "ja", autonym: "日本語", fallback: english},
		{code: KO, tag: "ko", autonym: "한국어", fallback: english},
	}
)

// current is the language the process shows; nil means ZH.
var current atomic.Pointer[catalog]

func active() *catalog {
	if c := current.Load(); c != nil {
		return c
	}
	return catalogs[0]
}

// catalogOf returns the catalog of lang, any tag Normalize understands.
func catalogOf(lang string) *catalog {
	lang = Normalize(lang)
	for _, c := range catalogs {
		if c.code == lang {
			return c
		}
	}
	return catalogs[0]
}

// register adds a table of translations to lang (JA, KO).
func register(lang string, fn func() map[string]string) {
	c := catalogOf(lang)
	c.loaders = append(c.loaders, fn)
}

func registerEN(fn func() map[string]string) { register(EN, fn) }

// table returns the language's own entries, filled on first use.
func (c *catalog) table() map[string]string {
	c.once.Do(func() {
		if len(c.loaders) == 0 {
			return
		}
		c.entries = make(map[string]string, 2600)
		for _, fn := range c.loaders {
			for k, v := range fn() {
				c.entries[k] = v
			}
		}
		c.loaders = nil
	})
	return c.entries
}

// find returns the translation of the first of keys that has one, asking
// the fallback only when the language has none of them.
func (c *catalog) find(keys ...string) (string, bool) {
	for ; c != nil; c = c.fallback {
		table := c.table()
		for _, k := range keys {
			if s, ok := table[k]; ok {
				return s, true
			}
		}
	}
	return "", false
}

// text is T in the language c.
func (c *catalog) text(key string) string {
	if s, ok := c.find(key); ok {
		return s
	}
	key, _, _ = strings.Cut(key, "|")
	return key
}

// Lang returns the language the process shows: ZH, EN, JA or KO.
func Lang() string { return active().code }

// SetLang makes T say lang (a code, or any tag Normalize understands;
// anything else means ZH). It is safe from any goroutine; a view built
// afterwards shows the new language.
func SetLang(lang string) { current.Store(catalogOf(lang)) }

// match finds the code of a language tag: "en", "en-US" and "en_US" are EN.
func match(tag string) (code string, ok bool) {
	l := strings.ToLower(strings.TrimSpace(tag))
	for _, c := range catalogs {
		if l == c.code || strings.HasPrefix(l, c.code+"-") || strings.HasPrefix(l, c.code+"_") {
			return c.code, true
		}
	}
	return "", false
}

// Normalize maps a language tag or code to a code: "en", "en-US" and
// "English" are EN, "ja-JP" is JA, "ko-KR" is KO; "zh", "zh-Hans-CN" and
// anything unknown are ZH.
func Normalize(lang string) string {
	if code, ok := match(lang); ok {
		return code
	}
	if strings.EqualFold(strings.TrimSpace(lang), "english") {
		return EN
	}
	return ZH
}

// FromSystem picks the language of a first run from the user's preferred
// languages, most preferred first (mygo.App.PreferredLanguages): the first
// one when the app ships it (zh, zh-Hans-CN and zh-TW are all ZH), else
// English. An empty list, a system that tells nothing, keeps ZH.
func FromSystem(preferred []string) string {
	if len(preferred) == 0 {
		return ZH
	}
	if code, ok := match(preferred[0]); ok && slices.Contains(Languages, code) {
		return code
	}
	return EN
}

// Tag returns the BCP 47 tag MyGo knows a language by, for
// mygo.App.SetLocale: "zh-Hans", "en", "ja" or "ko".
func Tag(lang string) string { return catalogOf(lang).tag }

// Autonym names a language in itself, for the language selector.
func Autonym(lang string) string { return catalogOf(lang).autonym }

// T returns key in the language the process shows. A key without an entry
// is said in English, and without an English one it is returned as is (the
// Chinese source), so a missing translation shows text rather than
// nothing; the catalog test keeps the tables complete.
//
// A key may carry a context after a "|", as "规则|页" for the page named
// 规则 where the bare word also names a table column: the Chinese shown
// is the part before the "|", the translation is looked up by the whole
// key, so one Chinese word can have two translations.
func T(key string) string { return active().text(key) }

// In is T in the language lang, whatever the process shows: for text that
// is written once and kept, as the group names of a generated profile.
func In(lang, key string) string { return catalogOf(lang).text(key) }

// Tf is fmt.Sprintf(T(key), args...): the translated text is the format.
func Tf(key string, args ...any) string {
	return fmt.Sprintf(T(key), args...)
}

// PluralOne is the context that marks the English text of a counted
// message for a count of one (Tn).
const PluralOne = "|one"

// Tn is Tf for a message that counts n things, where English tells one
// from several: with n == 1 it says the entry of key+"|one" ("%d 个连接|one":
// "%d connection"), if there is one, else the entry of key ("%d
// connections"), which also says zero. Chinese, Japanese and Korean have the
// one form, key. n is only the count; args are the format's arguments as for
// Tf.
//
//	i18n.Tn(n, "%d 个连接", n)
func Tn(n int, key string, args ...any) string {
	if n == 1 {
		if s, ok := active().find(key+PluralOne, key); ok {
			return fmt.Sprintf(s, args...)
		}
	}
	return Tf(key, args...)
}

// Options translates keys for a Select or Segmented control; KeyOf maps
// the chosen option back.
func Options(keys ...string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = T(k)
	}
	return out
}

// KeyOf returns the key of keys whose translation is value, or value
// itself when none matches (a key stored before a language change).
func KeyOf(value string, keys []string) string {
	for _, k := range keys {
		if T(k) == value || k == value {
			return k
		}
	}
	return value
}

// lazyError is an error whose text is translated when it is read, so a
// package-level sentinel (var ErrX = i18n.Error("…")) speaks the language
// of the moment, not of init time. Two sentinels of the same text are
// equal, as errors.Is expects.
type lazyError string

func (e lazyError) Error() string { return T(string(e)) }

// Error returns a sentinel error whose Error() is T(key).
func Error(key string) error { return lazyError(key) }

// Has reports whether key has an English entry (tests).
func Has(key string) bool { _, ok := english.table()[key]; return ok }

// Keys returns every key of the English table (tests).
func Keys() []string { return slices.Collect(maps.Keys(english.table())) }

// Both returns the Chinese text of key and its text in the language shown
// (in English when that is Chinese), space-separated, so that a search
// matches it in either language (the global search, view/palette.go).
func Both(key string) string {
	c := active()
	if c.code == ZH {
		c = english
	}
	zh, _, _ := strings.Cut(key, "|")
	if s := c.text(key); s != zh {
		return zh + " " + s
	}
	return zh
}
