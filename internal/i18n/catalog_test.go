package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// dataLiterals are Chinese string literals that are data in the files
// named, not user-visible text: values compared or stored, never shown as
// such. Everything else with a CJK character must have a translation.
var dataLiterals = map[string]string{
	// model.CoreDownload.Phase values, which env.CoreDownloadText switches
	// on and words itself.
	"下载": "coredl.go env.go", "校验": "coredl.go env.go", "安装": "coredl.go env.go", "启动": "coredl.go env.go",
	// A default site name: user data.
	"百度": "settings.go",
	// Parts of the core's exit message (internal/core/runner.go) that
	// errlog.go looks for.
	"最近日志：|(?i:recent log:)": "errlog.go", "退出码 0": "errlog.go", "，,;. \n": "errlog.go",
	// What the operating system's own commands print in Chinese.
	"用户已取消": "install_darwin.go install_linux.go",
	"是:":    "linux_parse.go", "名称": "windows_parse.go", "状态": "windows_parse.go", "已断开": "windows_parse.go",
	"在链路上": "v6route.go",
	// The helper's answer, compared before it is translated.
	"未知操作": "client.go",
	// Joins the layer and the text of a composition warning, for the log.
	"：": "capture.go chains.go lan.go",
}

// translations lists the languages with a table: those shipped, except the
// source, and the pending ones.
func translations() []string {
	return append(slices.DeleteFunc(slices.Clone(Languages), func(l string) bool { return l == ZH }), pending...)
}

// shipped reports whether every key must have an entry in lang.
func shipped(lang string) bool { return slices.Contains(Languages, lang) }

// hasCJK reports whether s holds a Han character or CJK/fullwidth
// punctuation.
func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) {
			return true
		}
	}
	return false
}

// keyTables are the declarations, by file, whose Chinese literals are keys
// that reach T where they are read rather than where they are written: a
// table's column titles (env.I18nColumns), the options of a control
// (Options), names looked up with T(table[i]). A name ending in "()" is a
// function whose literals are passed on to a helper that translates them.
// A literal anywhere else must be an argument of T, Tf, Tn, Error, Options
// or KeyOf (TestChineseGoesThroughT).
var keyTables = map[string]string{
	"internal/view/capture/page.go":         "columns",
	"internal/view/conns/page.go":           "allColumns",
	"internal/view/conns/topology_graph.go": "columnTitles",
	"internal/view/logs/page.go":            "levelNames",
	"internal/view/netpage/sites.go":        "siteCols",
	"internal/view/probe/page.go":           "unlockCols",
	"internal/view/rules/page.go":           "columns",
	"internal/view/stats/page.go":           "columns dimLabels rangeLabels",
	"internal/view/subs/dialogs.go":         "autoLabels",
	"internal/view/subs/page.go":            "columns",
	"internal/view/settings/page.go":        "tabNames",
	"internal/view/settings/cores.go":       "channelNames",
	"internal/view/settings/mirror.go":      "mirrorDirect mirrorCustom",
	"internal/view/settings/wifi.go":        "wifiNoSwitch",
	// parse hands the messages to its fill, which formats them with Tf.
	"internal/view/settings/atrust.go": "parse()",
	// ATrustReferenceYAML returns T(atrustReference).
	"internal/app/atrustcfg.go": "atrustReference",
	// The global search (⌘K): group names and page titles looked up with
	// T and Both, the actions' keys handed to job, which translates them,
	// and the settings' search index (SearchIndexFor translates it).
	"internal/view/palette.go":         "palGroupNames palItems() pageTitleKeys",
	"internal/view/settings/search.go": "searchSections",
	// The checks' names, which the 检测 page shows through T.
	"internal/app/unlock.go": "unlockChecks",
	"internal/app/reach.go":  "reachChecks",
	// The words before the core's log in the text of an exit, which
	// recordCoreExit looks for in every language through In.
	"internal/app/errlog.go": "recentLogKeys",
	// The chain notes, which app/chains.go shows through Tf.
	"internal/profile/chain_notes.go": "chainFormats",
	// Constants handed to T where they are used, and the refusals the
	// server words from a table.
	"internal/core/binary.go":                    "notFoundHint",
	"internal/platform/helper/install_darwin.go": "installPrompt uninstallPrompt verifyFailed",
	"internal/platform/helper/install_linux.go":  "verifyFailed",
	"internal/profile/script.go":                 "scriptGuardTexts",
	"internal/rpc/server.go":                     "agentRefused mcpPathRefused",
	// The aggregate editor's region and module names, shown through T, and
	// what the generator writes into a profile through In.
	"internal/profile/aggregate_catalog.go": "AggregateCategories AggregateModules AggregateTemplates aggFormats aggNames",
}

// dataTables are the declarations, by file, whose Chinese is data: patterns
// that match node names, the names a profile is written with or keeps, and
// the JavaScript of the script guard (its texts are scriptGuardTexts).
var dataTables = map[string]string{
	"internal/profile/aggregate.go":    "aggRegionGroups aggRelayRegions DefaultAggregateExclude",
	"internal/profile/capture.go":      "layerCapture",
	"internal/profile/chains.go":       "layerChains ChainGroupName ChainGroupAltName",
	"internal/profile/coexist.go":      "layerCoexist",
	"internal/profile/compose.go":      "layerSub layerSubOverride layerGlobal layerCustom layerLanflow",
	"internal/profile/manual_nodes.go": "ManualGroupName layerManualNodes",
	"internal/profile/script.go":       "scriptGuards scriptDepth",
	// The API's descriptions, in English with page names in Chinese.
	"internal/rpc/windowops.go":     "init()",
	"internal/profile/tailscale.go": "layerTailscale layerTailscaleBuiltin",
}

// ownTranslators are functions of the sources that translate the format
// they are given, with the position of that argument.
var ownTranslators = map[string]int{"denied": 0, "refused": 0, "lineErr": 1, "warn": -1}

// literal is a Chinese string literal of the sources.
type literal struct {
	text  string
	file  string // relative to the repository root, with slashes
	line  int
	decl  string // the top-level declaration it is in: "columns", "parse()"
	viaT  bool   // an argument of T, Tf, Tn, Error, Options, KeyOf or env.I18nColumns
	count bool   // the key of a Tn
}

func (l literal) at() string { return l.file + ":" + strconv.Itoa(l.line) }

