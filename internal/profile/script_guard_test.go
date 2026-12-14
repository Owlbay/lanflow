package profile

import (
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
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
		// apply and its siblings hand goja an argument list, and goja reserves
		// room for its length at once. 4 Mi arguments are 64 MiB for goja: over
		// the cap, and small enough to leave the test process alive on a
		// regression.
		"apply list":        `(function () {}).apply(null, {length: 4194304})`,
		"reflect apply":     `Reflect.apply(function () {}, null, {length: 4194304})`,
		"reflect construct": `Reflect.construct(Array, {length: 4194304})`,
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

// TestScriptApplyArgumentList: apply, Reflect.apply and Reflect.construct get
// a copy of their argument list, so a length that answers small to the check
// and large to goja cannot ask for gigabytes, and a list is capped like any
// other array. The calls a script makes keep their meaning.
func TestScriptApplyArgumentList(t *testing.T) {
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var list = function () { return Array.prototype.slice.call(arguments).join(",") };
  function want(got, w) { if (got !== w) throw new Error("得到 " + got + "，应为 " + w) }
  want(list.apply(null, [1, 2, 3]), "1,2,3");
  want(list.apply(null, {length: 2, 0: "a", 1: "b"}), "a,b");
  // goja does not turn a string into a list of characters: it is refused as
  // before.
  try { list.apply(null, "ab"); throw new Error("字符串不该被展开") } catch (e) { want(e.name, "TypeError"); }
  want(list.apply(null), "");
  want(list.apply(null, null), "");
  want(list.apply(null, [1, , 3]), "1,,3");
  want(list.apply(null, {length: 2.9, 0: 1, 1: 2, 2: 3}), "1,2");
  want(list.apply(null, new Float64Array([1.5, 2.5])), "1.5,2.5");
  want(String(Math.max.apply(null, [3, 9, 4])), "9");
  want(String.fromCharCode.apply(null, new Uint8Array([104, 105])), "hi");
  want((function () { return list.apply(null, arguments) })(7, 8), "7,8");
  want(list.bind(null).apply(null, [1, 2]), "1,2");
  want(Function.prototype.apply.call(list, null, [1, 2]), "1,2");
  var kept = {};
  want(String((function (x) { return x === kept }).apply(null, [kept])), "true");
  want(String((function () { return this === kept }).apply(kept, [])), "true");
  want(Reflect.apply(list, null, [1, 2]), "1,2");
  want(String(Reflect.construct(Array, [3]).length), "3");
  want(Reflect.construct(Array, [4, 5]).join(","), "4,5");
  class Sub extends Array {}
  var made = Reflect.construct(Array, [5], Sub);
  want(String(made instanceof Sub), "true");
  want(String(made.length), "5");
  want(Function.prototype.apply.length + "/" + Reflect.apply.length + "/" + Reflect.construct.length, "2/3/2");
  return c;
}`); err != nil {
		t.Errorf("平常的调用: %v", err)
	}
	// The length is read once, here, and goja gets the copy: it has no getter
	// to read again. The second answer is over the cap and still small enough
	// to leave the test process alive on a regression.
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var reads = 0;
  var got = (function () { return arguments.length + ":" + arguments[0] + "," + arguments[1] }).apply(null,
    {get length() { return reads++ ? 1 << 22 : 2 }, 0: 5, 1: 6});
  if (got !== "2:5,6" || reads !== 1) throw new Error("得到 " + got + "，length 读了 " + reads + " 次");
  return c;
}`); err != nil {
		t.Errorf("二次求值: %v", err)
	}
	// A view goja still reads through its internal slot is handed over as it
	// is: a "length" planted on Object.prototype is not consulted for it.
	if _, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  Object.defineProperty(Object.prototype, "length", {get: function () { throw new Error("读了继承的 length") }, configurable: true});
  var s = String.fromCharCode.apply(null, new Uint8Array([104, 105]));
  if (s !== "hi") throw new Error("得到 " + s);
  return c;
}`); err != nil {
		t.Errorf("原样的视图: %v", err)
	}
	// A list is capped like any other array, and a length that is not a plain
	// slot of the list itself is never taken at its word: with low limits each
	// of these is refused instead of being handed over.
	for name, body := range map[string]string{
		"array-like":           `(function () {}).apply(null, {length: 64})`,
		"reflect apply":        `Reflect.apply(function () {}, null, {length: 64})`,
		"reflect construct":    `Reflect.construct(Array, {length: 64})`,
		"inherited length":     `Object.prototype.length = 64; (function () {}).apply(null, {})`,
		"arguments":            `(function () { return (function () {}).apply(null, arguments) }).apply(null, {length: 64})`,
		"own length on a view": `var t = new Uint8Array(2); Object.defineProperty(t, "length", {value: 64, configurable: true}); (function () {}).apply(null, t)`,
		"replaced view getter": `Object.defineProperty(Object.getPrototypeOf(Uint8Array.prototype), "length", {get: function () { return 64 }, configurable: true}); (function () {}).apply(null, new Uint8Array(2))`,
		"view off its chain":   `var mid = Object.create(Object.getPrototypeOf(Uint8Array.prototype)); Object.defineProperty(mid, "length", {get: function () { return 64 }, configurable: true}); Object.setPrototypeOf(Uint8Array.prototype, mid); (function () {}).apply(null, new Uint8Array(2))`,
	} {
		t.Run(name, func(t *testing.T) {
			err := runGuardsWithLimits(t, 1024, 16, 32, body)
			if err == nil || !strings.Contains(err.Error(), "过大") {
				t.Errorf("err = %v, want the size limit", err)
			}
		})
	}
}

// 同名节点不能抢走另一项的原始拼写。逐个检查脚本处理后的顺序和标量值。
func TestScriptDuplicateNameSpelling(t *testing.T) {
	const sub = "custom: [{name: a, id: x, code: 012345}, {name: a, id: y, code: 0777}]\n"
	for _, tc := range []struct{ name, script, want string }{
		{"删除首项", `p.shift()`, "y:0777"},
		{"同名重排", `p.reverse()`, "y:0777,x:012345"},
		{"主动改值", `p.reverse(); p[1].code = 42`, "y:0777,x:42"},
		{"仅输出重名", `p.shift(); p.unshift({name:"a", id:"z", code:7})`, "z:7,y:0777"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := sub
			if tc.name == "仅输出重名" {
				doc = strings.Replace(sub, "name: a", "name: b", 1)
			}
			out, err := Compose(Input{Subscription: []byte(doc), Managed: Managed{MixedPort: 7890, Mode: model.ModeRule, LogLevel: "info"},
				Overrides: []Layer{{Name: "脚本", Type: model.OverrideJS, Text: `function main(c){ var p=c.custom; ` + tc.script + `; return c }`}}})
			if err != nil {
				t.Fatal(err)
			}
			root, err := parseDoc(out.YAML)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, node := range mapGet(root, "custom").Content {
				got = append(got, mapGet(node, "id").Value+":"+mapGet(node, "code").Value)
			}
			if strings.Join(got, ",") != tc.want {
				t.Fatalf("节点顺序或拼写异常，得到 %v，期望 %s", got, tc.want)
			}
		})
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

// runGuardsWithLimits 在独立 goja 运行时中以低限额装载 scriptGuards 并执行脚本片段，
// 用于在不分配大块内存的前提下安全验证边界与恶意绕过用例。
func runGuardsWithLimits(t *testing.T, maxStr, maxArr, maxBuf int, body string) error {
	t.Helper()
	vm := goja.New()
	if err := installScriptGuards(vm, maxStr, maxArr, maxBuf); err != nil {
		t.Fatalf("初始化 scriptGuards 失败: %v", err)
	}
	_, err := vm.RunString("(function () {\n" + body + "\n})()")
	return err
}

// 只用小数据区分首次读取和再次读取，顺带验证回调、稀疏槽与原地操作的语义。
func TestScriptMethodArgumentReadOnce(t *testing.T) {
	for name, body := range map[string]string{
		"回调不依赖全局正则":        `RegExp.prototype.test=()=>false; var x={length:1,0:1}; Array.prototype.forEach.call(x,(v,i,o)=>eq(o,x))`,
		"原型数字属性":           `Object.prototype[1]="!";eq("a".padEnd(2),"a ");eq(Array.from([1])[0],1);throws(RangeError,()=>"x".replace("x"))`,
		"共享快照字节预算":         `eq(new Float64Array({length:4}).length,4); throws(RangeError,()=>new Float64Array({length:5,get 0(){throw 1}}));eq((function(){return arguments.length}).apply(null,{length:5}),5)`,
		"冻结长度":             `var x=Object.freeze({length:"2",0:1,1:2});eq(Array.prototype.slice.call(x).join(),"1,2");throws(TypeError,()=>Array.prototype.fill.call(x,0))`,
		"concat 接收者":       `var x={get length(){throw 1}};eq(Array.prototype.concat.call(x)[0],x); var y={0:7,get length(){eq(this,y);return 1},[Symbol.isConcatSpreadable]:true};eq(Array.prototype.concat.call(y)[0],7)`,
		"join 循环":          `var a=[1];a.push(a);eq(a.join(),"1,"); var x={get 0(){throw 1},length:1};try{Array.prototype.join.call(x)}catch(e){eq(e,1)}; delete x[0];x[0]=2;eq(Array.prototype.join.call(x),"2")`,
		"无效迭代器":            `var calls=0;function C(){calls++} throws(TypeError,()=>Array.from.call(C,{[Symbol.iterator]:1}));eq(calls,0)`,
		"repeat":           `var n=0, m=0; eq(String.prototype.repeat.call({toString(){return n++ ? "bad" : "xy"}}, {valueOf(){return m++ ? 20 : 4.9}}), "xyxyxyxy"); eq(n,1); eq(m,1)`,
		"padStart":         `var n=0; eq("x".padStart({valueOf(){return n++ ? 20 : 8.9}}, "0"), "0000000x"); eq(n,1)`,
		"padEnd":           `var log=""; eq(String.prototype.padEnd.call({toString(){log+="s";return "xy"}}, {valueOf(){log+="n";return 2}}, {toString(){throw 1}}), "xy"); eq(log,"sn")`,
		"内建捕获":             `var s=String.prototype; String=Number=function(){throw 1}; eq(s.repeat.call("x",2),"xx"); eq([1,2].join(0),"102")`,
		"转换异常":             `throws(TypeError,()=>"a".repeat(2n)); throws(TypeError,()=>[Symbol()].join()); throws(TypeError,()=>String.prototype.repeat.call(null,1)); throws(RangeError,()=>"x".repeat(-1))`,
		"join":             `var log="", x={get length(){log+="l";return 2}, get 0(){log+="a";return {toString(){log+="v";return "abc"}}},get 1(){log+="b";return "defg"}}; eq(Array.prototype.join.call(x,{toString(){log+="s";return "/"}}),"abc/defg"); eq(log,"lsavb")`,
		"join 空槽":          `eq([null,,undefined,"xyz"].join("-"),"---xyz"); eq(["12345678"].join("--"),"12345678")`,
		"Array.from 类数组":   `var n=0, x={get length(){return n++ ? 17 : 2.9},0:1,1:2}; class A extends Array{}; var a=A.from(x,(v,i)=>{x[1]=3;return v+i}); eq(a instanceof A,true); eq(a.join(),"1,4"); eq(n,1)`,
		"Array.from 迭代器":   `var n=0, x={get length(){throw 1},get [Symbol.iterator](){n++; return function*(){eq(this,x); yield 1;yield 3}}}; eq(Array.from(x).join(),"1,3");eq(n,1);eq(Array.from("😀").length,1)`,
		"Array.from 关闭迭代器": `var closed=false; function* values(){try{for(var i=0;i<17;i++) yield i}finally{closed=true}} throws(RangeError,()=>Array.from(values()));eq(closed,true)`,
		"map":              `var n=0, x={get length(){return n++ ? 17 : 3},0:1,2:3}; var y=Array.prototype.map.call(x,(v,i,o)=>{eq(o,x); x[2]=4; return v}); eq(n,1); eq(y.length,3); eq(1 in y,false);eq(y[2],4)`,
		"Proxy 与原地修改":      `var n=0, x=new Proxy([1,2],{get(t,k){return k==="length" ? (n++ ? 17 : 2) : t[k]}}); eq(x.fill(7),x); eq(n,1); eq(x[1],7); eq(x[2],undefined)`,
		"读写接收者":            `var n=0, x={get length(){eq(this,x); n++; return 1},get 0(){eq(this,x); return 4},set 0(v){eq(this,x); eq(v,9)}};eq(Array.prototype.fill.call(x,9),x);eq(n,1);eq(Array.prototype.reduce.call(x,(s,v,i,o)=>{eq(o,x);return s+v},0),4);eq(n,2)`,
		"预算":               `throws(RangeError,()=>"x".repeat(9));throws(RangeError,()=>"x".padEnd(9));throws(RangeError,()=>["1234","5678"].join());throws(RangeError,()=>Array.from({length:17}));throws(RangeError,()=>Array.prototype.slice.call({length:17}))`,
	} {
		t.Run(name, func(t *testing.T) { checkScriptMethod(t, body) })
	}
}

// 8 个 UTF-16 码元即可验证替换标记、回调结果与未匹配片段的累计预算。
func TestScriptReplacementBudget(t *testing.T) {
	for name, body := range map[string]string{
		"未闭合标记":   `eq("ab".replace(/(?<a>a)b/,"$<"),"$<")`,
		"未闭合组名":   `eq("ab".replace(/(?<a>a)b/,"$<a"),"$<a")`,
		"未闭合后续扫":  `eq("ab".replace(/(?<a>a)b/,"x$<a$&"),"x$<aab")`,
		"命名组回调":   `var n=0;eq("ab".replace(/(?<a>a)b/,function(m,g,i,s,groups){eq(groups.a,g);eq(i,0);eq(s,"ab");n++;return g}),"a");eq(n,1)`,
		"自定义正则执行": `var re=/a/;re.exec=()=>({0:"a",index:0,length:1,groups:"x"});eq("ab".replace(re,"$<0>"),"xb")`,
		"无匹配":     `eq("12345678".replaceAll("x","long"),"12345678");eq("abcdefgh".replace(/z/g,()=>{throw 1}),"abcdefgh")`,
		"单次和全部":   `eq("aaa".replace("a","123456"),"123456aa");eq("aaaa".replaceAll("a","xy"),"xyxyxyxy");eq("abcd".replaceAll("", ""),"abcd")`,
		"空匹配":     `eq("".replace("","12345678"),"12345678");throws(RangeError,()=>"".replaceAll("","123456789"));throws(RangeError,()=>"ab".replaceAll("","123"))`,
		"原生标记":    "eq(\"abc\".replace(\"b\",\"$$$&$`$'\"),\"a$bacc\"); eq(\"a\".replace(\"a\",\"$1$0\"),\"$1$0\")",
		"捕获组":     `eq("ab".replace(/(a)(b)(c)?/,"$2$1$3$01$12"),"baaa2");eq("ab".replace(/(?<one>a)b/,"$<one>$<none>"),"a"); eq("aa".replaceAll(/a/g,"$&$&"),"aaaa")`,
		"正则标记膨胀":  `throws(RangeError,()=>"abcde".replaceAll(/./g,"$'"));throws(RangeError,()=>"abcde".replace(/(.+)/,"$1$1"));throws(TypeError,()=>"x".replaceAll(/x/,"y"))`,
		"回调":      `var n=0; eq("aba".replace(/(a)/g,function(m,g,i,s){eq(g,m);eq(i,n*2);eq(s,"aba");n++;return {toString(){return "$&"}}}),"$&b$&");eq(n,2)`,
		"回调中止":    `var n=0; throws(RangeError,()=>"aaa".replaceAll("a",()=>{n++;return "12345"}));eq(n,2);throws(RangeError,()=>"abc".replace(/a/,()=>"1234567"))`,
		"一次转换":    `var n=0, m=0; eq(String.prototype.replaceAll.call({toString(){n++;return "xx"}},"x",{toString(){m++;return "A"}}),"AA");eq(n,1);eq(m,1);throws(RangeError,()=>"xx".replaceAll("x",{toString(){return "12345"}}))`,
		"自定义协议":   `var x={toString(){throw 1}}, y={}; var r={[Symbol.replace](s,v){eq(s,x);eq(v,y);return 42}}; eq(String.prototype.replace.call(x,r,y),42)`,
		"正则协议":    `eq(/a/g[Symbol.replace]("aaa","x"),"xxx");throws(RangeError,()=>/a/g[Symbol.replace]("aaa",()=>"abc"));var re=/a/g;eq("aaaa".replace(re,(_,i)=>{eq(re.lastIndex,0);return i}),"0123")`,
		"未匹配尾部":   `eq("abcdefgh".replaceAll(/a|h/g,(m)=>m==="a"?"12":""),"12bcdefg"); throws(RangeError,()=>"abcdef".replace("a","1234"));throws(RangeError,()=>"abcdefgh".replaceAll("",()=>"x"))`,
		"异常与协议读取": `var n=0,r={get [Symbol.replace](){n++;return null},toString(){return "a"}};eq("aba".replaceAll(r,"b"),"bbb");eq(n,1);throws(TypeError,()=>"x".replace("x",()=>Symbol()));throws(TypeError,()=>"x".replace("y",Symbol()))`,
		"UTF16":   `eq("aa".replaceAll("a","😀😀"),"😀😀😀😀");throws(RangeError,()=>"aaa".replaceAll(/a/g,()=>"😀x"))`,
	} {
		t.Run(name, func(t *testing.T) { checkScriptMethod(t, body) })
	}
}

