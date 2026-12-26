package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// Settings export / import (docs/design.md:485, P2). The file is
// lanflow.yaml (package syncfile, configdoc.go), the format configuration
// sync uses; the JSON export of earlier versions (model.SettingsExport)
// is still read. Subscription URLs carry access tokens, so they are
// written only when the user asks for them; machine-local items
// (syncfile.Excluded: the core path, the TUN choice, agent grants…) are
// never written and never overwritten by an import.

const (
	exportApp      = "lanflow"
	exportFormat   = 1
	maxImportBytes = 8 << 20 // refuse plaintext YAML/JSON settings larger than 8 MiB
)

// parseExport validates a JSON export of an earlier version.
func parseExport(data []byte) (model.SettingsExport, error) {
	var ex model.SettingsExport
	if err := json.Unmarshal(data, &ex); err != nil {
		return ex, fmt.Errorf(i18n.T("文件不是有效的 JSON：%v"), err)
	}
	if ex.App != exportApp {
		return ex, errors.New(i18n.T("这不是 Lanflow 导出的设置文件。"))
	}
	if ex.Format > exportFormat {
		return ex, fmt.Errorf(i18n.T("文件由更新版本的 Lanflow 导出（格式 %d），当前版本无法读取。"), ex.Format)
	}
	if ex.Settings == nil && ex.Overrides == nil && len(ex.CustomRules) == 0 && len(ex.ManualNodes) == 0 && len(ex.ProxyChains) == 0 && len(ex.Subscriptions) == 0 {
		return ex, errors.New(i18n.T("文件中没有可导入的内容。"))
	}
	for i, r := range ex.CustomRules {
		if _, err := validateCustomRule(r); err != nil {
			return ex, fmt.Errorf(i18n.T("第 %d 条自定义规则无效：%v"), i+1, err)
		}
	}
	for i, n := range ex.ManualNodes {
		v, err := profile.ValidateManualNode(n)
		if err != nil {
			return ex, fmt.Errorf(i18n.T("第 %d 个手动节点无效：%v"), i+1, err)
		}
		ex.ManualNodes[i] = v
	}
	for i, s := range ex.Subscriptions {
		if !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, "https://") {
			return ex, fmt.Errorf(i18n.T("第 %d 个订阅的链接无效。"), i+1)
		}
	}
	return ex, nil
}

// ExportSettings implements API.ExportSettings.
func (s *Service) ExportSettings(path string, includeSubs bool) error {
	if strings.TrimSpace(path) == "" {
		return errors.New(i18n.T("没有选择保存位置。"))
	}
	if err := s.configLocked(); err != nil {
		return err
	}
	data := s.encodeExport(includeSubs)
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf(i18n.T("写入 %s 失败：%v"), path, err)
	}
	return nil
}