// sourceLiterals collects every Chinese string literal of the user-facing
// packages: internal/view/**, internal/app (not the fake backend, whose
// Chinese is sample data), internal/syncfile (lanflow.yaml's errors),
// internal/split, the packages under the service (profile, core,
// controller, rpc, platform), the main package, and the files of
// internal/locate that word something (the rest holds ISP names: data).
// The dataLiterals and dataTables are left out, and so is what other
// processes run (wireDirs, TestWireTexts). internal/ctl, the command line,
// is in Chinese only.
func sourceLiterals(t *testing.T) []literal {
	t.Helper()
	root := filepath.Join("..", "..")
	var files []string
	for _, dir := range []string{"internal/view", "internal/app", "internal/syncfile", "internal/split",
		"internal/profile", "internal/core", "internal/controller", "internal/rpc", "internal/platform"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				rel, _ := filepath.Rel(root, path)
				if d.Name() == "fake" || slices.Contains(wireDirs, filepath.ToSlash(rel)) || slices.Contains(toolDirs, filepath.ToSlash(rel)) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && !strings.HasSuffix(path, "_gen.go") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	mains, err := filepath.Glob(filepath.Join(root, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range mains {
		if !strings.HasSuffix(f, "_test.go") {
			files = append(files, f)
		}
	}
	for _, f := range []string{filepath.Join("internal", "locate", "analyze.go"), filepath.Join("internal", "locate", "direct.go"), filepath.Join("internal", "locate", "probe.go")} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			files = append(files, filepath.Join(root, f))
		}
	}
	var out []literal
	fset := token.NewFileSet()
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		viaT, counts := translated(file)
		collect := func(decl string, n ast.Node) {
			if slices.Contains(strings.Fields(dataTables[rel]), decl) {
				return
			}
			ast.Inspect(n, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil || !hasCJK(s) || strings.Contains(dataLiterals[s], filepath.Base(path)) {
					return true
				}
				out = append(out, literal{text: s, file: rel, line: fset.Position(lit.Pos()).Line, decl: decl, viaT: viaT[lit], count: counts[lit]})
				return true
			})
		}
		for _, d := range file.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				collect(x.Name.Name+"()", x)
			case *ast.GenDecl:
				for _, sp := range x.Specs {
					if vs, ok := sp.(*ast.ValueSpec); ok && len(vs.Names) > 0 {
						collect(vs.Names[0].Name, vs)
					} else {
						collect("", sp)
					}
				}
			}
		}
	}
	return out
}

// translated finds the string literals of file that are handed to the
// catalog where they are written: the key of i18n.T, Tf, Error and Has,
// the key of Tn (its second argument; counts tells those), and every
// literal among the arguments of Options, KeyOf and env.I18nColumns.
func translated(file *ast.File) (viaT, counts map[*ast.BasicLit]bool) {
	viaT, counts = map[*ast.BasicLit]bool{}, map[*ast.BasicLit]bool{}
	key := func(args []ast.Expr, i int) *ast.BasicLit {
		if i < len(args) {
			if lit, ok := args[i].(*ast.BasicLit); ok {
				return lit
			}
		}
		return nil
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok {
			if i, ok := ownTranslators[id.Name]; ok {
				for j, a := range call.Args {
					if lit, ok := a.(*ast.BasicLit); ok && (j == i || i < 0) {
						viaT[lit] = true
					}
				}
			}
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		switch pkg.Name + "." + sel.Sel.Name {
		case "i18n.T", "i18n.Tf", "i18n.Error", "i18n.Has", "i18n.Both":
			if lit := key(call.Args, 0); lit != nil {
				viaT[lit] = true
			}
		case "i18n.Tn":
			if lit := key(call.Args, 1); lit != nil {
				viaT[lit], counts[lit] = true, true
			}
		case "i18n.Options", "i18n.KeyOf", "env.I18nColumns":
			for _, a := range call.Args {
				ast.Inspect(a, func(n ast.Node) bool {
					if lit, ok := n.(*ast.BasicLit); ok {
						viaT[lit] = true
					}
					return true
				})
			}
		}
		return true
	})
	return viaT, counts
}

// TestEveryKeyIsTranslated fails when a Chinese string of the sources has
// no entry in a language the app ships, and when an entry of any language,
// pending ones too, translates nothing in the sources. An entry for a count
// of one ("…|one", Tn) translates the key of a Tn call, in English only.
func TestEveryKeyIsTranslated(t *testing.T) {
	keys, counted := map[string][]string{}, map[string]bool{}
	for _, l := range sourceLiterals(t) {
		keys[l.text] = append(keys[l.text], l.at())
		counted[l.text] = counted[l.text] || l.count
	}
	if len(keys) < 500 {
		t.Fatalf("found only %d Chinese strings; is the scan looking at the right tree?", len(keys))
	}
	for _, lang := range translations() {
		t.Run(lang, func(t *testing.T) {
			table := catalogOf(lang).table()
			var missing []string
			for k, where := range keys {
				if _, ok := table[k]; !ok {
					missing = append(missing, strconv.Quote(k)+"  // "+where[0])
				}
			}
			sort.Strings(missing)
			if shipped(lang) {
				for _, m := range missing {
					t.Errorf("no entry for %s", m)
				}
			} else {
				t.Logf("pending: %d of %d keys missing", len(missing), len(keys))
			}
			var unused []string
			wire := wireKeys(EN) // checked by TestWireTexts
			for k := range table {
				if wire[k] {
					continue
				}
				if base, one := strings.CutSuffix(k, PluralOne); one {
					_, others := table[base]
					switch {
					case lang != EN:
						t.Errorf("entry %q: only English tells one from several", k)
					case !others:
						t.Errorf("entry %q has no entry for the other counts (%q)", k, base)
					case keys[base] == nil:
						unused = append(unused, strconv.Quote(k))
					case !counted[base]:
						t.Errorf("entry %q is never read: %q is not the key of a Tn call (%s)", k, base, keys[base][0])
					}
					continue
				}
				if _, ok := keys[k]; !ok {
					unused = append(unused, strconv.Quote(k))
				}
			}
			sort.Strings(unused)
			for _, u := range unused {
				t.Errorf("entry %s is used nowhere", u)
			}
		})
	}
}

// TestChineseGoesThroughT fails when a Chinese literal of the sources is
// neither handed to the catalog where it is written (T, Tf, Tn, Error,
// Options, KeyOf, env.I18nColumns) nor part of a registered key table
// (keyTables): such a text has a translation, since another place uses the
// same words, and still shows in Chinese in an English window.
func TestChineseGoesThroughT(t *testing.T) {
	inTable := func(l literal) bool {
		for _, name := range strings.Fields(keyTables[l.file]) {
			if name == l.decl {
				return true
			}
		}
		return false
	}
	for _, l := range sourceLiterals(t) {
		if l.viaT || inTable(l) {
			continue
		}
		t.Errorf("%s: %q is shown without i18n.T (in %s): pass it to T/Tf/Tn/Error, or register its table in keyTables", l.at(), l.text, l.decl)
	}
	// The tables registered exist: a renamed one would pass unnoticed.
	have := map[string]bool{}
	for _, l := range sourceLiterals(t) {
		have[l.file+" "+l.decl] = true
	}
	for file, names := range keyTables {
		for _, name := range strings.Fields(names) {
			if !have[file+" "+name] {
				t.Logf("keyTables: %s has no Chinese literal in %s any more", file, name)
			}
		}
	}
}

// misfits returns the characters of s that cannot stand in a text of lang:
// in English anything of CJK, in Korean Han characters and kana, and in
// Japanese Hangul and the Han characters JIS X 0208 lacks, which are those
// only Chinese writes (设, 启, 动). A character both write (国, 会) passes.
func misfits(lang, s string) string {
	kana := func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana) }
	hangul := func(r rune) bool { return unicode.Is(unicode.Hangul, r) }
	han := func(r rune) bool { return unicode.Is(unicode.Han, r) }
	return strings.Map(func(r rune) rune {
		bad := false
		switch lang {
		case EN:
			bad = hasCJK(string(r)) || kana(r) || hangul(r)
		case JA:
			bad = hangul(r) || han(r) && !strings.ContainsRune(jisKanji, r) && !strings.ContainsRune("々〇", r)
		case KO:
			bad = han(r) || kana(r)
		}
		if bad {
			return r
		}
		return -1
	}, s)
}

