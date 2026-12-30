package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"runtime/metrics"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
)

// ScriptTemplate is the text a new JavaScript override starts with. The entry
// point is the one MyGO-Clash uses, so scripts written for it run here too.
const ScriptTemplate = `// main receives the configuration composed so far (a plain object) and the
// subscription's name; it returns the configuration to use.

function main(config, profileName) {
  return config;
}
`

// Limits of one script run: a wall-clock budget, and caps on the
// configuration and on what the script may print (a runaway script must not
// take the window down). scriptTimeout is a variable so a test can shorten it.
var scriptTimeout = 5 * time.Second

// scriptGrace is how long past scriptTimeout applyScript waits for the run to
// stop before giving up on it. goja checks an interrupt only between
// instructions, so a run stuck inside one native call (a huge sort, a regexp)
// cannot be stopped; the caller gets its error anyway and the run's goroutine
// ends on its own once the call returns.
var scriptGrace = time.Second

// scriptMaxHeap is how much the heap may grow while a script runs before the
// run is interrupted. A variable so a test can lower it.
var scriptMaxHeap uint64 = 512 << 20

const (
	scriptMaxConfig = 10 << 20 // bytes of configuration in and out
	scriptMaxPrint  = 1 << 20  // bytes a script may print
	scriptMaxStack  = 4096     // JS call depth
	scriptMaxDepth  = 256      // nesting of the configuration a script returns
	// Limits of the built-ins that do a lot of work in one native call (where
	// no interrupt is checked): strings they build and arrays they walk.
	scriptMaxString = 16 << 20 // UTF-16 code units
	scriptMaxArray  = 1 << 20  // elements
	scriptMaxBuffer = 64 << 20
)

func init() {
	// goja hands the regexps Go's regexp cannot run (backreferences,
	// lookaround, (a+)+ and the like) to regexp2, which backtracks without
	// a bound by default; a pattern built to backtrack would hold the script
	// past any interrupt. Scripts are the only regexp2 user in Lanflow.
	regexp2.DefaultMatchTimeout = time.Second
}

