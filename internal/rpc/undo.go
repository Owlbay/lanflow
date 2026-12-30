package rpc

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Undo (`lanflow ctl undo`): before an agent's configuration write the
// server snapshots what the write touches (settings, custom rules,
// overrides, proxy chains, a group's selection, the current subscription) and keeps a
// restore function; Undo runs the newest one. The stack lives in memory
// for the life of the app.

const undoKeep = 20

type undoEntry struct {
	at     time.Time
	client string
	method string
	desc   string
	// high: the write was a high-impact one (guard.checkHigh), and so is
	// taking it back.
	high bool
	// restore takes the write back. note, when not empty, says what it
	// left as it is and why; it is added to the description.
	restore func() (note string, err error)
}

type undoStack struct {
	mu      sync.Mutex
	entries []undoEntry
}

func (u *undoStack) push(e undoEntry) {
	e.at = time.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.entries = append(u.entries, e)
	if len(u.entries) > undoKeep {
		u.entries = append([]undoEntry(nil), u.entries[len(u.entries)-undoKeep:]...)
	}
}

// peek returns the newest entry without taking it.
func (u *undoStack) peek() (undoEntry, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.entries) == 0 {
		return undoEntry{}, false
	}
	return u.entries[len(u.entries)-1], true
}

// putBack returns an entry pop took, with its time.
func (u *undoStack) putBack(e undoEntry) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.entries = append(u.entries, e)
}

func (u *undoStack) pop() (undoEntry, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.entries) == 0 {
		return undoEntry{}, false
	}
	e := u.entries[len(u.entries)-1]
	u.entries = u.entries[:len(u.entries)-1]
	return e, true
}

// UndoResult says what Undo reverted.
type UndoResult struct {
	Method string    `json:"method"`
	Client string    `json:"client"`
	At     time.Time `json:"at"`
	Desc   string    `json:"desc"`
}

var errNothingToUndo = i18n.Error("没有可以撤销的配置写入（只记录本次运行中 ctl 和 MCP 的写入）")

// undoSummary is what the consent dialog says of taking e back.
func undoSummary(e undoEntry) string {
	return truncate(i18n.Tf("Undo（%s：%s）", e.method, e.desc), 300)
}

// runUndo takes the newest write back. An entry that cannot be restored
// goes back on the stack: the call can be made again, and the writes
// before it are not taken back out of order.
func (s *Server) runUndo(ss *session) (UndoResult, error) {
	e, ok := s.undo.pop()
	if !ok {
		return UndoResult{}, errNothingToUndo
	}
	if e.high {
		// callAgentOp asked for the entry that was newest then; another
		// may have been pushed since. Once confirmed on this connection
		// the check asks nothing more.
		if err := s.guard.check(ss, "Undo", LevelWrite, true, undoSummary(e)); err != nil {
			s.undo.putBack(e)
			return UndoResult{}, err
		}
	}
	note, err := e.restore()
	if err != nil {
		s.undo.putBack(e)
		return UndoResult{}, fmt.Errorf(i18n.T("撤销 %s 失败: %w"), e.method, err)
	}
	return UndoResult{Method: e.method, Client: e.client, At: e.at, Desc: e.desc + note}, nil
}

// undoPrep finishes a snapshot once the write succeeded, given its
// results; nil restore means there is nothing to undo.
type undoPrep func(results []any) (restore func() (string, error), desc string)

// plain is a restore that leaves nothing out.
func plain(f func() error) func() (string, error) {
	return func() (string, error) { return "", f() }
}

// settingsWrites are the API methods that change settings, with the
// settings each one writes (nil: any). The settings are read before and
// after the call to know what it changed, and another writer may store
// something between the two reads: naming the method's own settings keeps
// that out of what undo takes back. PatchSettings is not among them: it
// knows exactly what it changed (patchSettings). The whole-settings
// methods are refused to agents and never get here.
var settingsWrites = map[string][]string{
	"SetMode": {"Mode"}, "SetMainGroup": {"MainGroup"}, "SetTUN": {"TUN"},
	"ApplyDNS": {"DNS"}, "ApplySniffer": {"Sniffer"},
	"SaveSettings": nil, "UpdateSettings": nil,
}

// onlyPaths is the filter of model.RevertSettings for paths (nil: all).
func onlyPaths(paths []string) func(string) bool {
	if paths == nil {
		return nil
	}
	return func(p string) bool { return pathIn(p, paths) }
}