// ImportSettings implements API.ImportSettings. Each part is applied
// through the normal paths (SaveSettings, SaveOverride, custom rules,
// ImportSubscriptionURL) so everything is validated the same way as a
// manual edit; parts that fail are reported in the summary and the rest
// still applies.
func (s *Service) ImportSettings(path string) (summary string, err error) {
	f, err := os.Open(path)
	if err != nil {
		err = fmt.Errorf(i18n.T("读取文件失败：%v"), err)
		s.logOp("import settings "+filepath.Base(path), err)
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	_ = f.Close()
	if err != nil {
		err = fmt.Errorf(i18n.T("读取文件失败：%v"), err)
		s.logOp("import settings "+filepath.Base(path), err)
		return "", err
	}
	return s.importSettingsBytes(filepath.Base(path), data)
}

// importSettingsBytes validates and imports plaintext YAML/JSON settings bytes
// directly in memory (used by ImportSettings and WebDAV RestoreBackup without
// writing decrypted secrets to disk).
func (s *Service) importSettingsBytes(name string, data []byte) (summary string, err error) {
	return s.mergeSettings(name, data, false)
}

// mergeSettings is importSettingsBytes; rulesAsIs adds the custom rules with
// their content as it is written, for a data pack, whose import has no
// summary to name the rules left out.
func (s *Service) mergeSettings(name string, data []byte, rulesAsIs bool) (summary string, err error) {
	defer func() { s.logOp("import settings "+name, err) }()
	if len(data) > maxImportBytes {
		return "", errors.New(i18n.T("文件过大，不像是 Lanflow 的设置文件。"))
	}
	ex, notes, err := s.parseImport(data)
	if err != nil {
		return "", err
	}

	if importsSecrets(ex) {
		if err := s.needKey(); err != nil {
			return "", err
		}
	}

	var done, skipped []string
	skipped = append(skipped, notes...)

	if ex.Settings != nil {
		// from a file, not made here: machine-local choices stay as they
		// are, and a WebDAV server it brings waits for a confirmation
		// before automatic backups go to it
		if err := s.saveLoadedSettings(*ex.Settings); err != nil {
			skipped = append(skipped, i18n.Tf("设置（%s）", err.Error()))
		} else {
			done = append(done, i18n.T("设置|项"))
		}
	}

	if ex.Overrides != nil {
		cur := s.Overrides()
		// The legacy single texts: from older files, or from the list's
		// "global" and per-subscription entries.
		global, globalType := ex.Overrides.Global, model.OverrideYAML
		perSub, types := map[string]string{}, map[string]string{}
		for id, text := range ex.Overrides.PerSub {
			// 旧格式 PerSub 只有 YAML 文本，显式标记为 YAML，避免落入 overrideType 的「空 = 保留本机类型」。
			perSub[id], types[id] = text, model.OverrideYAML
		}
		curType := map[string]string{}
		for _, o := range cur.List {
			curType[o.ID] = importOverrideType(o.Type)
		}
		var others []model.Override
		for _, o := range ex.Overrides.List {
			switch {
			case o.ID == "global":
				// 文件里省略的类型（空串）按 YAML 处理：这里不能沿用
				// overrideType 的「空 = 保留本机类型」，否则文件里的 YAML
				// 覆写会被当成脚本校验（本机同一 key 是脚本时必然失败）。
				global, globalType = o.Text, importOverrideType(o.Type)
			case s.hasSubscription(o.ID):
				perSub[o.ID], types[o.ID] = o.Text, importOverrideType(o.Type)
			default:
				others = append(others, o)
			}
		}
		if global != cur.Global || (global != "" && globalType != curType["global"]) {
			if err := s.SaveOverride("global", globalType, global); err != nil {
				skipped = append(skipped, i18n.Tf("全局覆写（%s）", err.Error()))
			} else {
				done = append(done, i18n.T("全局覆写|项"))
			}
		}
		applied, unknown := 0, 0
		for id, text := range perSub {
			if !s.hasSubscription(id) {
				unknown++
				continue
			}
			if text == cur.PerSub[id] && (text == "" || types[id] == curType[id]) {
				continue
			}
			if err := s.SaveOverride(id, types[id], text); err != nil {
				skipped = append(skipped, i18n.Tf("订阅覆写（%s）", err.Error()))
				continue
			}
			applied++
		}
		if applied > 0 {
			done = append(done, fmt.Sprintf(i18n.T("%d 条订阅覆写"), applied))
		}
		if unknown > 0 {
			skipped = append(skipped, fmt.Sprintf(i18n.T("%d 条订阅覆写（对应的订阅不在本机）"), unknown))
		}
		n, errs := s.mergeOverrideList(others, cur.List)
		if n > 0 {
			done = append(done, fmt.Sprintf(i18n.T("%d 条覆写"), n))
		}
		skipped = append(skipped, errs...)
	}

	// manual nodes before proxy chains and rules, which may target them
	if len(ex.ManualNodes) > 0 {
		n, err := s.mergeManualNodes(ex.ManualNodes)
		switch {
		case err != nil:
			skipped = append(skipped, i18n.Tf("手动节点（%s）", err.Error()))
		case n > 0:
			done = append(done, fmt.Sprintf(i18n.T("%d 个手动节点"), n))
		}
	}

	// chains before the rules, which may target them
	if len(ex.ProxyChains) > 0 {
		n, err := s.mergeProxyChains(ex.ProxyChains)
		switch {
		case err != nil:
			skipped = append(skipped, i18n.Tf("链式代理（%s）", err.Error()))
		case n > 0:
			done = append(done, fmt.Sprintf(i18n.T("%d 条链式代理"), n))
		}
	}

	if len(ex.CustomRules) > 0 {
		n, bad, err := s.mergeCustomRules(ex.CustomRules, rulesAsIs)
		switch {
		case err != nil:
			skipped = append(skipped, i18n.Tf("自定义规则（%s）", err.Error()))
		case n > 0:
			done = append(done, fmt.Sprintf(i18n.T("%d 条自定义规则"), n))
		}
		skipped = append(skipped, bad...)
	}

	if len(ex.Subscriptions) > 0 {
		have := map[string]bool{}
		for _, sub := range s.Subscriptions() {
			have[sub.URL] = true
		}
		n := 0
		for _, es := range ex.Subscriptions {
			if have[es.URL] {
				continue
			}
			sub, err := s.ImportSubscriptionURL(es.URL, es.Name, es.UserAgent, es.ViaProxy, false)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf(i18n.T("订阅「%s」（%v）"), es.Name, err))
				continue
			}
			if es.AutoUpdateHours != sub.AutoUpdateHours {
				sub.AutoUpdateHours = es.AutoUpdateHours
				_ = s.EditSubscription(sub)
			}
			n++
		}
		if n > 0 {
			done = append(done, fmt.Sprintf(i18n.T("%d 个订阅"), n))
		}
	}

	if len(done) == 0 {
		if len(skipped) == 0 {
			return i18n.T("设置与文件中的一致，没有需要导入的内容。"), nil
		}
		return "", errors.New(i18n.T("没有导入任何内容：") + strings.Join(skipped, i18n.T("；")))
	}
	summary = i18n.T("已导入 ") + strings.Join(done, i18n.T("、"))
	if len(skipped) > 0 {
		summary += i18n.Tf("。未导入：%s", strings.Join(skipped, i18n.T("；")))
	}
	return summary, nil
}