// scriptGuards runs before a script: it puts size checks in front of the
// built-ins that can allocate or loop a lot in one native call, where goja
// cannot interrupt them. The checks throw RangeError like the engine does.
const scriptGuards = `(function (maxStr, maxArr, maxBuf, arrayView, newWriter) {
  "use strict";
  // 初始化时捕获核心内建与原生访问器，防止脚本事后篡改全局对象绕过守卫。
  var apply = Reflect.apply, construct = Reflect.construct, R = RangeError, T = TypeError;
  var Num = Number, floor = Math.floor, createObj = Object.create;
  var getDesc = Object.getOwnPropertyDescriptor, getProto = Object.getPrototypeOf;
  var isView = ArrayBuffer.isView, symIter = Symbol.iterator;
  var DV = DataView, rProto = R.prototype;
  function toLen(v) { var n = Num(v); return n > 0 ? floor(n) : 0; }
  var Obj = Object, ProxyCtor = Proxy, Str = String, setProto = Object.setPrototypeOf;
  function wrap(obj, name, run) {
    var f = obj[name];
    if (typeof f !== "function") return;
    // 省略的实参不能从 Object.prototype 上继承同名的数字属性。
    var w = { [name]: function () { return run(f, this, setProto(arguments, null), name); } }[name];
    Object.defineProperty(w, "length", { value: f.length });
    Object.defineProperty(obj, name, { value: w, writable: true, configurable: true });
  }
  function tooLong() { throw new R("字符串过长（上限 " + maxStr + "）"); }
  function tooBig() { throw new R("数组过大（上限 " + maxArr + "）"); }
  var sp = String.prototype;
  // Views share their memory with what they are built on: the constructors ask
  // these prototypes to tell a view from a plain array-like.
  var abProto = ArrayBuffer.prototype;
  var sabProto = typeof SharedArrayBuffer === "function" ? SharedArrayBuffer.prototype : null;
  // 捕获内部槽探测：仅真 ArrayBuffer / SharedArrayBuffer / TypedArray 能通过接收者校验，
  // 防止 Object.create(ArrayBuffer.prototype) 或 Proxy 伪造类型绕过限额。
  // 注：goja 中 ArrayBuffer.prototype.byteLength 报错会调用接收者 toString()（数组会触发 join），
  // 改用捕获的 DataView(x, -1)：非真 ArrayBuffer 抛固定 TypeError 且零副作用，真 ArrayBuffer（含 detached）抛 RangeError。
  var sabByteLen = sabProto ? (getDesc(sabProto, "byteLength") || {}).get : null;
  var taProto = typeof Uint8Array === "function" ? getProto(Uint8Array.prototype) : null;
  var taLen = taProto ? (getDesc(taProto, "length") || {}).get : null;
  function isRealBuffer(x) {
    if (typeof DV === "function") {
      try { construct(DV, [x, -1]); } catch (e) {
        if (e && getProto(e) === rProto) return true;
      }
    }
    if (sabByteLen) {
      try { apply(sabByteLen, x, []); return true; } catch (_) {}
    }
    return false;
  }
  function typedArrayLen(x) {
    if (!taLen || !isView(x)) return -1;
    try { return apply(taLen, x, []); } catch (_) { return -1; }
  }
  // String(Symbol) 允许显式转换，内建方法的隐式 ToString 则必须抛错。
  function text(v) {
    if (typeof v === "symbol") throw new T("符号不能隐式转换为字符串");
    return Str(v);
  }
  function receiver(v) {
    if (v == null) throw new T("方法接收者不能为空");
    return v;
  }
  function sizedString(f, self, a, name) {
    var s = text(receiver(self)), n = +a[0];
    // 先转换接收者，再转换长度。负数、NaN 和省略填充串等细节由原方法处理。
    if (name === "repeat" ? s.length * floor(n) > maxStr : floor(n) > maxStr) tooLong();
    return apply(f, s, [n, a[1]]);
  }
  wrap(sp, "repeat", sizedString);
  wrap(sp, "padStart", sizedString);
  wrap(sp, "padEnd", sizedString);
  var indexOf = sp.indexOf, slice = sp.slice, symReplace = Symbol.replace, symMatch = Symbol.match;
  var rxProto = RegExp.prototype, rxSource = getDesc(rxProto, "source").get;
  function index(s, find, start) { return apply(indexOf, s, [find, start]); }
  // 替换模板逐段写入。前缀、后缀和捕获组均可能重复出现，不能按模板字面长度估算。
  function expand(write, template, s, pos, matched, args, count, groups) {
    var start = 0, i;
    while ((i = index(template, "$", start)) >= 0 && i + 1 < template.length) {
      write(template, start, i);
      var token = template[i + 1];
      start = i + 2;
      if (token === "$") write("$");
      else if (token === "&") write(matched);
      else if (token === "\x60") write(s, 0, pos);
      else if (token === "'") write(s, pos + matched.length, s.length);
      else if (token === "<" && groups !== undefined) {
        var close = index(template, ">", start);
        // 未闭合时原样写出 "$<"，从其后继续扫描，避免回退或漏掉后续替换标记。
        if (close < 0) {
          write("$<");
          continue;
        }
        var value = groups[apply(slice, template, [start, close])];
        if (value !== undefined) write(text(value));
        start = close + 1;
      } else {
        // $01 可以引用第一组，$12 在只有第一组时表示第一组后接字面量 2。
        var n = token >= "0" && token <= "9" ? +token : -1;
        var next = template[start];
        if (n >= 0 && next >= "0" && next <= "9" && n * 10 + (+next) <= count) {
          n = n * 10 + (+next);
          if (n > 0) start++;
        }
        if (n > 0 && n <= count) write(args[n] === undefined ? "" : args[n]);
        else { write("$"); start = i + 1; }
      }
    }
    write(template, start, template.length);
  }
  function replaceMatches(s, replacement, find, all, regex) {
    var callback = typeof replacement === "function", template = callback ? null : text(replacement);
    var write = newWriter(tooLong), cursor = 0;
    function match(args, pos, groups, count) {
      var matched = args[0];
      if (pos < cursor) return;
      write(s, cursor, pos);
      if (callback) write(text(apply(replacement, undefined, args)));
      else expand(write, template, s, pos, matched, args, count, groups);
      cursor = pos + matched.length;
    }
    if (regex) {
      // 匹配顺序、空匹配推进、lastIndex 和捕获组由 goja 处理。只让原生方法拼空替换，
      // 真正的输出写入有界缓冲区，末尾未匹配的文本也要计入预算。
      apply(regex, find, [s, function () {
        var end = arguments.length - 1, groups;
        // 输入字符串之前一定是数值偏移。自定义 exec 的 groups 也可能是字符串。
        if (typeof arguments[end - 1] !== "number") groups = arguments[end--];
        match(arguments, arguments[end - 1], groups, end - 2);
        return "";
      }]);
    } else {
      // 普通字符串按需查找，避免原生 replaceAll 先收集全部匹配位置。
      for (var from = 0; from <= s.length; from = cursor + (find.length ? 0 : 1)) {
        var pos = index(s, find, from);
        if (pos < 0) break;
        match([find, pos, s], pos, undefined, 0);
        if (!all) break;
      }
    }
    if (cursor < s.length) write(s, cursor, s.length);
    return write();
  }
  wrap(rxProto, symReplace, function (f, self, a) {
    return replaceMatches(text(a[0]), a[1], receiver(self), false, f);
  });
  function isPattern(x) {
    var marker = x[symMatch];
    if (marker !== undefined) return !!marker;
    try { apply(rxSource, x, []); return x !== rxProto; } catch (_) { return false; }
  }
  function replaceString(_, self, a, name) {
    var x = a[0], all = name === "replaceAll";
    receiver(self);
    // 自定义协议先于接收者的字符串转换，并且可能返回任意类型。
    if (x != null && (typeof x === "object" || typeof x === "function")) {
      if (all && isPattern(x) && index(text(receiver(x.flags)), "g", 0) < 0) throw new T("replaceAll 需要全局正则");
      var method = x[symReplace];
      if (method != null) return apply(method, x, [self, a[1]]);
    }
    return replaceMatches(text(self), a[1], text(x), all, null);
  }
  wrap(sp, "replace", replaceString);
  wrap(sp, "replaceAll", replaceString);
  // Array.prototype methods walk length indices natively, holes included.
  var ap = Array.prototype, isArray = Array.isArray, define = Object.defineProperty, hasKey = Reflect.has;
  var spread = Symbol.isConcatSpreadable, species = Symbol.species, Arr = Array;
  function checkedLength(o) {
    var n = toLen(+o.length);
    if (n > maxArr) tooBig();
    return n;
  }
  // 类数组只固定 length，索引仍按原方法需要的顺序读写，回调和返回值看到原对象。
  var callbacks = createObj(null);
  function arrayMethod(f, self, a, name) {
    var o = Obj(receiver(self)), view = arrayView(o, checkedLength(o), isArray(o), hasKey);
    var cb = a[0];
    if (view !== o && typeof cb === "function" && callbacks[name]) {
      a[0] = function () {
        arguments[arguments.length - 1] = o;
        return apply(cb, this, arguments);
      };
    }
    var result = apply(f, view, a);
    return result === view ? o : result;
  }
  Object.getOwnPropertyNames(ap).forEach(function (k) {
    // toString 委托 join，迭代器在 next 时读取实时长度，创建时不应预读。
    if (/^(constructor|length|join|concat|toString|keys|values|entries)$/.test(k)) return;
    callbacks[k] = /^(every|some|forEach|map|filter|flatMap|find|findIndex|findLast|findLastIndex|reduce|reduceRight)$/.test(k);
    var d = Object.getOwnPropertyDescriptor(ap, k);
    if (d && typeof d.value === "function") wrap(ap, k, arrayMethod);
  });
  // concat 只对需要展开的项读取长度。不展开时，结果必须保留原对象的身份。
  wrap(ap, "concat", function (_, self, a) {
    var o = Obj(receiver(self)), C = isArray(o) ? o.constructor : undefined;
    if (C != null && Obj(C) === C) C = C[species];
    var out = construct(C == null ? Arr : C, [0]), n = 0;
    function append(value) {
      define(out, n++, {value: value, writable: true, enumerable: true, configurable: true});
    }
    for (var i = -1; i < a.length; i++) {
      var x = i < 0 ? o : a[i], flag = x != null && Obj(x) === x ? x[spread] : false;
      if (flag === undefined ? isArray(x) : flag) {
        var l = checkedLength(x);
        if (n + l > maxArr) tooBig();
        for (var j = 0; j < l; j++) {
          if (j in x) append(x[j]); else n++;
        }
      } else {
        if (n >= maxArr) tooBig();
        append(x);
      }
    }
    out.length = n;
    return out;
  });
  var joining = new WeakSet(), has = joining.has, add = joining.add, remove = joining.delete;
  wrap(ap, "join", function (f, self, a) {
    var o = Obj(receiver(self));
    if (apply(has, joining, [o])) return "";
    apply(add, joining, [o]);
    try {
      var n = checkedLength(o), sep = a[0] === undefined ? "," : text(a[0]);
      var parts = createObj(null), total = n > 0 ? (n - 1) * sep.length : 0;
      if (total > maxStr) tooLong();
      for (var i = 0; i < n; i++) {
        var v = o[i], part = v == null ? "" : text(v);
        if ((total += part.length) > maxStr) tooLong();
        parts[i] = part;
      }
      parts.length = n;
      return apply(f, parts, [sep]);
    } finally {
      apply(remove, joining, [o]);
    }
  });
  wrap(Array, "from", function (f, self, a) {
    var x = a[0], mapper = a[1];
    if (x == null || (mapper !== undefined && typeof mapper !== "function")) return apply(f, self, a);
    var iter = x[symIter];
    if (iter != null) {
      if (typeof iter !== "function") throw new T("对象不可迭代");
      // 让原生 Array.from 控制构造和迭代器关闭。每产出一个元素才计数，不预读 length。
      var source = createObj(null);
      source[symIter] = function () { return apply(iter, x, []); };
      return apply(f, self, [source, function (v, i) {
        if (i >= maxArr) tooBig();
        return mapper === undefined ? v : apply(mapper, this, [v, i]);
      }, a[2]]);
    }
    var n = checkedLength(x);
    // 不提前复制元素，保留映射回调对后续索引的修改。
    a[0] = new ProxyCtor(createObj(null), {get: function (_, k) {
      if (k === symIter) return null;
      return k === "length" ? n : x[k];
    }});
    return apply(f, self, a);
  });
  // Function.prototype.apply and its two siblings hand goja an array-like, and
  // goja reserves room for its length before it reads a single element
  // (make([]Value, 0, length)): "{length: 2 ** 31}" asks for 32 GiB in one go,
  // which ends the process. boundedArgs decides what they get instead: a view
  // whose length is its internal slot, or a copy whose length is a plain slot.
  function copyByLength(x, unit, limit) {
    var count = toLen(x.length);
    if (count > maxArr) tooBig();
    if (limit) limit(count * unit);
    var copy = createObj(null);
    for (var i = 0; i < count; i++) copy[i] = x[i];
    copy.length = count;
    copy[symIter] = null;
    return copy;
  }
  // The prototypes the typed array constructors were given, kept in guardCtor.
  var taProtos = [];
  // pinnedViewLen is the element count of a typed array whose length goja reads
  // from its internal slot, and -1 for anything else. goja looks "length" up on
  // the view, then up its prototype chain: a "length" of the view's own, or a
  // chain that is no longer the one it was given, could answer differently, and
  // such a view is copied like any other list.
  function pinnedViewLen(x) {
    if (!taLen || !isView(x)) return -1;
    var p = getProto(x);
    if (taProtos.indexOf(p) < 0 || getProto(p) !== taProto) return -1;
    var d = getDesc(taProto, "length");
    if (d == null || d.get !== taLen) return -1;
    if (getDesc(x, "length") != null || getDesc(p, "length") != null) return -1;
    try { return apply(taLen, x, []); } catch (_) { return -1; }
  }
  function boundedArgs(x) {
    if (x === null || (typeof x !== "object" && typeof x !== "function")) return x;
    // A view whose length is its internal slot is kept, so that the usual
    // String.fromCharCode.apply(null, bytes) stays native.
    var n = pinnedViewLen(x);
    if (n >= 0) {
      if (n > maxArr) tooBig();
      return x;
    }
    return copyByLength(x);
  }
  // The declared parameters keep each one's arity: apply has 2, Reflect.apply 3
  // and Reflect.construct 2.
  function guardArgs(obj, name, at) {
    var f = obj[name];
    if (typeof f !== "function") return;
    var w = { [name]: function (p0, p1, p2) {
      if (arguments.length > at) arguments[at] = boundedArgs(arguments[at]);
      return apply(f, this, arguments);
    } }[name];
    Object.defineProperty(w, "length", { value: at + 1 });
    Object.defineProperty(obj, name, { value: w, writable: true, configurable: true });
  }
  var fp = Function.prototype;
  guardArgs(fp, "apply", 1);
  guardArgs(Reflect, "apply", 2);
  guardArgs(Reflect, "construct", 1);
  function guardCtor(name, unit, arrayLike) {
    var C = globalThis[name];
    if (typeof C !== "function") return;
    var P = new Proxy(C, {
      apply: function (t, self, a) { return apply(t, self, sanitize(a)); },
      construct: function (t, a, nt) { return construct(t, sanitize(a), nt); }
    });
    globalThis[name] = P;
    // The original constructor stays reachable as C.prototype.constructor, and
    // "new ArrayBuffer.prototype.constructor(n)" would skip the check, so point
    // it at the guarded one too.
    var proto = C.prototype;
    if (proto && proto.constructor === C) {
      Object.defineProperty(proto, "constructor", { value: P, writable: true, configurable: true });
    }
    // The prototypes are kept as goja made them: a view still on one of them is
    // where pinnedViewLen expects its length to be.
    if (arrayLike) taProtos.push(proto);
    function limit(bytes) {
      if (bytes > maxBuf) throw new R(name + " 过大（上限 " + maxBuf + " 字节）");
    }
    // 将非真 ArrayBuffer / TypedArray 的源做有界快照：优先走受限迭代协议，
    // 否则交给 copyByLength；无原型且自有 Symbol.iterator=null 隔离原型污染。
    function snapshot(x) {
      var iter = x[symIter];
      if (iter == null) return copyByLength(x, unit, limit);
      if (typeof iter !== "function") throw new T("对象不可迭代");
      var it = apply(iter, x, []);
      if (it === null || (typeof it !== "object" && typeof it !== "function")) {
        throw new T("迭代器返回值无效");
      }
      var next = it.next;
      if (typeof next !== "function") throw new T("迭代器缺少 next 方法");
      var copy = createObj(null);
      var idx = 0;
      for (;;) {
        var step = apply(next, it, []);
        if (step === null || (typeof step !== "object" && typeof step !== "function")) {
          throw new T("迭代器结果无效");
        }
        if (step.done) break;
        if (idx >= maxArr) tooBig();
        limit((idx + 1) * unit);
        copy[idx++] = step.value;
      }
      copy.length = idx;
      copy[symIter] = null;
      return copy;
    }
    // sanitize hands the engine a value it will not evaluate a second time.
    // goja converts the argument with ToIndex / ToLength itself, so an object
    // whose valueOf or length getter answered small when the check asked and
    // large when the engine asked would slip past maxBuf and allocate without
    // bound.
    function sanitize(a) {
      if (a.length === 0) return a;
      var x = a[0];
      if (!arrayLike) {
        // An ArrayBuffer takes a number and nothing else: no view is shared.
        var m = Num(x);
        if (m > 0) limit(m);
        a[0] = m;
        return a;
      }
      if (x === null || (typeof x !== "object" && typeof x !== "function")) {
        var n = Num(x);
        limit(n * unit);
        a[0] = n;
        return a;
      }
      // 真 ArrayBuffer / SharedArrayBuffer 共享底层内存视图，不额外分配，直接放行。
      if (isRealBuffer(x)) return a;
      // 真 TypedArray 按内部元素个数乘目标元素字节宽度限额，防止跨宽度扩容超限。
      var taCount = typedArrayLen(x);
      if (taCount >= 0) {
        limit(taCount * unit);
        return a;
      }
      // DataView、Proxy 数组、自定义迭代器及其他 array-like 统一走有界快照。
      a[0] = snapshot(x);
      return a;
    }
  }
  guardCtor("ArrayBuffer", 1, false);
  guardCtor("SharedArrayBuffer", 1, false);
  ["Int8Array", "Uint8Array", "Uint8ClampedArray"].forEach(function (k) { guardCtor(k, 1, true); });
  ["Int16Array", "Uint16Array", "Float16Array"].forEach(function (k) { guardCtor(k, 2, true); });
  ["Int32Array", "Uint32Array", "Float32Array"].forEach(function (k) { guardCtor(k, 4, true); });
  ["Float64Array", "BigInt64Array", "BigUint64Array"].forEach(function (k) { guardCtor(k, 8, true); });
  // The ArrayBuffer prototype hands out a new buffer without the constructor,
  // and it too converted its argument with ToIndex, so it gets the same
  // treatment: read the length once, hand the engine a number.
  ["transfer", "transferToFixedLength", "resize"].forEach(function (k) {
    var f = abProto[k];
    if (typeof f !== "function") return;
    var w = { [k]: function () {
      var a = [];
      // 显式传入 undefined 时保持原引擎语义（transfer 保留原长度），不经 Number() 误转为 NaN/0。
      if (arguments.length > 0 && arguments[0] !== undefined) {
        var n = Num(arguments[0]);
        if (n > maxBuf) throw new R("ArrayBuffer 过大（上限 " + maxBuf + " 字节）");
        a = [n];
      }
      return apply(f, this, a);
    } }[k];
    Object.defineProperty(abProto, k, { value: w, writable: true, configurable: true });
  });
})`