var ruleWrites = map[string]bool{"SaveCustomRule": true, "DeleteCustomRule": true, "MoveCustomRule": true, "OptimizeCustomRules": true}

var overrideWrites = map[string]bool{
	"SaveOverride": true, "SaveOverrideEntry": true, "DeleteOverrideEntry": true,
	"MoveOverrideEntry": true, "UpdateOverrideEntry": true,
}

func argString(args []reflect.Value, i int) string {
	if i < len(args) && args[i].Kind() == reflect.String {
		return args[i].String()
	}
	return ""
}

// prepareUndo snapshots the state method is about to change.
func (s *Server) prepareUndo(method string, args []reflect.Value) undoPrep {
	api := s.o.API
	only, isSettings := settingsWrites[method]
	switch {
	case isSettings:
		old, locked := model.CloneSettings(api.Settings()), api.Status().AuthLocked
		return func([]any) (func() (string, error), string) {
			wrote := model.CloneSettings(api.Settings())
			return func() (string, error) { return restoreSettings(api, wrote, old, onlyPaths(only), locked) }, i18n.T("恢复之前的设置")
		}
	case ruleWrites[method]:
		old := api.CustomRules()
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return restoreRules(api, old) }), i18n.T("恢复之前的自定义规则")
		}
	case overrideWrites[method]:
		old := api.OverrideList()
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return restoreOverrides(api, old) }), i18n.T("恢复之前的覆写")
		}
	case method == "ApplyConfigFile":
		if len(args) > 1 && args[1].Kind() == reflect.Bool && args[1].Bool() {
			return nil // a dry run changes nothing
		}
		// A configuration file may change any setting, so all that
		// differs between the two reads counts as loaded from it; what
		// was changed again by the time of the undo is left (restoreSettings).
		oldSet, oldRules, oldOvs := model.CloneSettings(api.Settings()), api.CustomRules(), api.OverrideList()
		oldNodes := api.ManualNodes()
		oldChains := api.ProxyChains()
		locked := api.Status().AuthLocked
		return func([]any) (func() (string, error), string) {
			wrote := model.CloneSettings(api.Settings())
			return func() (string, error) {
				if err := restoreOverrides(api, oldOvs); err != nil {
					return "", err
				}
				if err := restoreManualNodes(api, oldNodes); err != nil {
					return "", err
				}
				if _, err := api.SetProxyChains(oldChains); err != nil {
					return "", err
				}
				if err := restoreRules(api, oldRules); err != nil {
					return "", err
				}
				return restoreSettings(api, wrote, oldSet, nil, locked)
			}, i18n.T("恢复加载配置文件之前的设置、覆写、手动节点、链式代理和自定义规则（订阅不恢复）")
		}
	case method == "SetProxyChains":
		// a rename rewrites custom rules too: both come back
		oldChains, oldRules := api.ProxyChains(), api.CustomRules()
		return func([]any) (func() (string, error), string) {
			return plain(func() error {
				if _, err := api.SetProxyChains(oldChains); err != nil {
					return err
				}
				return restoreRules(api, oldRules)
			}), i18n.T("恢复之前的链式代理")
		}
	case method == "SetRuleDisabled":
		idx := int(args[0].Int())
		rules := api.Rules()
		if idx < 0 || idx >= len(rules) {
			return nil
		}
		prev := rules[idx].Disabled
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.SetRuleDisabled(idx, prev) }), i18n.Tf("恢复第 %d 条规则的启用状态", idx+1)
		}
	case method == "SetSystemProxy":
		prev := api.Status().SystemProxy
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.SetSystemProxy(prev) }), i18n.T("恢复系统代理开关")
		}
	case method == "SelectProxy":
		group := argString(args, 0)
		prev, prevFixed := "", ""
		canFix := false
		for _, g := range api.Proxies().Groups {
			if g.Name == group {
				prev = g.Now
				prevFixed = g.Fixed
				canFix = g.CanFix()
			}
		}
		// 非 selector 分组（url-test/fallback）原本未固定时，撤销应调用 UnfixProxy 恢复自动选择，
		// 避免再次 SelectProxy 把原自动选中的节点强行固定住。
		if canFix && prevFixed == "" {
			return func([]any) (func() (string, error), string) {
				return plain(func() error { return api.UnfixProxy(group) }), i18n.Tf("取消「%s」固定节点，恢复自动选择", group)
			}
		}
		if canFix && prevFixed != "" {
			prev = prevFixed
		}
		if prev == "" {
			return nil
		}
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.SelectProxy(group, prev) }), i18n.Tf("「%s」改回「%s」", group, prev)
		}
	case method == "UnfixProxy":
		group := argString(args, 0)
		prevFixed := ""
		for _, g := range api.Proxies().Groups {
			if g.Name == group {
				prevFixed = g.Fixed
			}
		}
		if prevFixed == "" {
			return nil
		}
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.SelectProxy(group, prevFixed) }), i18n.Tf("「%s」恢复固定到「%s」", group, prevFixed)
		}
	case method == "UseSubscription":
		prev := api.Status().CurrentSubscription
		if prev == "" {
			return nil
		}
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.UseSubscription(prev) }), i18n.T("改回之前的订阅")
		}
	case method == "EditSubscription":
		in, _ := args[0].Interface().(model.Subscription)
		var prev *model.Subscription
		for _, sub := range api.Subscriptions() {
			if sub.ID == in.ID {
				sub := sub
				prev = &sub
			}
		}
		if prev == nil {
			return nil
		}
		return func([]any) (func() (string, error), string) {
			return plain(func() error { return api.EditSubscription(*prev) }), i18n.Tf("恢复订阅「%s」的设置", prev.Name)
		}
	case method == "ImportSubscriptionURL" || method == "ImportSubscriptionFile":
		prevCur := api.Status().CurrentSubscription
		return func(res []any) (func() (string, error), string) {
			if len(res) == 0 {
				return nil, ""
			}
			sub, ok := res[0].(model.Subscription)
			if !ok || sub.ID == "" {
				return nil, ""
			}
			return plain(func() error {
				if api.Status().CurrentSubscription == sub.ID {
					if prevCur == "" {
						return errors.New(i18n.T("新导入的订阅正在使用，且之前没有订阅可以切回"))
					}
					if err := api.UseSubscription(prevCur); err != nil {
						return err
					}
				}
				return api.DeleteSubscription(sub.ID)
			}), i18n.Tf("删除刚导入的订阅「%s」", sub.Name)
		}
	}
	return nil
}