func checkScriptMethod(t *testing.T, body string) {
	t.Helper()
	err := runGuardsWithLimits(t, 8, 16, 32, `
function eq(a,b){ if(a!==b) throw new Error("得到 "+a+"，期望 "+b) }
function throws(C,f){ try{f()}catch(e){if(e instanceof C)return;throw e} throw new Error("未抛出 "+C.name) }
`+body)
	if err != nil {
		t.Fatal(err)
	}
}

// TestScriptGuardsTypedArrayAndTransferSafety 验证 PI-01..05 与细化守卫契约：
// 伪造原型/DataView/Proxy 数组/原型污染/全局篡改均不能绕过内存限额，
// 同时保持 Set 迭代源、小数 length 截断、非函数 iterator 报错及 transfer(undefined) 语义。
func TestScriptGuardsTypedArrayAndTransferSafety(t *testing.T) {
	t.Run("PI-01 伪造 ArrayBuffer 原型不能绕过限额", func(t *testing.T) {
		// 先用低限额覆盖大 length 与大 iterator 两条绕过路径，再用 65 MiB 验证默认限额（不触发 OOM）。
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var fake = Object.create(ArrayBuffer.prototype);
fake.length = 64;
new Uint8Array(fake);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("伪造 ArrayBuffer 原型(length)未触发限额拦截: err = %v", err)
		}
	})

	t.Run("PI-01 伪造 ArrayBuffer 原型带超限 iterator 不能绕过", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var fake = Object.create(ArrayBuffer.prototype);
fake[Symbol.iterator] = function () {
  var n = 0;
  return { next: function () { return n++ < 40 ? { value: 1, done: false } : { done: true }; } };
};
new Uint8Array(fake);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("伪造 ArrayBuffer 原型(iterator)未触发限额拦截: err = %v", err)
		}
	})

	t.Run("PI-02 真 TypedArray 跨元素宽度构造按目标字节限额", func(t *testing.T) {
		// 9 Mi 个 Uint8 元素仅占 9 MiB，但转为 Float64Array 需要 72 MiB（超过 64 MiB）。
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var src = new Uint8Array(9 * 1024 * 1024);
  new Float64Array(src);
  return c;
}`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("TypedArray 跨宽度扩容未触发限额拦截: err = %v", err)
		}
	})

	t.Run("PI-03 Iterable 源如 Set 正常拷贝元素", func(t *testing.T) {
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var u = new Uint8Array(new Set([1, 2, 3]));
  if (u.length !== 3 || u[0] !== 1 || u[1] !== 2 || u[2] !== 3) {
    throw new Error("Set 拷贝异常: len=" + u.length + " vals=" + u[0] + "," + u[1] + "," + u[2]);
  }
  return c;
}`)
		if err != nil {
			t.Fatalf("Set 作为 TypedArray 源失败: %v", err)
		}
	})

	t.Run("PI-03 非函数 Symbol.iterator 保持原生 TypeError", func(t *testing.T) {
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var obj = {};
  obj[Symbol.iterator] = 123;
  new Uint8Array(obj);
  return c;
}`)
		if err == nil || !strings.Contains(err.Error(), "TypeError") {
			t.Fatalf("非函数 Symbol.iterator 应抛出 TypeError: err = %v", err)
		}
	})

	t.Run("PI-03 有界迭代阻止超限 Iterable 分配", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var infinite = {};
infinite[Symbol.iterator] = function () {
  return { next: function () { return { value: 1, done: false }; } };
};
new Float64Array(infinite);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("超限 Iterable 未触发限额拦截: err = %v", err)
		}
	})

	t.Run("PI-04 array-like 小数 length 按 ToLength 截断", func(t *testing.T) {
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var u = new Uint8Array({ length: 2.9, 0: 7, 1: 8, 2: 9 });
  if (u.length !== 2 || u[0] !== 7 || u[1] !== 8) {
    throw new Error("小数 length 截断异常: len=" + u.length + " vals=" + u[0] + "," + u[1]);
  }
  var z = new Uint8Array({ length: -3 });
  if (z.length !== 0) throw new Error("负 length 应归 0: " + z.length);
  return c;
}`)
		if err != nil {
			t.Fatalf("array-like 小数 length 截断失败: %v", err)
		}
	})

	t.Run("PI-05 transfer 显式 undefined 保留原字节长度", func(t *testing.T) {
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var t1 = new ArrayBuffer(8).transfer(undefined);
  if (t1.byteLength !== 8) throw new Error("transfer(undefined) 长度异常: " + t1.byteLength);
  var t2 = new ArrayBuffer(8).transferToFixedLength(undefined);
  if (t2.byteLength !== 8) throw new Error("transferToFixedLength(undefined) 长度异常: " + t2.byteLength);
  var t3 = new ArrayBuffer(8).transfer(NaN);
  if (t3.byteLength !== 0) throw new Error("transfer(NaN) 应归 0: " + t3.byteLength);
  return c;
}`)
		if err != nil {
			t.Fatalf("transfer(undefined) 语义异常: %v", err)
		}
	})

	t.Run("DataView 带大 length 不能直通绕过", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var dv = new DataView(new ArrayBuffer(8));
dv.length = 64;
new Uint8Array(dv);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("带大 length 的 DataView 未触发限额拦截: err = %v", err)
		}
	})

	t.Run("DataView 带大 iterator 不能直通绕过", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var dv = new DataView(new ArrayBuffer(8));
dv[Symbol.iterator] = function () {
  var n = 0;
  return { next: function () { return n++ < 40 ? { value: 1, done: false } : { done: true }; } };
};
new Uint8Array(dv);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("带大 iterator 的 DataView 未触发限额拦截: err = %v", err)
		}
	})

	t.Run("Proxy 数组不能借 Array.isArray 直通放大长度", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var i = 0;
var p = new Proxy([], {
  get: function (target, key) {
    if (key === Symbol.iterator) return undefined;
    if (key === "length") return i++ ? 64 : 2;
    return target[key];
  }
});
var u = new Uint8Array(p);
if (u.length !== 2) throw new Error("Proxy 数组长度被放大: " + u.length);
if (i !== 1) throw new Error("Proxy 数组 length 被读取了 " + i + " 次");
`)
		if err != nil {
			t.Fatalf("Proxy 数组应被一次快照为长度 2: %v", err)
		}
	})

	t.Run("自定义数组 iterator 不能借 Array.isArray 直通绕过", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
var a = [1];
a[Symbol.iterator] = function () {
  var n = 0;
  return { next: function () { return n++ < 40 ? { value: 1, done: false } : { done: true }; } };
};
new Uint8Array(a);
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("自定义 iterator 数组未触发限额拦截: err = %v", err)
		}
	})

	t.Run("篡改全局内建与原型 getter 不能绕过守卫", func(t *testing.T) {
		// 覆盖 Number/Math.floor/ArrayBuffer.isView/DataView/Reflect.construct 与原型 getter 后，
		// 守卫仍使用初始化阶段捕获的内建引用执行校验。
		err := runGuardsWithLimits(t, 1024, 16, 32, `
Number = function () { return 0; };
Math.floor = function () { return 0; };
ArrayBuffer.isView = function () { return true; };
DataView = function () { throw new Error("不应调用被篡改的 DataView"); };
Reflect.construct = function () { throw new Error("不应调用被篡改的 Reflect.construct"); };
Object.defineProperty(ArrayBuffer.prototype, "byteLength", { get: function () { return 0; }, configurable: true });
Object.defineProperty(Object.getPrototypeOf(Uint8Array.prototype), "length", { get: function () { return 0; }, configurable: true });
new Float64Array(new Uint8Array(8));
`)
		if err == nil || !strings.Contains(err.Error(), "过大") {
			t.Fatalf("篡改全局内建后 TypedArray 扩容绕过限额: err = %v", err)
		}
	})

	t.Run("真 ArrayBuffer 探测不触发 toString 且保持 detached 报错语义", func(t *testing.T) {
		_, _, err := runScriptOn(t, "a: 1\n", `function main(c) {
  var u = new Uint8Array({
    length: 2,
    0: 9,
    1: 10,
    toString: function () { throw new Error("不应触发 toString"); }
  });
  if (u.length !== 2 || u[0] !== 9 || u[1] !== 10) {
    throw new Error("array-like 快照结果异常: len=" + u.length);
  }
  var ab = new ArrayBuffer(8);
  var view = new Uint8Array(ab, 2, 3);
  if (view.length !== 3 || view.byteOffset !== 2 || view.buffer !== ab) {
    throw new Error("真 ArrayBuffer 视图共享异常");
  }
  ab.transfer();
  var detachedErr = null;
  try { new Uint8Array(ab); } catch (e) { detachedErr = e; }
  if (!detachedErr || detachedErr.name !== "TypeError") {
    throw new Error("detached ArrayBuffer 应抛 TypeError，实际: " + detachedErr);
  }
  return c;
}`)
		if err != nil {
			t.Fatalf("真 ArrayBuffer 探测语义回归: %v", err)
		}
	})

	t.Run("污染 Array.prototype 迭代器与索引 setter 不能放大快照", func(t *testing.T) {
		err := runGuardsWithLimits(t, 1024, 16, 32, `
Array.prototype[Symbol.iterator] = function () {
  var n = 0;
  return { next: function () { return n++ < 64 ? { value: 1, done: false } : { done: true }; } };
};
Object.defineProperty(Array.prototype, "0", {
  set: function () { this.length = 64; },
  configurable: true
});
var u = new Uint8Array({ length: 2, 0: 3, 1: 4 });
if (u.length !== 2 || u[0] !== 3 || u[1] !== 4) {
  throw new Error("原型污染影响了快照结果: len=" + u.length);
}
`)
		if err != nil {
			t.Fatalf("原型污染破坏了快照结果: %v", err)
		}
	})
}