// installScriptGuards 让低限额测试和生产脚本使用完全相同的初始化路径。
func installScriptGuards(vm *goja.Runtime, maxStr, maxArr, maxBuf int) error {
	guards, err := vm.RunString(scriptGuards)
	if err != nil {
		return err
	}
	guard, ok := goja.AssertFunction(guards)
	if !ok {
		return errors.New(i18n.T("脚本守卫未返回函数"))
	}
	// 原生数组的 length 是内部数值。Proxy 在 goja 中的类名为 Object，不能按数组直通。
	// 其他接收者保留原始索引访问。Go 的 Get 可以返回 nil 表示空槽，JS get 陷阱
	// 只能返回 undefined，会让 map 等方法错误地对空槽调用回调。
	arrayView := func(call goja.FunctionCall) goja.Value {
		o := call.Argument(0).ToObject(vm)
		if o.ClassName() == "Array" {
			return o
		}
		// 使用空目标，避免冻结对象的只读 length（如字符串 "2"）与已转换的数值冲突。
		target := vm.NewObject()
		if call.Argument(2).ToBoolean() {
			target = vm.NewArray()
		}
		length := call.Argument(1)
		has, _ := goja.AssertFunction(call.Argument(3))
		return vm.ToValue(vm.NewProxy(target, &goja.ProxyTrapConfig{
			Get: func(_ *goja.Object, key string, _ goja.Value) goja.Value {
				if key == "length" {
					return length
				}
				return o.Get(key)
			},
			Has: func(_ *goja.Object, key string) bool {
				v, err := has(goja.Undefined(), o, vm.ToValue(key))
				if err != nil {
					panic(err)
				}
				return v.ToBoolean()
			},
			DeleteProperty: func(_ *goja.Object, key string) bool {
				if err := o.Delete(key); err != nil {
					panic(err)
				}
				return true
			},
			Set: func(_ *goja.Object, key string, v, _ goja.Value) bool {
				if err := o.Set(key, v); err != nil {
					panic(err)
				}
				return true
			},
		}))
	}
	_, err = guard(goja.Undefined(), vm.ToValue(maxStr), vm.ToValue(maxArr), vm.ToValue(maxBuf), vm.ToValue(arrayView), vm.ToValue(scriptWriter(vm, maxStr)))
	return err
}

