package view

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
)

// TestSnapshotsEnglish goes through the snapshots of each form in English and
// draws no picture, so that it runs by default: a text left in Chinese fails.
// TestSnapshots and the like do the same with LANFLOW_SNAP_LANG=en.
func TestSnapshotsEnglish(t *testing.T) {
	if raceEnabled {
		t.Skip("hundreds of windows, one after the other")
	}
	t.Cleanup(func() { mobile.SetLook(mobile.Automatic); i18n.SetLang(i18n.ZH) })
	tablet := slices.DeleteFunc(slices.Clone(snapshots), func(sh snapshot) bool { return sh.desktop })
	for _, form := range []struct {
		name string
		look mobile.Look
		list []snapshot
		open func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester)
	}{
		{"desktop", mobile.Automatic, snapshots, newSketch},
		{"tablet", mobile.Cupertino, tablet, func(t *testing.T) (*fake.Fake, *Shell, *ui.Tester) { return newTabletSketch(t, 1180, 820) }},
		{"phone", mobile.Material, slices.Concat(phoneSnapshots, moreSnapshots), newPhoneSketch},
	} {
		for _, sh := range form.list {
			t.Run(form.name+"/"+sh.name, func(t *testing.T) {
				mobile.SetLook(form.look)
				i18n.SetLang(i18n.EN)
				api, s, tt := form.open(t)
				speak(t, api, i18n.EN)
				s.navigate(sh.page, sh.arg)
				tt.Frame()
				if sh.prep != nil {
					sh.prep(t, api, s, tt)
				}
				tt.Frame()
				onlyEnglish(t, tt, i18n.EN)
			})
		}
	}
}

var han = regexp.MustCompile(`\p{Han}+`)

// onlyEnglish fails where the window has Chinese, for the eyes or for a screen
// reader, that is not from the sample data; it does nothing in a language but
// English.
func onlyEnglish(t *testing.T, tt *ui.Tester, lang string) {
	t.Helper()
	if lang != i18n.EN {
		return
	}
	if now := i18n.Lang(); now != lang {
		t.Errorf("the language is %q by now", now)
	}
	for _, found := range strayHan(t, tt) {
		t.Error("Chinese: " + found)
	}
}

// strayHan is the Chinese in the window that is not from the sample data.
func strayHan(t *testing.T, tt *ui.Tester) (found []string) {
	t.Helper()
	texts := tt.Texts()
	for _, a := range tt.AccessAll() {
		texts = append(texts, a.Name, a.Description, a.Value, a.Placeholder, a.RoleDescription)
	}
	for _, text := range texts {
		for _, s := range han.FindAllString(sampleTexts.Replace(text), -1) {
			if !sampleHan(t)[s] {
				found = append(found, fmt.Sprintf("%q in %q", s, text))
			}
		}
	}
	return found
}

// TestStrayHan: the check sees all that a window shows and says, and lets a
// text of the app through only as part of what the sample data says.
func TestStrayHan(t *testing.T) {
	for _, c := range []struct {
		what  string
		build func(c *ui.Context)
		stray bool
	}{
		{"a text", func(c *ui.Context) { ui.Text(c, "端口") }, true},
		{"a placeholder", func(c *ui.Context) { ui.TextInput(c, new(string)).Placeholder("留空则使用订阅提供的名称") }, true},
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
		if found := strayHan(t, tt); len(found) > 0 != c.stray {
			t.Errorf("%s: found %q", c.what, found)
		}
	}
}

// sampleTexts drops what the sample data says in words the app's texts have
// too, which alone are not let through.
var sampleTexts = strings.NewReplacer(
	"端口 7890 被占用", "", "端口 7891 已被其他程序占用", "", "Mihomo 内核意外退出（exit status 1）", "",
	"「备用机场」更新失败：连接超时", "", "更新失败：连接超时。仍在使用上次的配置。", "", "证书固定：此主机暂时跳过解密", "",
	"AI 服务", "", // a group of an aggregate's config
)

var readSampleHan = sync.OnceValues(func() (map[string]bool, error) {
	seen, missing, both := map[string]bool{}, []string(nil), []string(nil)
	for _, s := range []string{
		// Names in the sample data that are in the catalog too.
		"节点选择", "流媒体", "自动选择", "故障转移", "中转", "链式代理", "全局覆写",
		// What an aggregate's config has in every language: the names of its
		// groups and the comment it starts with.
		"电报消息", "国内服务", "代码托管", "谷歌服务", "油管视频", "广告拦截", "苹果服务", "私有网络", "微软服务", "非中国", "漏网之鱼",
		"澜流聚合订阅", "由澜流根据聚合设置生成", "请在订阅页", "编辑聚合", "中修改",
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
