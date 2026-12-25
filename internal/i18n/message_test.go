package i18n

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// wireDirs are the packages that run in another process and write Chinese
// for Message to translate: the privileged helper and the capture agent.
var wireDirs = []string{"internal/platform/helper/protocol", "internal/platform/helper/service", "internal/capture/agent"}

// toolDirs are programs run while developing, not part of the app.
var toolDirs = []string{"internal/profile/internal", "internal/app/remote/apigen", "internal/rpc/rpctest"}

func wireKeys() map[string]bool {
	out := map[string]bool{}
	for _, fn := range wireLoaders {
		for k := range fn() {
			out[k] = true
		}
	}
	return out
}

// TestWireTexts fails when the helper or the capture agent has a Chinese
// text Message cannot translate, and when a wire key matches none of their
// texts. A text put together with + has the key with a verb for the rest
// ("X: " + err: "X: %s").
func TestWireTexts(t *testing.T) {
	keys, all := wireKeys(), strings.Builder{}
	var frags []string
	for k := range keys {
		frags = append(frags, verbRe.Split(k, -1)...)
	}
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
				if Has(s) && (keys[s] || !verbRe.MatchString(s)) {
					return true
				}
				for _, fr := range frags {
					if fr == s {
						return true
					}
				}
				t.Errorf("%s: no wire entry for %q (en_wire_*.go)", fset.Position(lit.Pos()), s)
				return true
			})
		}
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

// TestEveryWireKeyTranslates formats each wire key with plain arguments and
// reads it back: a more general key must not take its texts.
func TestEveryWireKeyTranslates(t *testing.T) {
	t.Cleanup(func() { SetLang(ZH) })
	SetLang(EN)
	for k := range wireKeys() {
		n := 0
		text := verbRe.ReplaceAllStringFunc(k, func(v string) string {
			if v == "%%" {
				return "%"
			}
			n++
			return "arg" + strconv.Itoa(n)
		})
		got := Message(text)
		if hasCJK(got) {
			t.Errorf("Message(%q) = %q", text, got)
		}
		for i := 1; i <= n; i++ {
			if !strings.Contains(got, "arg"+strconv.Itoa(i)) {
				t.Errorf("Message(%q) = %q lost argument %d", text, got, i)
			}
		}
	}
}
