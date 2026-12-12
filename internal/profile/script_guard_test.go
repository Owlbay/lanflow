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
		// The check and the engine each converted the argument, so an object
		"backtracking": `/(a+)+$/.test("a".repeat(40) + "b"); /^(\w+\s?)*$/.test("a ".repeat(30) + "!")`,
		"busy loop":    `while (true) {}`,
		"deep return":  `var o = {}; for (var i = 0; i < 100000; i++) o = {o: o}; c.deep = o`,
		"big join":     `var s = "x".repeat(4e6); var a = Array(1e6).fill(s); a.join("")`,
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

// TestScriptCtorArgumentReadOnce: the constructor reads its argument once, here,
// and hands the engine a value it will not evaluate again — a second read is how
// an object used to answer small to the check and large to the engine.
func TestScriptCtorArgumentReadOnce(t *testing.T) {
	// An object answering small to the check and large to the engine would
	// allocate past the cap: the constructor hands the engine the number it
	// verified instead, so the buffer keeps that size. 68157440 is 65 MiB, over
	// the cap and small enough to leave the test process alive on a regression.
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var i = 0;
  var ab = new ArrayBuffer({ valueOf: function () { return i++ ? 68157440 : 1 } });
  if (ab.byteLength !== 1) throw new Error("new 申请了 " + ab.byteLength + " 字节");
  if (i !== 1) throw new Error("valueOf 读了 " + i + " 次");
  var j = 0;
  var t = new ArrayBuffer(8).transfer({ valueOf: function () { return j++ ? 68157440 : 8 } });
  if (t.byteLength !== 8) throw new Error("transfer 申请了 " + t.byteLength + " 字节");
  if (j !== 1) throw new Error("valueOf 读了 " + j + " 次");
  return c;
}`); err != nil {
		t.Fatalf("双次求值: %v", err)
	}
	// The number it does read is checked whatever object carries it: a buffer
	// with its own valueOf cannot ask for more than the cap either.
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var ab = new ArrayBuffer(8);
  ab.valueOf = function () { return 68157440 };
  new ArrayBuffer(ab);
  return c;
}`); err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatalf("err = %v, want the size limit", err)
	}
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var i = 0;
  var n = new Uint8Array({ get length() { return i++ ? 68157440 : 2 } });
  if (n.length !== 2) throw new Error("长度被放大: " + n.length);
  if (i !== 1) throw new Error("length 读了 " + i + " 次");
  return c;
}`); err != nil {
		t.Fatalf("array-like 源: %v", err)
	}
	// A source that already holds its length keeps working.
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var arr = new Uint8Array([1, 2, 3]);
  var bv = new Uint8Array(new ArrayBuffer(4));
  var tv = new Uint8Array(new Uint8Array(4));
  var al = new Uint8Array({ length: 3, 0: 1, 1: 2, 2: 3 });
  if (arr.length !== 3 || arr[2] !== 3) throw new Error("数组源");
  if (bv.length !== 4) throw new Error("ArrayBuffer 源");
  if (tv.length !== 4) throw new Error("typed array 源");
  if (al.length !== 3 || al[2] !== 3) throw new Error("array-like 源");
  return c;
}`); err != nil {
		t.Fatalf("视图源: %v", err)
	}
}

// TestScriptKeepsSpellingOnUnshift: a list without names has no name to pair by,
// so it pairs by content — an item the script shifted down keeps "012345"
// instead of coming back as the number a YAML parser makes of it (5349).
func TestScriptKeepsSpellingOnUnshift(t *testing.T) {
	in := Input{Subscription: []byte("custom: [012345, 0777]\n"), SubName: "s",
		Overrides: []Layer{{Name: "脚本", Type: model.OverrideJS, Text: `function main(c){ c.custom.unshift("new"); return c }`}},
		Managed:   Managed{MixedPort: 7890, Mode: model.ModeRule, LogLevel: "info"}}
	out, err := Compose(in)
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	text := string(out.YAML)
	for _, want := range []string{"012345", "0777", "new"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	for _, bad := range []string{"5349", "511"} {
		if strings.Contains(text, bad) {
			t.Errorf("rewritten to %q in\n%s", bad, text)
		}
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
