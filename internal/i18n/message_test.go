package i18n

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// wireDirs are the packages that run in another process and write Chinese
// for Message to translate: the privileged helper and the capture agent.
var wireDirs = []string{"internal/platform/helper/protocol", "internal/platform/helper/service", "internal/capture/agent"}

// toolDirs are programs run while developing, not part of the app.
var toolDirs = []string{"internal/profile/internal", "internal/app/remote/apigen", "internal/rpc/rpctest"}

// wireKeys returns the wire keys lang has entries for itself.
func wireKeys(lang string) map[string]bool {
	out := map[string]bool{}
	for _, fn := range catalogOf(lang).wireLoaders {
		for k := range fn() {
			out[k] = true
		}
	}
	return out
}

// TestWireTexts fails when the helper or the capture agent has a Chinese
// text Message cannot say in a language the app ships, and when a wire key
// of any language matches none of their texts. A text put together with +
// has the key with a verb for the rest ("X: " + err: "X: %s").
func TestWireTexts(t *testing.T) {
	type text struct{ at, s string }
	var texts []text
	all := strings.Builder{}
	for _, dir := range wireDirs {
		files, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(dir), "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no sources in %s: %v", dir, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil || !hasCJK(s) {
					return true
				}
				all.WriteString(s + "\x00")
				texts = append(texts, text{fset.Position(lit.Pos()).String(), s})
				return true
			})
		}
	}
	for _, lang := range translations() {
		t.Run(lang, func(t *testing.T) {
			keys, table := wireKeys(lang), catalogOf(lang).table()
			var frags []string
			for k := range keys {
				frags = append(frags, verbRe.Split(k, -1)...)
			}
			for _, x := range texts {
				_, has := table[x.s]
				if !shipped(lang) || has && (keys[x.s] || !verbRe.MatchString(x.s)) || slices.Contains(frags, x.s) {
					continue
				}
				t.Errorf("%s: no wire entry for %q (%s_wire_*.go)", x.at, x.s, lang)
			}
			for k := range keys {
				for _, fr := range verbRe.Split(k, -1) {
					// "X：" may be the text X with "：" + the rest after it.
					if hasCJK(fr) && !strings.Contains(all.String(), strings.TrimSuffix(fr, "：")) {
						t.Errorf("wire entry %q matches no text of the helper or the capture agent", k)
						break
					}
				}
			}
			// The same wire keys as English: one registered as a plain entry
			// would be said in English once formatted.
			wire := wireKeys(EN)
			for k := range table {
				if wire[k] && !keys[k] {
					t.Errorf("%q is a wire key: pass its table to registerWire", k)
				}
			}
		})
	}
}

func TestMessage(t *testing.T) {
	t.Cleanup(func() { SetLang(ZH) })
	in := "写入配置失败: 文件类型或属主不安全: 属主 501"
	if got := Message(in); got != in {
		t.Errorf("Chinese: %q", got)
	}
	SetLang(EN)
	for in, want := range map[string]string{
		"":             "",
		"EOF":          "EOF",
		"客户端未接受证书":     "The client did not accept the certificate",
		"内核未登记的说法 abc": "内核未登记的说法 abc",
		in:             "Failed to write the config: Unsafe file type or owner: owner 501",
		"客户端未接受证书：remote error: tls: unknown certificate": "The client did not accept the certificate: remote error: tls: unknown certificate",
		"工作目录必须是绝对路径: data":                               "Work directory: must be an absolute path: data",
		"Mihomo 意外退出（退出码 0）":                              "Mihomo quit unexpectedly (exit code 0)",
		"启动 Mihomo 失败: fork/exec /a b: no such file":      "Failed to start Mihomo: fork/exec /a b: no such file",
	} {
		if got := Message(in); got != want {
			t.Errorf("Message(%q) = %q, want %q", in, got, want)
		}
	}
	cause := errors.New("请求过长")
	err := fmt.Errorf("x: %w", Foreign(cause))
	if !errors.Is(err, cause) || hasCJK(err.Error()) {
		t.Errorf("Foreign: %v", err)
	}
	if Foreign(nil) != nil {
		t.Error("Foreign(nil) must be nil")
	}
}

// TestMessageFollowsLanguage: what Message remembers of a text belongs to
// the language it was said in.
func TestMessageFollowsLanguage(t *testing.T) {
	const wrapped = "写入配置失败: %w"
	useTable(t, JA, nil, map[string]string{wrapped: "設定を書き込めませんでした: %w"})
	useTable(t, KO, nil, map[string]string{wrapped: "설정을 쓰지 못했습니다: %w"})
	in := "写入配置失败: 文件类型或属主不安全: 属主 501"
	inner := "Unsafe file type or owner: owner 501" // no entry of their own
	for range 2 {
		for lang, want := range map[string]string{
			ZH: in,
			EN: "Failed to write the config: " + inner,
			JA: "設定を書き込めませんでした: " + inner,
			KO: "설정을 쓰지 못했습니다: " + inner,
		} {
			SetLang(lang)
			if got := Message(in); got != want {
				t.Errorf("Message in %s = %q, want %q", lang, got, want)
			}
		}
	}
	SetLang(JA)
	if got := MessageIn("ReferenceError: 写入配置失败: x at 1", []string{wrapped}); got != "ReferenceError: 設定を書き込めませんでした: x at 1" {
		t.Errorf("MessageIn: %q", got)
	}
}

// TestEveryWireKeyTranslates formats each wire key with plain arguments and
// reads it back: a more general key must not take its texts.
func TestEveryWireKeyTranslates(t *testing.T) {
	t.Cleanup(func() { SetLang(ZH) })
	for _, lang := range translations() {
		SetLang(lang)
		for k := range wireKeys(lang) {
			var args []string
			text := verbRe.ReplaceAllStringFunc(k, func(v string) string {
				if v == "%%" {
					return "%"
				}
				args = append(args, "arg"+strconv.Itoa(len(args)+1))
				return args[len(args)-1]
			})
			if got, want := Message(text), fill(catalogOf(lang).table()[k], args); got != want {
				t.Errorf("%s: Message(%q) = %q, want %q", lang, text, got, want)
			}
		}
	}
}