// hasSubscription reports whether id is a subscription on this machine.
func (s *Service) hasSubscription(id string) bool {
	_, ok := s.d.store.Get(id)
	return ok
}

// importOverrideType resolves the type of an override entry read from a file:
// an omitted type ("") is OverrideYAML, its default. It must not be left to
// overrideType, where "" means "keep the type stored on this machine".
func importOverrideType(typ string) string {
	if typ == model.OverrideJS {
		return model.OverrideJS
	}
	return model.OverrideYAML
}

// mergeOverrideList adds the imported override entries as new entries
// (local IDs are assigned here), skipping those an entry of the same name
// and text already covers. It returns how many were added and the
// failures.
func (s *Service) mergeOverrideList(in, cur []model.Override) (int, []string) {
	have := map[string]bool{}
	for _, o := range cur {
		have[o.Name+"\x00"+importOverrideType(o.Type)+"\x00"+o.Text] = true
	}
	n := 0
	var errs []string
	for _, o := range in {
		if have[o.Name+"\x00"+importOverrideType(o.Type)+"\x00"+o.Text] {
			continue
		}
		o.ID = ""
		saved, err := s.SaveOverrideEntry(o)
		if err != nil {
			errs = append(errs, i18n.Tf("覆写「%s」（%s）", o.Name, err.Error()))
			continue
		}
		have[saved.Name+"\x00"+saved.Text] = true
		n++
	}
	return n, errs
}

// mergeCustomRules appends the imported rules that do not exist yet, their
// content as NormalizeCustomRule writes it unless asIs. It returns how many
// were added and the rules left out, the rest still applies: a backup may
// hold rules an earlier version saved that the core never matches. Some
// cannot be written so that it does. Others would come to life next to a
// rule with that content which works already, and take its traffic over (or
// never get any).
func (s *Service) mergeCustomRules(in []model.CustomRule, asIs bool) (added int, bad []string, err error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.d.store.CustomRules()
	// A rule stored in another spelling counts only when the core reads it
	// the same: *.a.com does not stand for a.com, which matches.
	stored := map[string]bool{} // ruleKey
	live := map[string]bool{}   // type and content of the rules that work, here or in the file
	for _, r := range old {
		stored[ruleKey(r)] = true
		r.Payload = CoreRulePayload(r)
		stored[ruleKey(r)] = true
		live[r.Type+","+r.Payload] = true
	}
	for _, r := range in {
		if r, err := validateCustomRule(r); err == nil {
			live[r.Type+","+CoreRulePayload(r)] = true
		}
	}
	seen := maps.Clone(stored)
	rules := append([]model.CustomRule(nil), old...)
	for i, r := range in {
		r, err := validateCustomRule(r)
		if err != nil {
			return 0, nil, err
		}
		if seen[ruleKey(r)] {
			continue // as stored here, e.g. this machine's own backup
		}
		if !asIs {
			was := r
			if r, err = NormalizeCustomRule(r); err != nil {
				bad = append(bad, i18n.Tf("第 %d 条自定义规则「%s」（%s）", i+1, r.Payload, err.Error()))
				continue
			}
			if r.Payload != CoreRulePayload(was) && live[r.Type+","+r.Payload] && !stored[ruleKey(r)] {
				why := i18n.Tf("这种写法原来不会命中，改写成 %s 后与另一条生效的规则内容相同，为保持原来的走向而跳过", r.Payload)
				bad = append(bad, i18n.Tf("第 %d 条自定义规则「%s」（%s）", i+1, was.Payload, why))
				continue
			}
		}
		if seen[ruleKey(r)] {
			continue
		}
		seen[ruleKey(r)] = true
		r.ID = "" // the store assigns local IDs
		rules = append(rules, r)
		added++
	}
	if added == 0 {
		return 0, bad, nil
	}
	if _, err := s.applyCustomRules(old, rules); err != nil {
		return 0, bad, err
	}
	return added, bad, nil
}

