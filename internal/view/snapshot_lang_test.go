package view

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/profile"
)

// translations are the languages the interface is translated into.
var translations = i18n.Languages[1:]

// TestSnapshotsTranslated goes through the snapshots of each form in each
// language but Chinese and draws no picture, so that it runs by default: a text
// left in Chinese fails, and so does a word of the app that is cut short on a
// phone 360 wide or in the smallest window of the desktop. TestSnapshots and the
// like look for Chinese too, with LANFLOW_SNAP_LANG=en, ja or ko.
func TestSnapshotsTranslated(t *testing.T) {
	if raceEnabled {
		t.Skip("hundreds of windows, one after the other")
	}
	// macOS and Windows already verify every translated snapshot; Linux ran
	// under -race previously and skipped this sweep (set LANFLOW_SNAP_LANG to
	// run it on Linux explicitly).
	if runtime.GOOS == "linux" && os.Getenv("LANFLOW_SNAP_LANG") == "" {
		t.Skip("translated snapshot sweep runs on macOS and Windows")
	}
	for _, lang := range translations {
		t.Run(lang, func(t *testing.T) { snapshotsTranslated(t, lang) })
	}
}

func snapshotsTranslated(t *testing.T, lang string) {
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	tablet := slices.DeleteFunc(slices.Clone(snapshots), func(sh snapshot) bool { return sh.desktop })
	for _, form := range []struct {
		name string
		look mobile.Look
		list []snapshot
		w, h int
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", mobile.Automatic, snapshots, MinWidth, MinHeight, newSketch},
		{"tablet", mobile.Cupertino, tablet, 1180, 820, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) }},
		{"phone", mobile.Material, slices.Concat(phoneSnapshots, moreSnapshots), 360, 780, newPhoneSketch},
	} {
		for _, sh := range form.list {
			t.Run(form.name+"/"+sh.name, func(t *testing.T) {
				mobile.SetLook(form.look)
				i18n.SetLang(lang)
				api, s, tt := form.open(t)
				speak(t, api, lang)
				tt.SetSize(form.w, form.h)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
				}
				tt.Frame()
				noChinese(t, tt, lang)
				wordsWhole(t, tt)
			})
		}
	}
}

// wordsWhole fails where the window cuts short a text that is one of the app's as
// it stands: a button, a title, a label. One with data in it may be cut.
func wordsWhole(t *testing.T, tt *ui.Tester) {
	t.Helper()
	own := map[string]bool{}
	for _, key := range i18n.Keys() {
		own[i18n.T(key)] = true
	}
	delete(own, "Telegram") // in the sample data it is the app
	delete(own, "香港 01")    // and this a node, whose name may lose its middle
	for _, e := range layoutOf(tt) {
		if e.cut && own[e.text] && !inNote(e) {
			t.Errorf("%v is cut short", e)
		}
	}
}

var han = regexp.MustCompile(`\p{Han}+`)

// noChinese fails where the window has Chinese, for the eyes or for a screen
// reader, that is not from the sample data; it does nothing where lang is
// Chinese or not given.
func noChinese(t *testing.T, tt *ui.Tester, lang string) {
	t.Helper()
	if !slices.Contains(translations, lang) {
		return
	}
	if now := i18n.Lang(); now != lang {
		t.Errorf("the language is %q by now", now)
	}
	for _, found := range strayHan(t, tt) {
		t.Error("Chinese: " + found)
	}
}

// strayHan is the Chinese in the window that is not from the sample data. In
// Japanese, Han its texts have too is none (japaneseHan).
func strayHan(t *testing.T, tt *ui.Tester) (found []string) {
	t.Helper()
	own := map[string]bool{}
	if i18n.Lang() == i18n.JA {
		own = japaneseHan(t)
	}
	texts := tt.Texts()
	for _, a := range tt.AccessAll() {
		texts = append(texts, a.Name, a.Description, a.Value, a.Placeholder, a.RoleDescription)
	}
	for _, text := range texts {
		for _, s := range han.FindAllString(sampleTexts.Replace(text), -1) {
			if !sampleHan(t)[s] && !own[s] {
				found = append(found, fmt.Sprintf("%q in %q", s, text))
			}
		}
	}
	return found
}

var readJapaneseHan = sync.OnceValues(func() (map[string]bool, error) {
	files, err := filepath.Glob("../i18n/ja_*.go")
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no Japanese texts: %v", err)
	}
	seen := map[string]bool{}
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						for _, h := range han.FindAllString(s, -1) {
							seen[h] = true
						}
					}
				}
			}
			return true
		})
	}
	return seen, nil
})