// restoreSettings takes a settings write back: wrote is what the settings
// were right after it, old what they were before. Only the options the
// write changed (of those only names, when not nil) go back to old, and
// of them only those that still have the value the write gave them: what
// the user or another client set since stays and is named in note, as
// does what agents never change (UI state, the agent grants). authLocked is that
// old lacks a proxy authentication that could not be read (Status.AuthLocked):
// it comes back while the service still has it, sealed. Else what took its place
// stays, or the proxy would be open.
func restoreSettings(api app.API, wrote, old model.Settings, only func(string) bool, authLocked bool) (note string, err error) {
	old.UI = wrote.UI
	old.AgentGrants = wrote.AgentGrants
	write, lost := api.UpdateSettings, false
	if authLocked && !slices.Equal(wrote.Advanced.Authentication, old.Advanced.Authentication) {
		if r, ok := findIn[settingsRestorer](api); ok {
			write = func(base, next model.Settings) (err error) {
				lost, err = r.RestoreSettings(base, next)
				return err
			}
		} else {
			old.Advanced.Authentication, lost = wrote.Advanced.Authentication, true
		}
	}
	next, skipped := model.RevertSettings(api.Settings(), wrote, old, only)
	if err := write(wrote, next); err != nil {
		return "", err
	}
	if lost {
		note = i18n.T("；原来的代理认证读不到，没有恢复")
	}
	if len(skipped) > 0 {
		note += i18n.Tf("；以下设置项之后已在别处修改，未恢复：%s", strings.Join(skipped, ", "))
	}
	return note, nil
}

func sameRule(a, b model.CustomRule) bool {
	return a.Type == b.Type && a.Payload == b.Payload && a.Target == b.Target
}

// rulesRestorer is the optional write of a service that can put back a list
// of custom rules as it was (app.Service.RestoreCustomRules).
type rulesRestorer interface {
	RestoreCustomRules(rules []model.CustomRule) error
}

// settingsRestorer is the optional UpdateSettings of a service that knows
// whether it still has the authentication it cannot read
// (app.Service.RestoreSettings).
type settingsRestorer interface {
	RestoreSettings(base, next model.Settings) (authLost bool, err error)
}

