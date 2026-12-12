package profile

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"lanflow/internal/model"
)

// runScriptOn runs script on doc and reports the error and how long it took.
func runScriptOn(t *testing.T, doc, script string) (*yaml.Node, time.Duration, error) {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, err := applyScript(script, "p", root.Content[0], nil)
	return out, time.Since(start), err
}

// TestScriptHostileReturnValue: a getter on the returned object runs inside
// goja's guard, so a throw is an error and a loop is a timeout, not a panic.
func TestScriptHostileReturnValue(t *testing.T) {
	old := scriptTimeout
	scriptTimeout = 300 * time.Millisecond
	t.Cleanup(func() { scriptTimeout = old })
	for name, script := range map[string]string{
		"throwing getter": `function main(c){ return {get a(){ throw new Error("boom") }} }`,
		"looping getter":  `function main(c){ return {get a(){ while(true){} }} }`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := runScriptOn(t, "a: 1\n", script)
			if err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

// TestScriptNativeLimits: built-ins that do a lot in one native call (where
// goja checks no interrupt) are capped, and every run returns within its
// budget even so.
func TestScriptNativeLimits(t *testing.T) {
	old := scriptTimeout
	scriptTimeout = time.Second
	t.Cleanup(func() { scriptTimeout = old })
	budget := scriptTimeout + scriptGrace + 500*time.Millisecond
	for name, body := range map[string]string{
		"array fill":     `new Array(1e9).fill(0)`,
		"array from":     `Array.from({length: 1e9})`,
		"sparse join":    `new Array(1e8).join("x")`,
		"sparse indexOf": `var a = []; a.length = 4294967295; a.indexOf(1)`,
		"string repeat":  `"x".repeat(2 ** 30)`,
		"string padEnd":  `"x".padEnd(2 ** 30)`,
		"replaceAll":     `"a".repeat(1e6).replaceAll("a", "b".repeat(1e4))`,
		"array buffer":   `new ArrayBuffer(2 ** 33)`,
		"typed array":    `new Float64Array(2 ** 30)`,
		// The original constructor and the prototype methods reach the same
		// allocation as the guarded globals, and a string or array-like argument
		// is converted by goja after the check.
		"prototype ctor":   `new ArrayBuffer.prototype.constructor(2 ** 33)`,
		"string length":    `new Uint8Array("134217728")`,
		"array-like":       `new Uint8Array({length: 2 ** 30})`,
		"valueOf length":   `new ArrayBuffer({valueOf: function () { return 2 ** 33 }})`,
		"buffer transfer":  `new ArrayBuffer(8).transfer(2 ** 33)`,
		"buffer transfer2": `new ArrayBuffer(8).transferToFixedLength(2 ** 33)`,
		"backtracking":     `/(a+)+$/.test("a".repeat(40) + "b"); /^(\w+\s?)*$/.test("a ".repeat(30) + "!")`,
		"busy loop":        `while (true) {}`,
		"deep return":      `var o = {}; for (var i = 0; i < 100000; i++) o = {o: o}; c.deep = o`,
		"big join":         `var s = "x".repeat(4e6); var a = Array(1e6).fill(s); a.join("")`,
	} {
		t.Run(name, func(t *testing.T) {
			_, took, err := runScriptOn(t, "a: 1\n", "function main(c){ "+body+"; return c }")
			if took > budget {
				t.Errorf("took %s, budget %s", took, budget)
			}
			if name == "backtracking" {
				return // regexp2 gives up after its timeout; the result does not matter
			}
			if err == nil {
				t.Errorf("want an error")
			}
		})
	}
}

// TestScriptHeapWatch: a script that keeps allocating is stopped by the heap
// watch before its time is up.
func TestScriptHeapWatch(t *testing.T) {
	oldHeap := scriptMaxHeap
	oldTimeout := scriptTimeout
	scriptMaxHeap, scriptTimeout = 32<<20, 30*time.Second
	t.Cleanup(func() { scriptMaxHeap, scriptTimeout = oldHeap, oldTimeout })
	_, _, err := runScriptOn(t, "a: 1\n", `function main(c){ var s = "x".repeat(4e6), a = []; while (true) a.push(s + a.length); }`)
	if err == nil || !strings.Contains(err.Error(), "内存") {
		t.Fatalf("err = %v, want the memory limit", err)
	}
}

// TestScriptKeepsUntouchedValues: values the script did not touch come back
// as written — numbers in other spellings, big integers, dates, .inf, quoting
// and comments — while the change it made lands.
func TestScriptKeepsUntouchedValues(t *testing.T) {
	sub := `# 订阅
port: 7890
proxies:
  - {name: a, type: vless, server: s.example.com, port: 0443, uuid: x, short-id: 01234567, password: 012345}
  - name: b
    type: ss
    server: t.example.com
    port: 8388
    password: 1e5 # 科学计数法
    cipher: aes-128-gcm
big: 12345678901234567890
safe: 9007199254740993
float: 1.10
hex: 0x10
inf: .inf
date: 2001-01-01
quoted: "yes"
rules:
  - MATCH,DIRECT
`
	script := `function main(c){ c.rules.unshift("DOMAIN,example.com,DIRECT"); c.proxies.push({name: "c", type: "ss", server: "u", port: 1, password: "p", cipher: "aes-128-gcm"}); return c }`
	in := Input{Subscription: []byte(sub), SubName: "s", Overrides: []Layer{{Name: "脚本", Type: model.OverrideJS, Text: script}},
		Managed: Managed{MixedPort: 7890, Mode: model.ModeRule, LogLevel: "info"}}
	out, err := Compose(in)
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	text := string(out.YAML)
	for _, want := range []string{"port: 0443", "short-id: 01234567", "password: 012345", "password: 1e5",
		"big: 12345678901234567890", "safe: 9007199254740993", "float: 1.10", "hex: 0x10", "inf: .inf",
		"date: 2001-01-01", `quoted: "yes"`, "DOMAIN,example.com,DIRECT", "name: c"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}

// TestScriptKeepsSpellingAcrossReorder: a proxy is paired by its name, so a
// script that reorders the list keeps each proxy's own spelling; an item the
// script renamed is paired in order, so adding another one does not turn
// "012345" (octal to a YAML parser) into "5349".
func TestScriptKeepsSpellingAcrossReorder(t *testing.T) {
	sub := `proxies:
  - {name: a, type: ss, server: s.example.com, port: 8388, password: 012345, cipher: aes-128-gcm}
  - {name: b, type: ss, server: t.example.com, port: 8388, password: 0777, cipher: aes-128-gcm}
rules:
  - MATCH,DIRECT
`
	for name, script := range map[string]string{
		"swap":           `function main(c){ var p = c.proxies; c.proxies = [p[1], p[0]]; return c }`,
		"rename and add": `function main(c){ c.proxies[0].name = "a2"; c.proxies.push({name: "c", type: "ss", server: "u", port: 1, password: "p", cipher: "aes-128-gcm"}); return c }`,
	} {
		t.Run(name, func(t *testing.T) {
			in := Input{Subscription: []byte(sub), SubName: "s", Overrides: []Layer{{Name: "脚本", Type: model.OverrideJS, Text: script}},
				Managed: Managed{MixedPort: 7890, Mode: model.ModeRule, LogLevel: "info"}}
			out, err := Compose(in)
			if err != nil {
				t.Fatalf("Compose: %v", err)
			}
			text := string(out.YAML)
			for _, want := range []string{"password: 012345", "password: 0777"} {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in\n%s", want, text)
				}
			}
			for _, bad := range []string{"password: 5349", "password: 511"} {
				if strings.Contains(text, bad) {
					t.Errorf("rewritten to %q in\n%s", bad, text)
				}
			}
		})
	}
}

func TestCheckOverrideScriptMain(t *testing.T) {
	for _, s := range []string{
		"function main(c) { return c }",
		"const main = (c) => c",
		"let main = function (c) { return c }",
		"var main = c => c",
		"main = function (c) { return c }",
		"globalThis.main = c => c",
		"this.main = c => c",
		"main = async c => c",
	} {
		if err := CheckOverrideScript(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{
		"// function main(c) { return c }\nfunction other(c) { return c }",
		`var doc = "function main(c) {}";`,
		"function wrap() { function main(c) { return c } }",
	} {
		if err := CheckOverrideScript(s); err == nil {
			t.Errorf("%q: want 没有定义 main", s)
		}
	}
}