// scriptWriter 每次替换单独计数，用 goja 的 UTF-16 切片直接写入，避免先生成超限字符串。
func scriptWriter(vm *goja.Runtime, limit int) func(goja.FunctionCall) goja.Value {
	return func(init goja.FunctionCall) goja.Value {
		tooLong, _ := goja.AssertFunction(init.Argument(0))
		var buf goja.StringBuilder
		remaining := limit
		return vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) == 0 {
				return buf.String()
			}
			s := call.Argument(0).(goja.String)
			start, end := 0, s.Length()
			if len(call.Arguments) == 3 {
				start, end = int(call.Argument(1).ToInteger()), int(call.Argument(2).ToInteger())
			}
			if end <= start {
				return goja.Undefined()
			}
			if end-start > remaining {
				_, err := tooLong(goja.Undefined())
				panic(err)
			}
			remaining -= end - start
			buf.WriteSubstring(s, start, end)
			return goja.Undefined()
		})
	}
}

// scriptDepth checks, before JSON.stringify walks it natively, that the
// value a script returned does not nest past the limit. It is plain JS, so
// a timeout still interrupts it, and it stops at the limit.
const scriptDepth = `(function (v, max) {
  function walk(v, d) {
    if (v === null || typeof v !== "object") return;
    if (d > max) throw new RangeError("脚本返回的配置嵌套超过 " + max + " 层");
    var keys = Object.keys(v);
    for (var i = 0; i < keys.length; i++) walk(v[keys[i]], d + 1);
  }
  walk(v, 1);
})`