// findIn finds a T in api or in the API it wraps.
func findIn[T any](api app.API) (found T, ok bool) {
	for api != nil {
		if r, ok := api.(T); ok {
			return r, true
		}
		w, ok := api.(interface{ Unwrap() app.API })
		if !ok {
			break
		}
		api = w.Unwrap()
	}
	return found, false
}

// restoreRules turns the custom rules back into old: at once and verbatim
// when the service can, else with the API's own operations, which check and
// rewrite the rules as saving them does: delete what is new, re-add or
// re-save what changed, then move rules into the old order.
func restoreRules(api app.API, old []model.CustomRule) error {
	if r, ok := findIn[rulesRestorer](api); ok {
		return r.RestoreCustomRules(old)
	}
	keep := map[string]bool{}
	for _, r := range old {
		keep[r.ID] = true
	}
	for _, r := range api.CustomRules() {
		if !keep[r.ID] {
			if err := api.DeleteCustomRule(r.ID); err != nil {
				return err
			}
		}
	}
	cur := api.CustomRules()
	byID := map[string]model.CustomRule{}
	for _, r := range cur {
		byID[r.ID] = r
	}
	for i := len(old) - 1; i >= 0; i-- {
		r := old[i]
		c, ok := byID[r.ID]
		if ok && sameRule(c, r) {
			continue
		}
		if !ok {
			r.ID = "" // a deleted rule comes back as a new one
		}
		if _, err := api.SaveCustomRule(r); err != nil {
			return err
		}
	}
	for i, want := range old {
		cur := api.CustomRules()
		if j := indexRule(cur, want, i); j > i {
			if err := api.MoveCustomRule(cur[j].ID, i-j); err != nil {
				return err
			}
		}
	}
	return nil
}

// indexRule finds want in rules from index from on: by ID, else by content
// (a rule re-added under a new ID).
func indexRule(rules []model.CustomRule, want model.CustomRule, from int) int {
	for k := from; k < len(rules); k++ {
		if rules[k].ID == want.ID {
			return k
		}
	}
	for k := from; k < len(rules); k++ {
		if sameRule(rules[k], want) {
			return k
		}
	}
	return -1
}

// restoreOverrides turns the override list back into old.
func restoreOverrides(api app.API, old []model.Override) error {
	keep := map[string]bool{}
	for _, o := range old {
		keep[o.ID] = true
	}
	for _, o := range api.OverrideList() {
		if !keep[o.ID] {
			if err := api.DeleteOverrideEntry(o.ID); err != nil {
				return err
			}
		}
	}
	byID := map[string]model.Override{}
	for _, o := range api.OverrideList() {
		byID[o.ID] = o
	}
	ids := make([]string, len(old))
	for i, o := range old {
		c, ok := byID[o.ID]
		if ok && c.Name == o.Name && c.Enabled == o.Enabled && c.Global == o.Global && c.Source == o.Source && c.URL == o.URL && c.IsScript() == o.IsScript() && c.Text == o.Text {
			ids[i] = o.ID
			continue
		}
		if !ok {
			o.ID = "" // deleted entries come back under a new ID
		}
		saved, err := api.SaveOverrideEntry(o)
		if err != nil {
			return err
		}
		ids[i] = saved.ID
	}
	for i, id := range ids {
		cur := api.OverrideList()
		for j, o := range cur {
			if o.ID == id && j != i {
				if err := api.MoveOverrideEntry(id, i-j); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// restoreManualNodes turns the manual nodes back into old.
func restoreManualNodes(api app.API, old []model.ManualNode) error {
	keep := map[string]bool{}
	for _, n := range old {
		keep[n.ID] = true
	}
	for _, n := range api.ManualNodes() {
		if !keep[n.ID] {
			if err := api.DeleteManualNode(n.ID); err != nil {
				return err
			}
		}
	}
	byID := map[string]model.ManualNode{}
	for _, n := range api.ManualNodes() {
		byID[n.ID] = n
	}
	for _, n := range old {
		c, ok := byID[n.ID]
		if ok && sameManualNode(c, n) {
			continue
		}
		if !ok {
			n.ID = ""
		}
		if _, err := api.SaveManualNode(n); err != nil {
			return err
		}
	}
	return nil
}

func sameManualNode(a, b model.ManualNode) bool {
	return reflect.DeepEqual(model.CloneManualNode(a), model.CloneManualNode(b))
}