// japaneseHan is the Han in the Japanese texts, each run of it whole: 接続 and
// 設定, but neither 连接 nor 设置. A text left in Chinese passes only where all of
// its Han is a Japanese word too; TestEveryKeyIsTranslated finds the keys
// without a text.
func japaneseHan(t *testing.T) map[string]bool {
	t.Helper()
	seen, err := readJapaneseHan()
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

// TestStrayHan: the check sees all that a window shows and says, and lets a
// text of the app through only as part of what the sample data says.
func TestStrayHan(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, c := range []struct {
		what  string
		build func(c *ui.Context)
		stray bool
	}{
		{"a text", func(c *ui.Context) { ui.Text(c, "端口") }, true},
		{"a placeholder", func(c *ui.Context) { ui.TextInput(c, new(string)).Placeholder("留空则用订阅的名称") }, true},
		{"a name", func(c *ui.Context) { ui.ButtonBase(c).Size(9, 9).Label("服务") }, true},
		{"a description", func(c *ui.Context) { ui.ButtonBase(c).Size(9, 9).Label("x").Description("更新失败") }, true},
		{"a value", func(c *ui.Context) { ui.TextInput(c, new("内核意外退出")).Label("x") }, true},
		{"what a role is called", func(c *ui.Context) { ui.Box(c).Role(ui.RoleGroup).Label("x").RoleDescription("证书固定") }, true},
		{"the core's error", func(c *ui.Context) { ui.Text(c, "Error: 端口 7890 被占用") }, false},
		{"a group", func(c *ui.Context) { ui.Text(c, "Default: 🚀 节点选择") }, false},
		{"English", func(c *ui.Context) { ui.TextInput(c, new(string)).Placeholder("Port") }, false},
	} {
		tt := ui.NewTester(c.build, 400, 300)
		tt.Frame()
		for _, lang := range translations {
			i18n.SetLang(lang)
			if found := strayHan(t, tt); len(found) > 0 != c.stray {
				t.Errorf("%s, %s: found %q", lang, c.what, found)
			}
		}
	}
	for lang, stray := range map[string]bool{i18n.EN: true, i18n.JA: false, i18n.KO: true} {
		i18n.SetLang(lang)
		tt := ui.NewTester(func(c *ui.Context) { ui.Text(c, "接続の設定") }, 400, 300)
		tt.Frame()
		if found := strayHan(t, tt); len(found) > 0 != stray {
			t.Errorf("Japanese in %s: found %q", lang, found)
		}
	}
}

// sampleTexts drops what the sample data says in words the app's texts have
// too, which alone are not let through.
var sampleTexts = strings.NewReplacer(
	"端口 7890 被占用", "", "端口 7891 已被其他程序占用", "", "Mihomo 内核意外退出（exit status 1）", "",
	"「备用机场」更新失败：连接超时", "", "更新失败：连接超时。仍在使用上次的配置。", "", "证书固定：此主机暂时跳过解密", "",
	profile.DefaultAggregateExclude, "", // a pattern for the names of nodes
)

var readSampleHan = sync.OnceValues(func() (map[string]bool, error) {
	seen, missing, both := map[string]bool{}, []string(nil), []string(nil)
	for _, s := range []string{
		// Names in the sample data that are in the catalog too.
		"节点选择", "流媒体", "自动选择", "故障转移", "中转", "链式代理", "全局覆写", profile.ManualGroupName,
		i18n.Autonym(i18n.JA), // the language selector names each language in itself
	} {
		seen[s] = true
	}
	files, err := filepath.Glob("*snapshot*_test.go")
	if err != nil {
		return nil, err
	}
	more, err := filepath.Glob("../app/fake/*.go")
	if err != nil {
		return nil, err
	}
	for _, name := range append(files, more...) {
		if name == "snapshot_lang_test.go" {
			continue // the check's own words
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && len(call.Args) > 0 {
				fn, _ := call.Fun.(*ast.SelectorExpr)
				lit, _ := call.Args[0].(*ast.BasicLit)
				if fn != nil && lit != nil {
					pkg, _ := fn.X.(*ast.Ident)
					text, err := strconv.Unquote(lit.Value)
					if pkg != nil && pkg.Name == "i18n" && filepath.Dir(name) == "." && err == nil && !i18n.Has(text) {
						missing = append(missing, text)
					}
				}
			}
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && !i18n.Has(s) {
					for _, h := range han.FindAllString(sampleTexts.Replace(s), -1) {
						if i18n.Has(h) && !seen[h] {
							both = append(both, h)
						}
						seen[h] = true
					}
				}
			}
			return true
		})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("not in the catalog, so shown in Chinese in every language: %q", missing)
	}
	if len(both) > 0 {
		return nil, fmt.Errorf("in the sample data and a text of the app: %q; put the names above, the sentences in sampleTexts", both)
	}
	return seen, nil
})

// sampleHan is the Chinese in the sample data: what the fake and the snapshots'
// steps write down that is no text of the app, as names of nodes and groups.
func sampleHan(t *testing.T) map[string]bool {
	t.Helper()
	seen, err := readSampleHan()
	if err != nil {
		t.Fatal(err)
	}
	return seen
}