// CheckOverrideScript reports syntax errors in a script and whether it
// defines main, without running it.
func CheckOverrideScript(script string) error {
	if strings.TrimSpace(script) == "" {
		return nil
	}
	if _, err := goja.Compile("override.js", script, false); err != nil {
		return fmt.Errorf(i18n.T("脚本语法错误：%s"), jsErrorText(err))
	}
	prog, err := parser.ParseFile(nil, "override.js", script, 0)
	if err != nil {
		return fmt.Errorf(i18n.T("脚本语法错误：%v"), err)
	}
	if !definesMain(prog) {
		return errors.New(i18n.T("脚本没有定义 main 函数"))
	}
	return nil
}

// definesMain reports whether a script defines main at its top level: a
// function declaration, a var/let/const binding, or an assignment to main
// or globalThis.main / this.main. Reading the syntax tree, unlike a pattern
// on the text, is not fooled by "function main(" in a comment or a string.
func definesMain(prog *ast.Program) bool {
	isMain := func(e ast.Expression) bool {
		switch x := e.(type) {
		case *ast.Identifier:
			return x.Name == "main"
		case *ast.DotExpression:
			switch l := x.Left.(type) {
			case *ast.Identifier:
				return x.Identifier.Name == "main" && (l.Name == "globalThis" || l.Name == "self" || l.Name == "window")
			case *ast.ThisExpression:
				return x.Identifier.Name == "main"
			}
		}
		return false
	}
	bound := func(list []*ast.Binding) bool {
		for _, b := range list {
			if id, ok := b.Target.(*ast.Identifier); ok && id.Name == "main" {
				return true
			}
		}
		return false
	}
	var assigns func(e ast.Expression) bool
	assigns = func(e ast.Expression) bool {
		switch x := e.(type) {
		case *ast.AssignExpression:
			return isMain(x.Left) || assigns(x.Right)
		case *ast.SequenceExpression:
			for _, e := range x.Sequence {
				if assigns(e) {
					return true
				}
			}
		}
		return false
	}
	for _, st := range prog.Body {
		switch x := st.(type) {
		case *ast.FunctionDeclaration:
			if x.Function != nil && x.Function.Name != nil && x.Function.Name.Name == "main" {
				return true
			}
		case *ast.VariableStatement:
			if bound(x.List) {
				return true
			}
		case *ast.LexicalDeclaration:
			if bound(x.List) {
				return true
			}
		case *ast.ExpressionStatement:
			if assigns(x.Expression) {
				return true
			}
		}
	}
	return false
}