// importsSecrets reports whether ex has anything that is sealed on the disk.
func importsSecrets(ex model.SettingsExport) bool {
	return len(ex.Subscriptions) > 0 || ex.Settings != nil && len(ex.Settings.Advanced.Authentication) > 0 ||
		slices.ContainsFunc(ex.ManualNodes, func(n model.ManualNode) bool { return newNodeSecret(nil, n) })
}

// mergeProxyChains adds the imported chains whose names this machine does
// not have yet, keeping their IDs where free.
func (s *Service) mergeProxyChains(in []model.ProxyChain) (int, error) {
	cur := s.ProxyChains()
	names, ids := map[string]bool{}, map[string]bool{}
	for _, c := range cur {
		names[c.Name], ids[c.ID] = true, true
	}
	next := model.CloneProxyChains(cur)
	n := 0
	for _, c := range model.CloneProxyChains(in) {
		c.Name = strings.TrimSpace(c.Name)
		if names[c.Name] {
			continue
		}
		if ids[c.ID] {
			c.ID = ""
		}
		names[c.Name], ids[c.ID] = true, true
		next = append(next, c)
		n++
	}
	if n == 0 {
		return 0, nil
	}
	if _, err := s.SetProxyChains(next); err != nil {
		return 0, err
	}
	return n, nil
}

// mergeManualNodes adds the imported manual nodes whose names this machine
// does not have yet, keeping their IDs where free.
func (s *Service) mergeManualNodes(in []model.ManualNode) (int, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	defer s.byUser()()

	old := s.d.store.ManualNodes()
	names, ids := map[string]bool{}, map[string]bool{}
	for _, n := range old {
		names[n.Name], ids[n.ID] = true, true
	}
	next := model.CloneManualNodes(old)
	added := 0
	for _, n := range model.CloneManualNodes(in) {
		v, err := profile.ValidateManualNode(n)
		if err != nil {
			return 0, err
		}
		if names[v.Name] {
			continue
		}
		if ids[v.ID] {
			v.ID = ""
		}
		names[v.Name], ids[v.ID] = true, true
		next = append(next, v)
		added++
	}
	if added == 0 {
		return 0, nil
	}
	profile.AssignNodeIDs(next)

	s.mu.Lock()
	bin := s.state.coreBin
	s.mu.Unlock()

	var p prepared
	if bin != "" {
		var err error
		if p, err = s.prepare(composeArgs{manualNodes: next, useManualNodes: true}); err != nil {
			return 0, err
		}
	}
	if _, err := s.d.store.SetManualNodes(next); err != nil {
		p.discard()
		return 0, fmt.Errorf(i18n.T("保存手动节点失败：%v"), err)
	}
	s.refreshStore(TopicProxies, TopicStatus)
	s.markSyncDirty()

	_, hasSub := s.d.store.Current()
	if s.running() {
		var err error
		if p.tmp != "" {
			err = s.reloadPrepared(p)
		} else {
			err = s.reloadLocked()
		}
		if err != nil {
			_, _ = s.d.store.SetManualNodes(old)
			s.refreshStore(TopicProxies, TopicStatus)
			return 0, err
		}
		return added, nil
	}
	p.discard()
	if !hasSub && len(old) == 0 && bin != "" && s.mayStartItself(startFirst) {
		_ = s.startLocked()
	}
	return added, nil
}
