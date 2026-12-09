package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
	"gopkg.in/yaml.v3"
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

const (
	scriptMaxConfig = 10 << 20 // bytes of configuration in and out
	scriptMaxPrint  = 1 << 20  // bytes a script may print
	scriptMaxStack  = 4096     // JS call depth
)

// CheckOverrideScript reports syntax errors in a script and whether it
// defines main, without running it.
func CheckOverrideScript(script string) error {
	if strings.TrimSpace(script) == "" {
		return nil
	}
	if _, err := goja.Compile("override.js", script, false); err != nil {
		return fmt.Errorf("脚本语法错误：%s", jsErrorText(err))
	}
	if !scriptMainPattern.MatchString(script) {
		return errors.New("脚本没有定义 main 函数")
	}
	return nil
}

// applyScript runs a JavaScript override on the document built so far and
// returns the document it produced. The script runs in a fresh goja runtime
// with no file, network or process access; main(config, profileName) gets the
// configuration as a plain JS object and must return the new one. log, when
// not nil, receives one line per console call (so a script can be debugged
// from the run log); what it prints counts against scriptMaxPrint.
func applyScript(script, profileName string, root *yaml.Node, log func(string)) (*yaml.Node, error) {
	in, err := documentJSON(root)
	if err != nil {
		return nil, err
	}
	if len(in) > scriptMaxConfig {
		return nil, errors.New("配置过大，脚本无法处理")
	}

	vm := goja.New()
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
			panic(vm.NewGoError(errors.New("脚本打印了太多内容")))
		}
		if log != nil {
			log(line)
		}
		return goja.Undefined()
	}
	console := vm.NewObject()
	for _, level := range []string{"log", "info", "warn", "error", "debug"} {
		_ = console.Set(level, print)
	}
	_ = vm.Set("console", console)

	timer := time.AfterFunc(scriptTimeout, func() { vm.Interrupt("timeout") })
	defer timer.Stop()

	prog, err := goja.Compile("override.js", script, false)
	if err != nil {
		return nil, fmt.Errorf("脚本语法错误：%s", jsErrorText(err))
	}
	if _, err := vm.RunProgram(prog); err != nil {
		return nil, scriptError(err)
	}
	mainFn, ok := goja.AssertFunction(vm.Get("main"))
	if !ok {
		return nil, errors.New("脚本没有定义 main 函数")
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
		return nil, errors.New("main 应返回配置对象")
	}
	if _, isObj := res.(*goja.Object); !isObj {
		return nil, errors.New("main 应返回配置对象")
	}
	// async 函数或 Promise 对象经 JSON.stringify 会静默变成 "{}" 清空配置，必须明确拒绝。
	if _, isPromise := res.Export().(*goja.Promise); isPromise {
		return nil, errors.New("覆写脚本不支持 async 函数或 Promise，请使用同步 function main(config, profileName)")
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
		return nil, errors.New("脚本返回的配置过大")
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
		return nil, fmt.Errorf("无法把配置交给脚本：%v", err)
	}
	data, err := json.Marshal(jsonSafe(v))
	if err != nil {
		return nil, fmt.Errorf("无法把配置交给脚本：%v", err)
	}
	return data, nil
}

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
	}
	return v
}

// jsonDoc parses the JSON a script returned into a YAML document (JSON is a
// subset of YAML, so the keys keep the order the script wrote). Quoting is
// left to the encoder: a value that needs quotes gets them there.
func jsonDoc(text string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("脚本返回的内容不是配置：%v", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("main 应返回配置对象")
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
		return nil, fmt.Errorf("%s 不可用", name)
	}
	return f, nil
}

// scriptError turns a goja failure into the Chinese message the editor shows.
func scriptError(err error) error {
	return errors.New(jsErrorText(err))
}

func jsErrorText(err error) string {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if interrupted.Value() == "timeout" {
			return fmt.Sprintf("脚本运行超过 %s", scriptTimeout)
		}
		return "脚本被中断"
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return "脚本出错：" + ex.Error()
	}
	return "脚本出错：" + err.Error()
}