// applyScript runs a JavaScript override on the document built so far and
// returns the document it produced. The script runs in a fresh goja runtime
// with no file, network or process access; main(config, profileName) gets the
// configuration as a plain JS object and must return the new one. log, when
// not nil, receives one line per console call (so a script can be debugged
// from the run log); what it prints counts against scriptMaxPrint.
//
// The run happens on its own goroutine: applyScript returns at the latest
// scriptGrace after scriptTimeout even when the run is stuck in a native call,
// so the caller (which holds the service's operation lock) is never held up
// for long, and a panic inside goja becomes an error.
func applyScript(script, profileName string, root *yaml.Node, log func(string)) (*yaml.Node, error) {
	out, _, err := applyScriptWithJSON(script, profileName, root, log)
	return out, err
}

func applyScriptWithJSON(script, profileName string, root *yaml.Node, log func(string)) (*yaml.Node, []byte, error) {
	in, err := documentJSON(root)
	if err != nil {
		return nil, nil, err
	}
	type result struct {
		root *yaml.Node
		err  error
	}
	var (
		vmRef atomic.Pointer[goja.Runtime]
		done  atomic.Bool // set once applyScript returned: the run may no longer log
	)
	// The limits are read here, on the caller's goroutine: a run that
	// outlives applyScript must not read them after a later caller (a test)
	// changed them.
	timeout, maxHeap := scriptTimeout, scriptMaxHeap
	timeoutStop := scriptStop(i18n.Tf("脚本运行超过 %s", timeout))
	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf(i18n.T("脚本出错：%v"), r)}
			}
		}()
		logLine := func(line string) {
			if log != nil && !done.Load() {
				log(line)
			}
		}
		out, err := runScript(script, profileName, in, logLine, &vmRef, timeout, maxHeap)
		ch <- result{out, err}
	}()
	deadline := time.NewTimer(timeout + scriptGrace)
	defer deadline.Stop()
	select {
	case r := <-ch:
		return r.root, in, r.err
	case <-deadline.C:
		done.Store(true)
		if vm := vmRef.Load(); vm != nil {
			vm.Interrupt(timeoutStop)
		}
		return nil, in, errors.New(string(timeoutStop))
	}
}