// TestScripts keeps each table in its own language's writing.
func TestScripts(t *testing.T) {
	for _, lang := range translations() {
		for k, v := range catalogOf(lang).table() {
			if bad := misfits(lang, v); bad != "" {
				t.Errorf("%s of %q has %q: %q", lang, k, bad, v)
			}
			if strings.TrimSpace(v) == "" {
				t.Errorf("%s of %q is empty", lang, k)
			}
		}
	}
}

// TestMisfits: the check TestScripts rests on.
func TestMisfits(t *testing.T) {
	for _, c := range []struct{ lang, text, want string }{
		{EN, "Proxy “A” → 1 · OK…", ""},
		{EN, "Proxy：代理 の 한", "：代理の한"},
		{JA, "「設定」で個々のプロキシを選択します（TUN・〇件）…", ""},
		{JA, "设置を開く、启动 설정", "设启动설정"}, // 置 is Japanese too
		{KO, "“설정”에서 프록시를 선택합니다 (TUN · DNS)…", ""},
		{KO, "設定 설정 の", "設定の"},
	} {
		if got := misfits(c.lang, c.text); got != c.want {
			t.Errorf("misfits(%s, %q) = %q, want %q", c.lang, c.text, got, c.want)
		}
	}
	if n := len([]rune(jisKanji)); n != 6355 {
		t.Errorf("JIS X 0208 has 6355 kanji, not %d", n)
	}
}

// TestFormatVerbsMatch checks that a translation reads the arguments its
// key reads, each with the same verb, so Tf and fmt.Errorf get what they
// expect. The order may differ where the language needs it ("%[2]s of
// %[1]d"), and flags, widths and precisions are the translation's own
// ("%02d").
func TestFormatVerbsMatch(t *testing.T) {
	for _, lang := range translations() {
		for k, v := range catalogOf(lang).table() {
			if kv, vv := verbs(k), verbs(v); kv != vv {
				t.Errorf("format verbs differ for %q: key reads %q, %s reads %q", k, kv, lang, vv)
			}
		}
	}
}

// verbs lists the arguments a format reads with the verb that reads each,
// as "1:d 2:s", sorted and without repeats: fmt's syntax, with flags,
// width, precision and explicit argument indexes ("%[3]*.[2]*[1]f").
func verbs(s string) string {
	set := map[string]bool{}
	next := 1
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		i++
		if i < len(s) && s[i] == '%' {
			continue
		}
		arg := 0 // the explicit index before what comes next, if any
		index := func() {
			if i < len(s) && s[i] == '[' {
				if j := strings.IndexByte(s[i:], ']'); j > 0 {
					if n, err := strconv.Atoi(s[i+1 : i+j]); err == nil && n > 0 {
						arg = n
					}
					i += j + 1
				}
			}
		}
		take := func(verb byte) {
			n := next
			if arg > 0 {
				n = arg
			}
			set[strconv.Itoa(n)+":"+string(verb)] = true
			next, arg = n+1, 0
		}
		number := func() { // a width or a precision: digits, or * from an argument
			index()
			if i < len(s) && s[i] == '*' {
				take('*')
				i++
				return
			}
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
		}
		for i < len(s) && strings.IndexByte("+-# 0", s[i]) >= 0 {
			i++
		}
		number()
		if i < len(s) && s[i] == '.' {
			i++
			number()
		}
		index()
		if i >= len(s) {
			break
		}
		take(s[i])
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// TestVerbs: the parsing TestFormatVerbsMatch rests on.
func TestVerbs(t *testing.T) {
	for _, c := range []struct{ format, want string }{
		{"", ""},
		{"100%% 完成", ""},
		{"%d 个连接", "1:d"},
		{"%s · %d 个匹配", "1:s 2:d"},
		{"%02d:%02d", "1:d 2:d"},
		{"%.1f GB", "1:f"},
		{"%-8s|%+d|%#x|% d", "1:s 2:d 3:x 4:d"},
		{"%[2]s of %[1]d", "1:d 2:s"},
		{"%[1]d and again %[1]d", "1:d"},
		{"%[2]d then %s", "2:d 3:s"},
		{"%*d", "1:* 2:d"},
		{"%[3]*.[2]*[1]f", "1:f 2:* 3:*"}, // fmt's own example: %6.2f of the first
		{"%[2]*.[1]d", "1:d 2:*"},
		{"%6.2f%%", "1:f"},
		{"%v: %w", "1:v 2:w"},
		{"trailing %", ""},
	} {
		if got := verbs(c.format); got != c.want {
			t.Errorf("verbs(%q) = %q, want %q", c.format, got, c.want)
		}
	}
	// What the old one-byte reading got wrong.
	if verbs("%d 分 %s") != verbs("%[2]s, %[1]d min") {
		t.Error("a translation may reorder its arguments")
	}
	if verbs("%d") != verbs("%02d") {
		t.Error("a translation may pad a number")
	}
	if verbs("%d %s") == verbs("%s %d") {
		t.Error("swapped verbs without indexes read the wrong arguments")
	}
	if verbs("%d %s") == verbs("%[1]d") {
		t.Error("a translation that drops an argument must differ")
	}
}

// TestPlural: Tn says the entry for one where English has it, and the
// entry of the key for every other count and in Chinese.
func TestPlural(t *testing.T) {
	t.Cleanup(func() { SetLang(ZH) })
	const key = "已导出 %d 条连接"
	SetLang(EN)
	for n, want := range map[int]string{0: "Exported 0 connections", 1: "Exported 1 connection", 2: "Exported 2 connections", 21: "Exported 21 connections"} {
		if got := Tn(n, key, n); got != want {
			t.Errorf("Tn(%d) = %q, want %q", n, got, want)
		}
	}
	// A key without an entry for one says its only form.
	if got := Tn(1, "%d 分钟前", 1); got != "1 min ago" {
		t.Errorf("no entry for one: %q", got)
	}
	SetLang(ZH)
	if got := Tn(1, key, 1); got != "已导出 1 条连接" {
		t.Errorf("Chinese: %q", got)
	}
	if T(key+PluralOne) != key {
		t.Errorf("the context of a key must not show: %q", T(key+PluralOne))
	}
	// Every entry for one differs from the entry for the other counts,
	// and no English text settles for "(s)".
	cat := english.table()
	for k, v := range cat {
		if base, one := strings.CutSuffix(k, PluralOne); one && v == cat[base] {
			t.Errorf("%q says the same as %q: %q", k, base, v)
		}
	}
}

func TestLangAndNormalize(t *testing.T) {
	t.Cleanup(func() { SetLang(ZH) })
	for in, want := range map[string]string{"": ZH, "zh": ZH, "zh-Hans-CN": ZH, "en": EN, "en-GB": EN, "English": EN, "fr": ZH,
		"ja": JA, "ja-JP": JA, "ko": KO, "ko_KR": KO, "KO-kr": KO, "jav": ZH, "kok-IN": ZH} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	for _, c := range []struct {
		pref []string
		want string
	}{
		{nil, ZH}, {[]string{"kok-IN"}, EN}, {[]string{"zh-Hans-CN", "en"}, ZH}, {[]string{"zh-TW"}, ZH}, {[]string{"en-US", "zh"}, EN}, {[]string{"de-DE"}, EN},
	} {
		if got := FromSystem(c.pref); got != c.want {
			t.Errorf("FromSystem(%q) = %q, want %q", c.pref, got, c.want)
		}
	}
	if Tag(ZH) != "zh-Hans" || Tag(EN) != "en" || Autonym(ZH) != "简体中文" || Autonym(EN) != "English" ||
		Tag(JA) != "ja" || Tag(KO) != "ko" || Autonym(JA) != "日本語" || Autonym(KO) != "한국어" {
		t.Error("Tag or Autonym wrong")
	}
	SetLang(EN)
	if T("取消") != "Cancel" || Tf("%d 分钟前", 5) != "5 min ago" || Error("取消").Error() != "Cancel" {
		t.Errorf("English lookup: %q %q", T("取消"), Tf("%d 分钟前", 5))
	}
	if T("not a key") != "not a key" {
		t.Error("unknown keys must come back unchanged")
	}
	if T("规则|页") != "Rules" || T("规则") != "Rule" {
		t.Errorf("context keys: %q %q", T("规则|页"), T("规则"))
	}
	if KeyOf("Cancel", []string{"取消", "好"}) != "取消" || Options("取消", "好")[1] != "OK" {
		t.Error("Options/KeyOf")
	}
	SetLang(ZH)
	if T("取消") != "取消" || Error("取消").Error() != "取消" {
		t.Error("Chinese must return the key")
	}
	if T("规则|页") != "规则" || T("没有的键|上下文") != "没有的键" {
		t.Error("Chinese must drop the context of a key")
	}
}

// TestFromSystemPicksShippedLanguages: a pending language is not picked on a
// first run; once it is in Languages it is.
func TestFromSystemPicksShippedLanguages(t *testing.T) {
	was := Languages
	t.Cleanup(func() { Languages = was })
	for _, c := range []struct {
		ship []string
		pref string
		want string
	}{
		{[]string{ZH, EN}, "ja-JP", EN}, {[]string{ZH, EN}, "ko", EN},
		{[]string{ZH, EN, JA, KO}, "ja-JP", JA}, {[]string{ZH, EN, JA, KO}, "ja", JA},
		{[]string{ZH, EN, JA, KO}, "ko-KR", KO}, {[]string{ZH, EN, JA, KO}, "zh-Hant-TW", ZH},
		{[]string{ZH, EN, JA, KO}, "en-US", EN}, {[]string{ZH, EN, JA, KO}, "fr-FR", EN},
	} {
		Languages = c.ship
		if got := FromSystem([]string{c.pref, "zh-Hans"}); got != c.want {
			t.Errorf("FromSystem(%s) = %s with %v, want %s", c.pref, got, c.ship, c.want)
		}
	}
}

// useTable gives lang the entries of table, wire for its wire keys, in place
// of its own until the test ends.
func useTable(t *testing.T, lang string, table, wire map[string]string) {
	t.Helper()
	i := slices.Index(catalogs, catalogOf(lang))
	was := catalogs[i]
	catalogs[i] = &catalog{code: was.code, tag: was.tag, autonym: was.autonym, fallback: was.fallback}
	t.Cleanup(func() { catalogs[i] = was; SetLang(ZH) })
	register(lang, func() map[string]string { return table })
	registerWire(lang, func() map[string]string { return wire })
}

// TestFallback: a key a language lacks is said in English, and without an
// English entry in Chinese.
func TestFallback(t *testing.T) {
	useTable(t, JA, map[string]string{"取消": "キャンセル", "已导出 %d 条连接": "%d 件の接続を書き出しました"}, nil)
	SetLang("ja-JP")
	for key, want := range map[string]string{"取消": "キャンセル", "规则|页": "Rules", "没有的键|上下文": "没有的键"} {
		if got := T(key); got != want {
			t.Errorf("T(%q) = %q, want %q", key, got, want)
		}
		if got := In(JA, key); got != want {
			t.Errorf("In(ja, %q) = %q, want %q", key, got, want)
		}
	}
	if Lang() != JA || Error("取消").Error() != "キャンセル" || KeyOf("キャンセル", []string{"取消"}) != "取消" {
		t.Errorf("Lang %s, Error %q", Lang(), Error("取消"))
	}
	// One form for every count; a key said in English has the English two.
	for _, c := range []struct {
		n         int
		key, want string
	}{
		{1, "已导出 %d 条连接", "1 件の接続を書き出しました"}, {2, "已导出 %d 条连接", "2 件の接続を書き出しました"},
		{1, "%d 个连接", "1 connection"}, {2, "%d 个连接", "2 connections"},
	} {
		if got := Tn(c.n, c.key, c.n); got != c.want {
			t.Errorf("Tn(%d, %q) = %q, want %q", c.n, c.key, got, c.want)
		}
	}
	for lang, want := range map[string]string{ZH: "取消 Cancel", EN: "取消 Cancel", JA: "取消 キャンセル"} {
		SetLang(lang)
		if got := Both("取消"); got != want {
			t.Errorf("Both in %s = %q, want %q", lang, got, want)
		}
	}
}

// TestOnlyUsedTablesLoad: a language nobody shows takes no memory.
func TestOnlyUsedTablesLoad(t *testing.T) {
	loaded := ""
	for _, lang := range []string{JA, KO} {
		useTable(t, lang, nil, nil)
		register(lang, func() map[string]string {
			loaded += lang
			return map[string]string{"取消": lang}
		})
	}
	SetLang(ZH)
	T("取消")
	SetLang(EN)
	T("取消")
	if loaded != "" {
		t.Errorf("Chinese and English loaded %s", loaded)
	}
	SetLang(JA)
	if T("取消"); loaded != JA {
		t.Errorf("Japanese loaded %s", loaded)
	}
}

// jisKanji holds the kanji of JIS X 0208, in its order (rows 16 to 84).
const jisKanji = "" +
	"亜唖娃阿哀愛挨姶逢葵茜穐悪握渥旭葦芦鯵梓圧斡扱宛姐虻飴絢綾鮎或粟袷安庵按暗案闇鞍杏以伊位依偉囲夷委威尉惟意慰易椅為畏異移維緯胃萎衣謂違遺医井亥域育郁磯一壱溢逸稲茨芋鰯允印咽員因姻引飲淫胤蔭院陰隠韻吋右" +
	"宇烏羽迂雨卯鵜窺丑碓臼渦嘘唄欝蔚鰻姥厩浦瓜閏噂云運雲荏餌叡営嬰影映曳栄永泳洩瑛盈穎頴英衛詠鋭液疫益駅悦謁越閲榎厭円園堰奄宴延怨掩援沿演炎焔煙燕猿縁艶苑薗遠鉛鴛塩於汚甥凹央奥往応押旺横欧殴王翁襖鴬鴎黄岡" +
	"沖荻億屋憶臆桶牡乙俺卸恩温穏音下化仮何伽価佳加可嘉夏嫁家寡科暇果架歌河火珂禍禾稼箇花苛茄荷華菓蝦課嘩貨迦過霞蚊俄峨我牙画臥芽蛾賀雅餓駕介会解回塊壊廻快怪悔恢懐戒拐改魁晦械海灰界皆絵芥蟹開階貝凱劾外咳害" +
	"崖慨概涯碍蓋街該鎧骸浬馨蛙垣柿蛎鈎劃嚇各廓拡撹格核殻獲確穫覚角赫較郭閣隔革学岳楽額顎掛笠樫橿梶鰍潟割喝恰括活渇滑葛褐轄且鰹叶椛樺鞄株兜竃蒲釜鎌噛鴨栢茅萱粥刈苅瓦乾侃冠寒刊勘勧巻喚堪姦完官寛干幹患感慣憾" +
	"換敢柑桓棺款歓汗漢澗潅環甘監看竿管簡緩缶翰肝艦莞観諌貫還鑑間閑関陥韓館舘丸含岸巌玩癌眼岩翫贋雁頑顔願企伎危喜器基奇嬉寄岐希幾忌揮机旗既期棋棄機帰毅気汽畿祈季稀紀徽規記貴起軌輝飢騎鬼亀偽儀妓宜戯技擬欺犠" +
	"疑祇義蟻誼議掬菊鞠吉吃喫桔橘詰砧杵黍却客脚虐逆丘久仇休及吸宮弓急救朽求汲泣灸球究窮笈級糾給旧牛去居巨拒拠挙渠虚許距鋸漁禦魚亨享京供侠僑兇競共凶協匡卿叫喬境峡強彊怯恐恭挟教橋況狂狭矯胸脅興蕎郷鏡響饗驚仰" +
	"凝尭暁業局曲極玉桐粁僅勤均巾錦斤欣欽琴禁禽筋緊芹菌衿襟謹近金吟銀九倶句区狗玖矩苦躯駆駈駒具愚虞喰空偶寓遇隅串櫛釧屑屈掘窟沓靴轡窪熊隈粂栗繰桑鍬勲君薫訓群軍郡卦袈祁係傾刑兄啓圭珪型契形径恵慶慧憩掲携敬景" +
	"桂渓畦稽系経継繋罫茎荊蛍計詣警軽頚鶏芸迎鯨劇戟撃激隙桁傑欠決潔穴結血訣月件倹倦健兼券剣喧圏堅嫌建憲懸拳捲検権牽犬献研硯絹県肩見謙賢軒遣鍵険顕験鹸元原厳幻弦減源玄現絃舷言諺限乎個古呼固姑孤己庫弧戸故枯湖" +
	"狐糊袴股胡菰虎誇跨鈷雇顧鼓五互伍午呉吾娯後御悟梧檎瑚碁語誤護醐乞鯉交佼侯候倖光公功効勾厚口向后喉坑垢好孔孝宏工巧巷幸広庚康弘恒慌抗拘控攻昂晃更杭校梗構江洪浩港溝甲皇硬稿糠紅紘絞綱耕考肯肱腔膏航荒行衡講" +
	"貢購郊酵鉱砿鋼閤降項香高鴻剛劫号合壕拷濠豪轟麹克刻告国穀酷鵠黒獄漉腰甑忽惚骨狛込此頃今困坤墾婚恨懇昏昆根梱混痕紺艮魂些佐叉唆嵯左差査沙瑳砂詐鎖裟坐座挫債催再最哉塞妻宰彩才採栽歳済災采犀砕砦祭斎細菜裁載" +
	"際剤在材罪財冴坂阪堺榊肴咲崎埼碕鷺作削咋搾昨朔柵窄策索錯桜鮭笹匙冊刷察拶撮擦札殺薩雑皐鯖捌錆鮫皿晒三傘参山惨撒散桟燦珊産算纂蚕讃賛酸餐斬暫残仕仔伺使刺司史嗣四士始姉姿子屍市師志思指支孜斯施旨枝止死氏獅" +
	"祉私糸紙紫肢脂至視詞詩試誌諮資賜雌飼歯事似侍児字寺慈持時次滋治爾璽痔磁示而耳自蒔辞汐鹿式識鴫竺軸宍雫七叱執失嫉室悉湿漆疾質実蔀篠偲柴芝屡蕊縞舎写射捨赦斜煮社紗者謝車遮蛇邪借勺尺杓灼爵酌釈錫若寂弱惹主取" +
	"守手朱殊狩珠種腫趣酒首儒受呪寿授樹綬需囚収周宗就州修愁拾洲秀秋終繍習臭舟蒐衆襲讐蹴輯週酋酬集醜什住充十従戎柔汁渋獣縦重銃叔夙宿淑祝縮粛塾熟出術述俊峻春瞬竣舜駿准循旬楯殉淳準潤盾純巡遵醇順処初所暑曙渚庶" +
	"緒署書薯藷諸助叙女序徐恕鋤除傷償勝匠升召哨商唱嘗奨妾娼宵将小少尚庄床廠彰承抄招掌捷昇昌昭晶松梢樟樵沼消渉湘焼焦照症省硝礁祥称章笑粧紹肖菖蒋蕉衝裳訟証詔詳象賞醤鉦鍾鐘障鞘上丈丞乗冗剰城場壌嬢常情擾条杖浄" +
	"状畳穣蒸譲醸錠嘱埴飾拭植殖燭織職色触食蝕辱尻伸信侵唇娠寝審心慎振新晋森榛浸深申疹真神秦紳臣芯薪親診身辛進針震人仁刃塵壬尋甚尽腎訊迅陣靭笥諏須酢図厨逗吹垂帥推水炊睡粋翠衰遂酔錐錘随瑞髄崇嵩数枢趨雛据杉椙" +
	"菅頗雀裾澄摺寸世瀬畝是凄制勢姓征性成政整星晴棲栖正清牲生盛精聖声製西誠誓請逝醒青静斉税脆隻席惜戚斥昔析石積籍績脊責赤跡蹟碩切拙接摂折設窃節説雪絶舌蝉仙先千占宣専尖川戦扇撰栓栴泉浅洗染潜煎煽旋穿箭線繊羨" +
	"腺舛船薦詮賎践選遷銭銑閃鮮前善漸然全禅繕膳糎噌塑岨措曾曽楚狙疏疎礎祖租粗素組蘇訴阻遡鼠僧創双叢倉喪壮奏爽宋層匝惣想捜掃挿掻操早曹巣槍槽漕燥争痩相窓糟総綜聡草荘葬蒼藻装走送遭鎗霜騒像増憎臓蔵贈造促側則即" +
	"息捉束測足速俗属賊族続卒袖其揃存孫尊損村遜他多太汰詑唾堕妥惰打柁舵楕陀駄騨体堆対耐岱帯待怠態戴替泰滞胎腿苔袋貸退逮隊黛鯛代台大第醍題鷹滝瀧卓啄宅托択拓沢濯琢託鐸濁諾茸凧蛸只叩但達辰奪脱巽竪辿棚谷狸鱈樽" +
	"誰丹単嘆坦担探旦歎淡湛炭短端箪綻耽胆蛋誕鍛団壇弾断暖檀段男談値知地弛恥智池痴稚置致蜘遅馳築畜竹筑蓄逐秩窒茶嫡着中仲宙忠抽昼柱注虫衷註酎鋳駐樗瀦猪苧著貯丁兆凋喋寵帖帳庁弔張彫徴懲挑暢朝潮牒町眺聴脹腸蝶調" +
	"諜超跳銚長頂鳥勅捗直朕沈珍賃鎮陳津墜椎槌追鎚痛通塚栂掴槻佃漬柘辻蔦綴鍔椿潰坪壷嬬紬爪吊釣鶴亭低停偵剃貞呈堤定帝底庭廷弟悌抵挺提梯汀碇禎程締艇訂諦蹄逓邸鄭釘鼎泥摘擢敵滴的笛適鏑溺哲徹撤轍迭鉄典填天展店添" +
	"纏甜貼転顛点伝殿澱田電兎吐堵塗妬屠徒斗杜渡登菟賭途都鍍砥砺努度土奴怒倒党冬凍刀唐塔塘套宕島嶋悼投搭東桃梼棟盗淘湯涛灯燈当痘祷等答筒糖統到董蕩藤討謄豆踏逃透鐙陶頭騰闘働動同堂導憧撞洞瞳童胴萄道銅峠鴇匿得" +
	"徳涜特督禿篤毒独読栃橡凸突椴届鳶苫寅酉瀞噸屯惇敦沌豚遁頓呑曇鈍奈那内乍凪薙謎灘捺鍋楢馴縄畷南楠軟難汝二尼弐迩匂賑肉虹廿日乳入如尿韮任妊忍認濡禰祢寧葱猫熱年念捻撚燃粘乃廼之埜嚢悩濃納能脳膿農覗蚤巴把播覇" +
	"杷波派琶破婆罵芭馬俳廃拝排敗杯盃牌背肺輩配倍培媒梅楳煤狽買売賠陪這蝿秤矧萩伯剥博拍柏泊白箔粕舶薄迫曝漠爆縛莫駁麦函箱硲箸肇筈櫨幡肌畑畠八鉢溌発醗髪伐罰抜筏閥鳩噺塙蛤隼伴判半反叛帆搬斑板氾汎版犯班畔繁般" +
	"藩販範釆煩頒飯挽晩番盤磐蕃蛮匪卑否妃庇彼悲扉批披斐比泌疲皮碑秘緋罷肥被誹費避非飛樋簸備尾微枇毘琵眉美鼻柊稗匹疋髭彦膝菱肘弼必畢筆逼桧姫媛紐百謬俵彪標氷漂瓢票表評豹廟描病秒苗錨鋲蒜蛭鰭品彬斌浜瀕貧賓頻敏" +
	"瓶不付埠夫婦富冨布府怖扶敷斧普浮父符腐膚芙譜負賦赴阜附侮撫武舞葡蕪部封楓風葺蕗伏副復幅服福腹複覆淵弗払沸仏物鮒分吻噴墳憤扮焚奮粉糞紛雰文聞丙併兵塀幣平弊柄並蔽閉陛米頁僻壁癖碧別瞥蔑箆偏変片篇編辺返遍便" +
	"勉娩弁鞭保舗鋪圃捕歩甫補輔穂募墓慕戊暮母簿菩倣俸包呆報奉宝峰峯崩庖抱捧放方朋法泡烹砲縫胞芳萌蓬蜂褒訪豊邦鋒飽鳳鵬乏亡傍剖坊妨帽忘忙房暴望某棒冒紡肪膨謀貌貿鉾防吠頬北僕卜墨撲朴牧睦穆釦勃没殆堀幌奔本翻凡" +
	"盆摩磨魔麻埋妹昧枚毎哩槙幕膜枕鮪柾鱒桝亦俣又抹末沫迄侭繭麿万慢満漫蔓味未魅巳箕岬密蜜湊蓑稔脈妙粍民眠務夢無牟矛霧鵡椋婿娘冥名命明盟迷銘鳴姪牝滅免棉綿緬面麺摸模茂妄孟毛猛盲網耗蒙儲木黙目杢勿餅尤戻籾貰問" +
	"悶紋門匁也冶夜爺耶野弥矢厄役約薬訳躍靖柳薮鑓愉愈油癒諭輸唯佑優勇友宥幽悠憂揖有柚湧涌猶猷由祐裕誘遊邑郵雄融夕予余与誉輿預傭幼妖容庸揚揺擁曜楊様洋溶熔用窯羊耀葉蓉要謡踊遥陽養慾抑欲沃浴翌翼淀羅螺裸来莱頼" +
	"雷洛絡落酪乱卵嵐欄濫藍蘭覧利吏履李梨理璃痢裏裡里離陸律率立葎掠略劉流溜琉留硫粒隆竜龍侶慮旅虜了亮僚両凌寮料梁涼猟療瞭稜糧良諒遼量陵領力緑倫厘林淋燐琳臨輪隣鱗麟瑠塁涙累類令伶例冷励嶺怜玲礼苓鈴隷零霊麗齢" +
	"暦歴列劣烈裂廉恋憐漣煉簾練聯蓮連錬呂魯櫓炉賂路露労婁廊弄朗楼榔浪漏牢狼篭老聾蝋郎六麓禄肋録論倭和話歪賄脇惑枠鷲亙亘鰐詫藁蕨椀湾碗腕弌丐丕个丱丶丼丿乂乖乘亂亅豫亊舒弍于亞亟亠亢亰亳亶从仍仄仆仂仗仞仭仟价" +
	"伉佚估佛佝佗佇佶侈侏侘佻佩佰侑佯來侖儘俔俟俎俘俛俑俚俐俤俥倚倨倔倪倥倅伜俶倡倩倬俾俯們倆偃假會偕偐偈做偖偬偸傀傚傅傴傲僉僊傳僂僖僞僥僭僣僮價僵儉儁儂儖儕儔儚儡儺儷儼儻儿兀兒兌兔兢竸兩兪兮冀冂囘册冉冏冑" +
	"冓冕冖冤冦冢冩冪冫决冱冲冰况冽凅凉凛几處凩凭凰凵凾刄刋刔刎刧刪刮刳刹剏剄剋剌剞剔剪剴剩剳剿剽劍劔劒剱劈劑辨辧劬劭劼劵勁勍勗勞勣勦飭勠勳勵勸勹匆匈甸匍匐匏匕匚匣匯匱匳匸區卆卅丗卉卍凖卞卩卮夘卻卷厂厖厠厦" +
	"厥厮厰厶參簒雙叟曼燮叮叨叭叺吁吽呀听吭吼吮吶吩吝呎咏呵咎呟呱呷呰咒呻咀呶咄咐咆哇咢咸咥咬哄哈咨咫哂咤咾咼哘哥哦唏唔哽哮哭哺哢唹啀啣啌售啜啅啖啗唸唳啝喙喀咯喊喟啻啾喘喞單啼喃喩喇喨嗚嗅嗟嗄嗜嗤嗔嘔嗷嘖嗾" +
	"嗽嘛嗹噎噐營嘴嘶嘲嘸噫噤嘯噬噪嚆嚀嚊嚠嚔嚏嚥嚮嚶嚴囂嚼囁囃囀囈囎囑囓囗囮囹圀囿圄圉圈國圍圓團圖嗇圜圦圷圸坎圻址坏坩埀垈坡坿垉垓垠垳垤垪垰埃埆埔埒埓堊埖埣堋堙堝塲堡塢塋塰毀塒堽塹墅墹墟墫墺壞墻墸墮壅壓壑" +
	"壗壙壘壥壜壤壟壯壺壹壻壼壽夂夊夐夛梦夥夬夭夲夸夾竒奕奐奎奚奘奢奠奧奬奩奸妁妝佞侫妣妲姆姨姜妍姙姚娥娟娑娜娉娚婀婬婉娵娶婢婪媚媼媾嫋嫂媽嫣嫗嫦嫩嫖嫺嫻嬌嬋嬖嬲嫐嬪嬶嬾孃孅孀孑孕孚孛孥孩孰孳孵學斈孺宀它宦" +
	"宸寃寇寉寔寐寤實寢寞寥寫寰寶寳尅將專對尓尠尢尨尸尹屁屆屎屓屐屏孱屬屮乢屶屹岌岑岔妛岫岻岶岼岷峅岾峇峙峩峽峺峭嶌峪崋崕崗嵜崟崛崑崔崢崚崙崘嵌嵒嵎嵋嵬嵳嵶嶇嶄嶂嶢嶝嶬嶮嶽嶐嶷嶼巉巍巓巒巖巛巫已巵帋帚帙帑帛" +
	"帶帷幄幃幀幎幗幔幟幢幤幇幵并幺麼广庠廁廂廈廐廏廖廣廝廚廛廢廡廨廩廬廱廳廰廴廸廾弃弉彝彜弋弑弖弩弭弸彁彈彌彎弯彑彖彗彙彡彭彳彷徃徂彿徊很徑徇從徙徘徠徨徭徼忖忻忤忸忱忝悳忿怡恠怙怐怩怎怱怛怕怫怦怏怺恚恁恪" +
	"恷恟恊恆恍恣恃恤恂恬恫恙悁悍惧悃悚悄悛悖悗悒悧悋惡悸惠惓悴忰悽惆悵惘慍愕愆惶惷愀惴惺愃愡惻惱愍愎慇愾愨愧慊愿愼愬愴愽慂慄慳慷慘慙慚慫慴慯慥慱慟慝慓慵憙憖憇憬憔憚憊憑憫憮懌懊應懷懈懃懆憺懋罹懍懦懣懶懺懴" +
	"懿懽懼懾戀戈戉戍戌戔戛戞戡截戮戰戲戳扁扎扞扣扛扠扨扼抂抉找抒抓抖拔抃抔拗拑抻拏拿拆擔拈拜拌拊拂拇抛拉挌拮拱挧挂挈拯拵捐挾捍搜捏掖掎掀掫捶掣掏掉掟掵捫捩掾揩揀揆揣揉插揶揄搖搴搆搓搦搶攝搗搨搏摧摯摶摎攪撕" +
	"撓撥撩撈撼據擒擅擇撻擘擂擱擧舉擠擡抬擣擯攬擶擴擲擺攀擽攘攜攅攤攣攫攴攵攷收攸畋效敖敕敍敘敞敝敲數斂斃變斛斟斫斷旃旆旁旄旌旒旛旙无旡旱杲昊昃旻杳昵昶昴昜晏晄晉晁晞晝晤晧晨晟晢晰暃暈暎暉暄暘暝曁暹曉暾暼曄" +
	"暸曖曚曠昿曦曩曰曵曷朏朖朞朦朧霸朮朿朶杁朸朷杆杞杠杙杣杤枉杰枩杼杪枌枋枦枡枅枷柯枴柬枳柩枸柤柞柝柢柮枹柎柆柧檜栞框栩桀桍栲桎梳栫桙档桷桿梟梏梭梔條梛梃檮梹桴梵梠梺椏梍桾椁棊椈棘椢椦棡椌棍棔棧棕椶椒椄棗" +
	"棣椥棹棠棯椨椪椚椣椡棆楹楷楜楸楫楔楾楮椹楴椽楙椰楡楞楝榁楪榲榮槐榿槁槓榾槎寨槊槝榻槃榧樮榑榠榜榕榴槞槨樂樛槿權槹槲槧樅榱樞槭樔槫樊樒櫁樣樓橄樌橲樶橸橇橢橙橦橈樸樢檐檍檠檄檢檣檗蘗檻櫃櫂檸檳檬櫞櫑櫟檪櫚" +
	"櫪櫻欅蘖櫺欒欖鬱欟欸欷盜欹飮歇歃歉歐歙歔歛歟歡歸歹歿殀殄殃殍殘殕殞殤殪殫殯殲殱殳殷殼毆毋毓毟毬毫毳毯麾氈氓气氛氤氣汞汕汢汪沂沍沚沁沛汾汨汳沒沐泄泱泓沽泗泅泝沮沱沾沺泛泯泙泪洟衍洶洫洽洸洙洵洳洒洌浣涓浤" +
	"浚浹浙涎涕濤涅淹渕渊涵淇淦涸淆淬淞淌淨淒淅淺淙淤淕淪淮渭湮渮渙湲湟渾渣湫渫湶湍渟湃渺湎渤滿渝游溂溪溘滉溷滓溽溯滄溲滔滕溏溥滂溟潁漑灌滬滸滾漿滲漱滯漲滌漾漓滷澆潺潸澁澀潯潛濳潭澂潼潘澎澑濂潦澳澣澡澤澹濆" +
	"澪濟濕濬濔濘濱濮濛瀉瀋濺瀑瀁瀏濾瀛瀚潴瀝瀘瀟瀰瀾瀲灑灣炙炒炯烱炬炸炳炮烟烋烝烙焉烽焜焙煥煕熈煦煢煌煖煬熏燻熄熕熨熬燗熹熾燒燉燔燎燠燬燧燵燼燹燿爍爐爛爨爭爬爰爲爻爼爿牀牆牋牘牴牾犂犁犇犒犖犢犧犹犲狃狆狄" +
	"狎狒狢狠狡狹狷倏猗猊猜猖猝猴猯猩猥猾獎獏默獗獪獨獰獸獵獻獺珈玳珎玻珀珥珮珞璢琅瑯琥珸琲琺瑕琿瑟瑙瑁瑜瑩瑰瑣瑪瑶瑾璋璞璧瓊瓏瓔珱瓠瓣瓧瓩瓮瓲瓰瓱瓸瓷甄甃甅甌甎甍甕甓甞甦甬甼畄畍畊畉畛畆畚畩畤畧畫畭畸當疆" +
	"疇畴疊疉疂疔疚疝疥疣痂疳痃疵疽疸疼疱痍痊痒痙痣痞痾痿痼瘁痰痺痲痳瘋瘍瘉瘟瘧瘠瘡瘢瘤瘴瘰瘻癇癈癆癜癘癡癢癨癩癪癧癬癰癲癶癸發皀皃皈皋皎皖皓皙皚皰皴皸皹皺盂盍盖盒盞盡盥盧盪蘯盻眈眇眄眩眤眞眥眦眛眷眸睇睚睨" +
	"睫睛睥睿睾睹瞎瞋瞑瞠瞞瞰瞶瞹瞿瞼瞽瞻矇矍矗矚矜矣矮矼砌砒礦砠礪硅碎硴碆硼碚碌碣碵碪碯磑磆磋磔碾碼磅磊磬磧磚磽磴礇礒礑礙礬礫祀祠祗祟祚祕祓祺祿禊禝禧齋禪禮禳禹禺秉秕秧秬秡秣稈稍稘稙稠稟禀稱稻稾稷穃穗穉穡" +
	"穢穩龝穰穹穽窈窗窕窘窖窩竈窰窶竅竄窿邃竇竊竍竏竕竓站竚竝竡竢竦竭竰笂笏笊笆笳笘笙笞笵笨笶筐筺笄筍笋筌筅筵筥筴筧筰筱筬筮箝箘箟箍箜箚箋箒箏筝箙篋篁篌篏箴篆篝篩簑簔篦篥籠簀簇簓篳篷簗簍篶簣簧簪簟簷簫簽籌籃" +
	"籔籏籀籐籘籟籤籖籥籬籵粃粐粤粭粢粫粡粨粳粲粱粮粹粽糀糅糂糘糒糜糢鬻糯糲糴糶糺紆紂紜紕紊絅絋紮紲紿紵絆絳絖絎絲絨絮絏絣經綉絛綏絽綛綺綮綣綵緇綽綫總綢綯緜綸綟綰緘緝緤緞緻緲緡縅縊縣縡縒縱縟縉縋縢繆繦縻縵縹" +
	"繃縷縲縺繧繝繖繞繙繚繹繪繩繼繻纃緕繽辮繿纈纉續纒纐纓纔纖纎纛纜缸缺罅罌罍罎罐网罕罔罘罟罠罨罩罧罸羂羆羃羈羇羌羔羞羝羚羣羯羲羹羮羶羸譱翅翆翊翕翔翡翦翩翳翹飜耆耄耋耒耘耙耜耡耨耿耻聊聆聒聘聚聟聢聨聳聲聰聶" +
	"聹聽聿肄肆肅肛肓肚肭冐肬胛胥胙胝胄胚胖脉胯胱脛脩脣脯腋隋腆脾腓腑胼腱腮腥腦腴膃膈膊膀膂膠膕膤膣腟膓膩膰膵膾膸膽臀臂膺臉臍臑臙臘臈臚臟臠臧臺臻臾舁舂舅與舊舍舐舖舩舫舸舳艀艙艘艝艚艟艤艢艨艪艫舮艱艷艸艾芍" +
	"芒芫芟芻芬苡苣苟苒苴苳苺莓范苻苹苞茆苜茉苙茵茴茖茲茱荀茹荐荅茯茫茗茘莅莚莪莟莢莖茣莎莇莊荼莵荳荵莠莉莨菴萓菫菎菽萃菘萋菁菷萇菠菲萍萢萠莽萸蔆菻葭萪萼蕚蒄葷葫蒭葮蒂葩葆萬葯葹萵蓊葢蒹蒿蒟蓙蓍蒻蓚蓐蓁蓆蓖" +
	"蒡蔡蓿蓴蔗蔘蔬蔟蔕蔔蓼蕀蕣蕘蕈蕁蘂蕋蕕薀薤薈薑薊薨蕭薔薛藪薇薜蕷蕾薐藉薺藏薹藐藕藝藥藜藹蘊蘓蘋藾藺蘆蘢蘚蘰蘿虍乕虔號虧虱蚓蚣蚩蚪蚋蚌蚶蚯蛄蛆蚰蛉蠣蚫蛔蛞蛩蛬蛟蛛蛯蜒蜆蜈蜀蜃蛻蜑蜉蜍蛹蜊蜴蜿蜷蜻蜥蜩蜚蝠" +
	"蝟蝸蝌蝎蝴蝗蝨蝮蝙蝓蝣蝪蠅螢螟螂螯蟋螽蟀蟐雖螫蟄螳蟇蟆螻蟯蟲蟠蠏蠍蟾蟶蟷蠎蟒蠑蠖蠕蠢蠡蠱蠶蠹蠧蠻衄衂衒衙衞衢衫袁衾袞衵衽袵衲袂袗袒袮袙袢袍袤袰袿袱裃裄裔裘裙裝裹褂裼裴裨裲褄褌褊褓襃褞褥褪褫襁襄褻褶褸襌" +
	"褝襠襞襦襤襭襪襯襴襷襾覃覈覊覓覘覡覩覦覬覯覲覺覽覿觀觚觜觝觧觴觸訃訖訐訌訛訝訥訶詁詛詒詆詈詼詭詬詢誅誂誄誨誡誑誥誦誚誣諄諍諂諚諫諳諧諤諱謔諠諢諷諞諛謌謇謚諡謖謐謗謠謳鞫謦謫謾謨譁譌譏譎證譖譛譚譫譟譬譯" +
	"譴譽讀讌讎讒讓讖讙讚谺豁谿豈豌豎豐豕豢豬豸豺貂貉貅貊貍貎貔豼貘戝貭貪貽貲貳貮貶賈賁賤賣賚賽賺賻贄贅贊贇贏贍贐齎贓賍贔贖赧赭赱赳趁趙跂趾趺跏跚跖跌跛跋跪跫跟跣跼踈踉跿踝踞踐踟蹂踵踰踴蹊蹇蹉蹌蹐蹈蹙蹤蹠踪" +
	"蹣蹕蹶蹲蹼躁躇躅躄躋躊躓躑躔躙躪躡躬躰軆躱躾軅軈軋軛軣軼軻軫軾輊輅輕輒輙輓輜輟輛輌輦輳輻輹轅轂輾轌轉轆轎轗轜轢轣轤辜辟辣辭辯辷迚迥迢迪迯邇迴逅迹迺逑逕逡逍逞逖逋逧逶逵逹迸遏遐遑遒逎遉逾遖遘遞遨遯遶隨遲" +
	"邂遽邁邀邊邉邏邨邯邱邵郢郤扈郛鄂鄒鄙鄲鄰酊酖酘酣酥酩酳酲醋醉醂醢醫醯醪醵醴醺釀釁釉釋釐釖釟釡釛釼釵釶鈞釿鈔鈬鈕鈑鉞鉗鉅鉉鉤鉈銕鈿鉋鉐銜銖銓銛鉚鋏銹銷鋩錏鋺鍄錮錙錢錚錣錺錵錻鍜鍠鍼鍮鍖鎰鎬鎭鎔鎹鏖鏗鏨鏥" +
	"鏘鏃鏝鏐鏈鏤鐚鐔鐓鐃鐇鐐鐶鐫鐵鐡鐺鑁鑒鑄鑛鑠鑢鑞鑪鈩鑰鑵鑷鑽鑚鑼鑾钁鑿閂閇閊閔閖閘閙閠閨閧閭閼閻閹閾闊濶闃闍闌闕闔闖關闡闥闢阡阨阮阯陂陌陏陋陷陜陞陝陟陦陲陬隍隘隕隗險隧隱隲隰隴隶隸隹雎雋雉雍襍雜霍雕雹" +
	"霄霆霈霓霎霑霏霖霙霤霪霰霹霽霾靄靆靈靂靉靜靠靤靦靨勒靫靱靹鞅靼鞁靺鞆鞋鞏鞐鞜鞨鞦鞣鞳鞴韃韆韈韋韜韭齏韲竟韶韵頏頌頸頤頡頷頽顆顏顋顫顯顰顱顴顳颪颯颱颶飄飃飆飩飫餃餉餒餔餘餡餝餞餤餠餬餮餽餾饂饉饅饐饋饑饒" +
	"饌饕馗馘馥馭馮馼駟駛駝駘駑駭駮駱駲駻駸騁騏騅駢騙騫騷驅驂驀驃騾驕驍驛驗驟驢驥驤驩驫驪骭骰骼髀髏髑髓體髞髟髢髣髦髯髫髮髴髱髷髻鬆鬘鬚鬟鬢鬣鬥鬧鬨鬩鬪鬮鬯鬲魄魃魏魍魎魑魘魴鮓鮃鮑鮖鮗鮟鮠鮨鮴鯀鯊鮹鯆鯏鯑鯒" +
	"鯣鯢鯤鯔鯡鰺鯲鯱鯰鰕鰔鰉鰓鰌鰆鰈鰒鰊鰄鰮鰛鰥鰤鰡鰰鱇鰲鱆鰾鱚鱠鱧鱶鱸鳧鳬鳰鴉鴈鳫鴃鴆鴪鴦鶯鴣鴟鵄鴕鴒鵁鴿鴾鵆鵈鵝鵞鵤鵑鵐鵙鵲鶉鶇鶫鵯鵺鶚鶤鶩鶲鷄鷁鶻鶸鶺鷆鷏鷂鷙鷓鷸鷦鷭鷯鷽鸚鸛鸞鹵鹹鹽麁麈麋麌麒麕麑麝" +
	"麥麩麸麪麭靡黌黎黏黐黔黜點黝黠黥黨黯黴黶黷黹黻黼黽鼇鼈皷鼕鼡鼬鼾齊齒齔齣齟齠齡齦齧齬齪齷齲齶龕龜龠堯槇遙瑤凜熙"