// runScript is one run of applyScript, on the configuration as JSON.
func runScript(script, profileName string, in []byte, log func(string), vmRef *atomic.Pointer[goja.Runtime], timeout time.Duration, maxHeap uint64) (*yaml.Node, error) {
	if len(in) > scriptMaxConfig {
		return nil, errors.New(i18n.T("配置过大，脚本无法处理"))
	}

	vm := goja.New()
	vmRef.Store(vm)
	vm.SetMaxCallStackSize(scriptMaxStack)
	printed := 0
	print := func(call goja.FunctionCall) goja.Value {
		var b strings.Builder
		for i, a := range call.Arguments {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(a.String())
		}
		line := b.String()
		// 每次调用至少计入单行日志开销，防止空参 console.log() 绕过上限刷爆运行日志。
		printed += len(line) + 64
		if printed > scriptMaxPrint {
			panic(vm.NewGoError(errors.New(i18n.T("脚本打印了太多内容"))))
		}
		log(line)
		return goja.Undefined()
	}
	console := vm.NewObject()
	for _, level := range []string{"log", "info", "warn", "error", "debug"} {
		_ = console.Set(level, print)
	}
	_ = vm.Set("console", console)

	timeoutStop := scriptStop(i18n.Tf("脚本运行超过 %s", timeout))
	timer := time.AfterFunc(timeout, func() { vm.Interrupt(timeoutStop) })
	defer timer.Stop()
	stopWatch := watchHeap(vm, maxHeap)
	defer stopWatch()

	if err := installScriptGuards(vm, scriptMaxString, scriptMaxArray, scriptMaxBuffer); err != nil {
		return nil, scriptError(err)
	}

	prog, err := goja.Compile("override.js", script, false)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("脚本语法错误：%s"), jsErrorText(err))
	}
	if _, err := vm.RunProgram(prog); err != nil {
		return nil, scriptError(err)
	}
	mainFn, ok := goja.AssertFunction(vm.Get("main"))
	if !ok {
		return nil, errors.New(i18n.T("脚本没有定义 main 函数"))
	}
	parse, err := jsonFunc(vm, "JSON.parse")
	if err != nil {
		return nil, scriptError(err)
	}
	arg, err := parse(goja.Undefined(), vm.ToValue(string(in)))
	if err != nil {
		return nil, scriptError(err)
	}
	res, err := mainFn(goja.Undefined(), arg, vm.ToValue(profileName))
	if err != nil {
		return nil, scriptError(err)
	}
	if res == nil || goja.IsUndefined(res) || goja.IsNull(res) {
		return nil, errors.New(i18n.T("main 应返回配置对象"))
	}
	obj, isObj := res.(*goja.Object)
	if !isObj {
		return nil, errors.New(i18n.T("main 应返回配置对象"))
	}
	// async 函数或 Promise 对象经 JSON.stringify 会静默变成 "{}" 清空配置，必须明确拒绝。
	// 不能用 Export()：它在 goja 的异常保护之外调用 getter，脚本可借此让宿主 panic；
	// ExportType 只看对象的内部类型。
	if obj.ExportType() == reflect.TypeOf((*goja.Promise)(nil)) {
		return nil, errors.New(i18n.T("覆写脚本不支持 async 函数或 Promise，请使用同步 function main(config, profileName)"))
	}
	depth, err := vm.RunString(scriptDepth)
	if err != nil {
		return nil, scriptError(err)
	}
	checkDepth, _ := goja.AssertFunction(depth)
	if _, err := checkDepth(goja.Undefined(), res, vm.ToValue(scriptMaxDepth)); err != nil {
		return nil, scriptError(err)
	}
	stringify, err := jsonFunc(vm, "JSON.stringify")
	if err != nil {
		return nil, scriptError(err)
	}
	out, err := stringify(goja.Undefined(), res)
	if err != nil {
		return nil, scriptError(err)
	}
	text := out.String()
	if len(text) > scriptMaxConfig {
		return nil, errors.New(i18n.T("脚本返回的配置过大"))
	}
	if jsonDepth(text) > scriptMaxDepth {
		return nil, fmt.Errorf(i18n.T("脚本返回的配置嵌套超过 %d 层"), scriptMaxDepth)
	}
	root2, err := jsonDoc(text)
	if err != nil {
		return nil, err
	}
	return root2, nil
}

// documentJSON renders the composed document as the JSON a script receives:
// aliases and merge keys are resolved, mappings become objects; the order is
// not kept here (a Go map sorts its keys) — restoreOrder puts it back.
func documentJSON(root *yaml.Node) ([]byte, error) {
	var v any
	if err := root.Decode(&v); err != nil {
		return nil, fmt.Errorf(i18n.T("无法把配置交给脚本：%v"), err)
	}
	data, err := json.Marshal(jsonSafe(v))
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法把配置交给脚本：%v"), err)
	}
	return data, nil
}

// scriptStop is the value a run is interrupted with: the message to show.
type scriptStop string

// watchHeap interrupts vm once the heap has grown by maxHeap since the
// run began; the returned func stops the watch. The heap is the process's,
// so this is a coarse brake, not an accounting.
func watchHeap(vm *goja.Runtime, maxHeap uint64) (stop func()) {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	heap := func() uint64 {
		metrics.Read(sample)
		if sample[0].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return sample[0].Value.Uint64()
	}
	base := heap()
	stopWith := scriptStop(i18n.Tf("脚本占用内存超过 %d MB", maxHeap>>20))
	quit := make(chan struct{})
	go func() {
		t := time.NewTicker(20 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-t.C:
				if h := heap(); h > base && h-base > maxHeap {
					vm.Interrupt(stopWith)
					return
				}
			}
		}
	}()
	return func() { close(quit) }
}

// jsonDepth is how deep the arrays and objects of a JSON text nest.
func jsonDepth(text string) int {
	depth, deepest, inStr, esc := 0, 0, false, false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		switch {
		case inStr:
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == '"' {
				inStr = false
			}
		case ch == '"':
			inStr = true
		case ch == '{' || ch == '[':
			depth++
			deepest = max(deepest, depth)
		case ch == '}' || ch == ']':
			depth--
		}
	}
	return deepest
}

// jsSafeInt is the largest integer a JS number holds exactly (2^53).
const jsSafeInt = 1 << 53

// jsonSafe replaces the maps yaml.v3 builds for a mapping with non-string keys
// (map[any]any) with objects, so such a document reaches the script instead of
// failing json.Marshal. Object keys are strings in JSON, so the keys are
// spelled out.
func jsonSafe(v any) any {
	switch t := v.(type) {
	case map[any]any:
		m := make(map[string]any, len(t))
		for k, val := range t {
			m[fmt.Sprint(k)] = jsonSafe(val)
		}
		return m
	case map[string]any:
		for k, val := range t {
			t[k] = jsonSafe(val)
		}
		return t
	case []any:
		for i, val := range t {
			t[i] = jsonSafe(val)
		}
		return t
	// A script sees numbers as float64: an integer past 2^53 would lose
	// digits, and JSON has no Inf or NaN. They go as strings, and come back
	// as written when the script leaves them alone (restoreOrder).
	case int:
		if t > jsSafeInt || t < -jsSafeInt {
			return fmt.Sprint(t)
		}
	case int64:
		if t > jsSafeInt || t < -jsSafeInt {
			return fmt.Sprint(t)
		}
	case uint64:
		if t > jsSafeInt {
			return fmt.Sprint(t)
		}
	case float64:
		switch {
		case math.IsInf(t, 1):
			return ".inf"
		case math.IsInf(t, -1):
			return "-.inf"
		case math.IsNaN(t):
			return ".nan"
		}
	}
	return v
}

// jsonDoc parses the JSON a script returned into a YAML document (JSON is a
// subset of YAML, so the keys keep the order the script wrote). Quoting is
// left to the encoder: a value that needs quotes gets them there.
func jsonDoc(text string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf(i18n.T("脚本返回的内容不是配置：%v"), err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New(i18n.T("main 应返回配置对象"))
	}
	walk(&doc, func(n *yaml.Node) { n.Style = 0 })
	return doc.Content[0], nil
}

// jsonFunc returns JSON.parse or JSON.stringify of vm.
func jsonFunc(vm *goja.Runtime, name string) (goja.Callable, error) {
	v, err := vm.RunString(name)
	if err != nil {
		return nil, err
	}
	f, ok := goja.AssertFunction(v)
	if !ok {
		return nil, fmt.Errorf(i18n.T("%s 不可用"), name)
	}
	return f, nil
}

// scriptGuardTexts are the texts the guard and the depth check throw from
// JavaScript, as i18n keys: what the engine reports holds them among its own
// words.
var scriptGuardTexts = []string{
	"字符串过长（上限 %d）",
	"数组过大（上限 %d）",
	"符号不能隐式转换为字符串",
	"方法接收者不能为空",
	"replaceAll 需要全局正则",
	"对象不可迭代",
	"%s 过大（上限 %d 字节）",
	"迭代器返回值无效",
	"迭代器缺少 next 方法",
	"迭代器结果无效",
	"脚本返回的配置嵌套超过 %d 层",
}

// scriptError turns a goja failure into the message the editor shows.
func scriptError(err error) error {
	return errors.New(jsErrorText(err))
}

func jsErrorText(err error) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if s, ok := interrupted.Value().(scriptStop); ok {
			return string(s)
		}
		return i18n.T("脚本被中断")
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return i18n.Tf("脚本出错：%v", i18n.MessageIn(ex.Error(), scriptGuardTexts))
	}
	return i18n.Tf("脚本出错：%v", err)
}
