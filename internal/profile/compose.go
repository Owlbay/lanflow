package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// Layer names shown in the runtime config view.
const (
	layerSub         = "订阅"
	layerSubOverride = "订阅覆写"
	layerGlobal      = "全局覆写"
	layerCustom      = "自定义规则"
	layerLanflow     = "Lanflow 设置"
)

// Probe listener / group names (docs/exit-map.md §3.2).
const (
	probeListenerName = "lanflow-probe"
	probeGroupName    = "LANFLOW-PROBE"
)

// Keys removed from the final config: the controller is passed on the
// command line and only mixed-port is used for inbound traffic.
var strippedKeys = []string{
	"external-controller", "external-controller-tls", "external-controller-unix",
	"external-controller-pipe", "external-ui", "external-ui-url", "external-ui-name",
	"secret", "port", "socks-port", "redir-port", "tproxy-port",
}

// Built-in policies accepted as custom rule targets.
var builtinTargets = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE"}

var defaultNameservers = []string{"https://doh.pub/dns-query", "https://dns.alidns.com/dns-query"}

// DefaultBootstrapDNS are plain-IP resolvers emitted as dns.default-nameserver
// when another DNS server uses a domain hostname, avoiding circular resolution.
var DefaultBootstrapDNS = []string{"223.5.5.5", "119.29.29.29"}

// DefaultFakeIPFilter lists domain/wildcard patterns that must bypass fake-ip
// (pure patterns only, no geosite:, so offline configs pass core validation).
var DefaultFakeIPFilter = []string{
	"*.lan", "*.local", "*.localdomain",
	"+.msftconnecttest.com", "+.msftncsi.com",
	"localhost.ptlogin2.qq.com", "localhost.sec.qq.com",
	"time.*.com", "ntp.*.com", "*.ntp.org.cn",
	"+.pool.ntp.org",
	"+.stun.*.*", "+.stun.*.*.*",
	"+.push.apple.com",
	"connectivitycheck.gstatic.com",
	"captive.apple.com",
}

// DefaultSnifferSkipDomains lists domains known to break when their SNI/Host
// overrides the destination address.
var DefaultSnifferSkipDomains = []string{
	"Mijia Cloud", "+.push.apple.com", "dlg.io.mi.com",
}

// IPv6 handling. Mihomo's own `ipv6` switch does more than disable AAAA:
// when it is off the core strips the TUN's inet6 address (config.parseIPV6),
// so the TUN routes only IPv4 and every IPv6 connection of every app leaves
// the machine directly, unproxied, wherever the LAN offers IPv6 (even a ULA
// with NAT66). The core switch therefore always stays on and the TUN always
// gets an inet6 address (auto-route then takes ::/0 as well); Lanflow's own
// IPv6 setting governs the resolver (dns.ipv6: no AAAA when off) and, when
// off, rejects IPv6 destinations at the top of the rules, so an IPv6
// literal entering the TUN is refused (RST, apps fall back to IPv4) instead
// of being dialed. In global mode rules are skipped and such a connection
// goes to the proxy, which is still not a leak from this machine.
const (
	TUNInet6Address    = "fdfe:dcba:9876::1/126" // Mihomo's default, made explicit
	ipv6RejectRule     = "IP-CIDR6,::/0,REJECT,no-resolve"
	blockNonCNQUICRule = "AND,((NETWORK,UDP),(DST-PORT,443),(NOT,((GEOSITE,cn))),(NOT,((GEOIP,CN,no-resolve))),(NOT,((GEOIP,LAN,no-resolve)))),REJECT"
)

// composer carries the document being built and the layer attribution.
type composer struct {
	root      *yaml.Node
	layer     string
	skipLines bool
	// profileName is the subscription's name, handed to scripts (script.go).
	profileName string
	// logScript receives what a script prints (Input.ScriptLog), nil when
	// nobody wants it.
	logScript func(layer, line string)
	keySrc    map[string]string // top-level key -> layer that last set it
	// nodeSrc is the layer of the nodes the overrides and Lanflow brought in,
	// for display; the subscription's own are not in it.
	nodeSrc map[*yaml.Node]string
	// own is the layer of the items Lanflow added itself (mark). The layers
	// find their own items by it (scrubCaptureRefs, hoistCaptureRules,
	// excludeChainClones), never by nodeSrc: an override entry is named by
	// the user and may be called like one of the layers. It is needed for
	// the config itself, so with SkipLines too.
	own map[*yaml.Node]string
	// customNodes are the nodes addCustomRules made, one per custom rule
	// in order.
	customNodes []*yaml.Node
	// findProcessOverridden: an override wrote find-process-mode, so the
	// default leaves it (applyAdvanced). Not read from keySrc, which has no
	// scripts with SkipLines and goes by names the user may choose.
	findProcessOverridden bool
}

func (c *composer) touched(key string, replaced bool) {
	if key == findProcessKey {
		c.findProcessOverridden = true
	}
	if replaced || c.keySrc[key] == "" {
		c.keySrc[key] = c.layer
	}
}

// set replaces a top-level key with v on behalf of the current layer.
func (c *composer) set(key string, v *yaml.Node) {
	mapSet(c.root, key, v)
	c.keySrc[key] = c.layer
}

// sub returns the top-level mapping key, creating it (as a mapping) when it
// is absent or not a mapping.
func (c *composer) sub(key string) *yaml.Node {
	v := deref(mapGet(c.root, key))
	if v == nil || v.Kind != yaml.MappingNode {
		v = mapNode()
	}
	c.set(key, v)
	return v
}

// seq returns the top-level sequence key, creating it when absent or not a
// sequence. Items appended later are attributed individually (see render),
// so an existing list keeps its key attribution.
func (c *composer) seq(key string) *yaml.Node {
	v := deref(mapGet(c.root, key))
	if v == nil || v.Kind != yaml.SequenceNode {
		v = seqNode()
		c.set(key, v)
		return v
	}
	if mapIndex(c.root, key) < 0 {
		mapSet(c.root, key, v)
	}
	return v
}

// mark attributes n, which the current layer adds, and its descendants to it.
func (c *composer) mark(n *yaml.Node) *yaml.Node {
	c.own[n] = c.layer
	walk(n, func(x *yaml.Node) { c.nodeSrc[x] = c.layer })
	return n
}

// layerError says which override err comes from. The two layers of the
// overrides made before overrides had names go by the names the layers have
// in the runtime config's preview; the others go by the user's own names.
func layerError(name string, err error) error {
	if name == layerSubOverride || name == layerGlobal {
		name = i18n.T(i18n.KeyOf(name+"|layer", []string{"订阅覆写|layer", "全局覆写|layer"}))
	}
	return errors.New(i18n.Tf("%s%s|覆写报错", name, err.Error()))
}

// applyOverrideLayer applies one override: a YAML text merged into the
// document, or a script run on it (script.go).
func (c *composer) applyOverrideLayer(l Layer) error {
	if l.Type == model.OverrideJS {
		return c.applyScriptLayer(l)
	}
	over, err := parseOverride(l.Text)
	if err != nil {
		return layerError(l.Name, err)
	}
	if over == nil {
		return nil
	}
	c.layer = l.Name
	walk(over, func(n *yaml.Node) { c.nodeSrc[n] = l.Name })
	if err := mergeOverride(c.root, over, c); err != nil {
		return layerError(l.Name, err)
	}
	return nil
}

// applyScriptLayer runs a JavaScript override on the document built so far
// and replaces the document with what it returned. Lines the script left
// alone keep their layer; everything else is attributed to the entry.
func (c *composer) applyScriptLayer(l Layer) error {
	// 与空 YAML 覆写保持一致：纯空白脚本直接跳过，不触发“缺少 main 函数”报错。
	if strings.TrimSpace(l.Text) == "" {
		return nil
	}
	before := c.root
	a := c.attribution()
	out, beforeJSON, err := applyScriptWithJSON(l.Text, c.profileName, before, c.scriptLog(l.Name))
	if err != nil {
		return layerError(l.Name, err)
	}
	c.root, c.layer = out, l.Name
	// 脚本把配置原样交回来（比如没改模板）时保留原文档：注释、锚点、flow
	// 写法都不动，预览差异也就不会显示成“整份都改了”。内容相同才这么做，
	// 比较用 JSON 指纹（"?" 开头表示解码失败，不参与比较）。
	fb := string(beforeJSON)
	if fo := fingerprint(out); fo == fb && strings.HasPrefix(fo, "{") {
		c.root = before
	} else {
		// 保序与 skipLines 无关：预览差异（skipLines）恰恰最需要它。
		restoreOrder(c.root, before)
	}
	c.restoreAttribution(a, l.Name)
	if v := mapGet(c.root, findProcessKey); v != nil {
		if was := mapGet(before, findProcessKey); was == nil || fingerprint(was) != fingerprint(v) {
			c.findProcessOverridden = true
		}
	}
	return nil
}

// scriptLog returns the sink for what a script prints, nil when there is none.
func (c *composer) scriptLog(layer string) func(string) {
	if c.logScript == nil {
		return nil
	}
	return func(line string) { c.logScript(layer, line) }
}

// attribution is the layer labels of the top-level keys and of the items of
// their sequences, snapshotted before a script rewrites the whole document.
// Values are compared by fingerprint (the JSON of their content), so the
// quoting an override uses does not matter.
type attribution struct {
	value map[string]string            // key -> fingerprint of its value
	src   map[string]string            // key -> layer
	items map[string]map[string]string // key -> item fingerprint -> layer
}

func (c *composer) attribution() *attribution {
	if c.skipLines {
		return nil
	}
	a := &attribution{value: map[string]string{}, src: map[string]string{}, items: map[string]map[string]string{}}
	for i := 0; i+1 < len(c.root.Content); i += 2 {
		k, v := c.root.Content[i], c.root.Content[i+1]
		a.value[k.Value] = fingerprint(v)
		a.src[k.Value] = c.keySrc[k.Value]
		if deref(v).Kind != yaml.SequenceNode {
			continue
		}
		m := map[string]string{}
		for _, item := range deref(v).Content {
			m[fingerprint(item)] = c.nodeSrc[item]
		}
		a.items[k.Value] = m
	}
	return a
}

// restoreAttribution relabels the document a script produced: a top-level
// key whose value is unchanged keeps its layer (and so do the items of its
// sequence), everything else belongs to layer. Key order is restoreOrder's
// business.
func (c *composer) restoreAttribution(a *attribution, layer string) {
	if a == nil || c.skipLines {
		return
	}
	for i := 0; i+1 < len(c.root.Content); i += 2 {
		k, v := c.root.Content[i], c.root.Content[i+1]
		key := k.Value
		if fp, known := a.value[key]; known && fp == fingerprint(v) {
			c.keySrc[key] = a.src[key]
		} else {
			c.keySrc[key] = layer
		}
		if deref(v).Kind != yaml.SequenceNode {
			continue
		}
		known := a.items[key]
		for _, item := range deref(v).Content {
			itemSrc := layer
			if s, ok := known[fingerprint(item)]; ok {
				itemSrc = s
			}
			c.nodeSrc[item] = itemSrc
		}
	}
}

// restoreOrder makes the document a script returned look like before
// wherever the script left it alone. A script receives the config as a plain
// object and hands it back as JSON, which loses what JSON cannot say: the
// key order (a Go map sorts its keys), comments and quoting, and the spelling
// of scalars — 0123, 1e5, 0x10, .inf, a date or an integer past 2^53 would
// come back as some other number or string, and a password or short-id
// written that way would silently change. So:
//
//   - a value whose content (fingerprint) did not change is replaced by the
//     original node, as written;
//   - mappings get back their key order, keys the script added follow in its
//     own order;
//   - sequence items pair by name, then by content, then by position, so an
//     item that is still there keeps its form wherever the script moved it.
func restoreOrder(after, before *yaml.Node) {
	b := deref(before)
	if after == nil || b == nil || after.Kind == yaml.AliasNode {
		return
	}
	if after.Kind == yaml.ScalarNode {
		if b.Kind == yaml.ScalarNode && fingerprint(after) == fingerprint(b) {
			after.Tag, after.Value, after.Style = b.Tag, b.Value, b.Style
		}
		return
	}
	if after.Kind != b.Kind {
		return
	}
	// Reusing a whole subtree keeps its comments and flow style, but an alias
	// in it may point at an anchor outside it, which the new document does
	// not have: such a subtree is walked instead.
	if !hasAlias(b) && fingerprint(after) == fingerprint(b) {
		anchor := after.Anchor
		*after = *b
		if anchor == "" {
			after.Anchor = b.Anchor
		}
		return
	}
	switch after.Kind {
	case yaml.MappingNode:
		sortKeys(after, b)
		for i := 0; i+1 < len(after.Content); i += 2 {
			restoreOrder(after.Content[i+1], mapGet(b, after.Content[i].Value))
		}
	case yaml.SequenceNode:
		// Pair the items by name first (a proxy or a group carries a unique
		// one): a script that reorders them keeps each item's own spelling.
		afterRest, beforeRest := pairByName(after, b)
		// Then pair what is left by content: a script that unshifts a new item
		// into a list without names (rules, a scalar list) moves every index,
		// and pairing by position would rewrite the items it never touched
		// (012345 would come back as 5349).
		afterRest, beforeRest = pairByFingerprint(afterRest, beforeRest)
		// What still is left is paired in order, so an item the script renamed
		// still comes back from its original when another one was added.
		for i := 0; i < len(afterRest) && i < len(beforeRest); i++ {
			restoreOrder(afterRest[i], beforeRest[i])
		}
	}
}

// pairByName 只恢复前后两侧都唯一的名称。同名项保留原序，交给内容指纹优先配对，
// 避免脚本删除或移动其中一项后，另一项提前占用它的原始拼写。
func pairByName(after, before *yaml.Node) ([]*yaml.Node, []*yaml.Node) {
	byName := map[string][]*yaml.Node{}
	for _, item := range before.Content {
		if name := itemName(item); name != "" {
			byName[name] = append(byName[name], item)
		}
	}
	afterCount := map[string]int{}
	for _, item := range after.Content {
		if name := itemName(item); name != "" {
			afterCount[name]++
		}
	}
	used := map[*yaml.Node]bool{}
	var afterRest []*yaml.Node
	for _, item := range after.Content {
		name := itemName(item)
		list := byName[name]
		if len(list) != 1 || afterCount[name] != 1 {
			afterRest = append(afterRest, item)
			continue
		}
		used[list[0]] = true
		restoreOrder(item, list[0])
	}
	var beforeRest []*yaml.Node
	for _, item := range before.Content {
		if !used[item] {
			beforeRest = append(beforeRest, item)
		}
	}
	return afterRest, beforeRest
}

// pairByFingerprint restores in place the items of after whose content matches
// an item of before, and returns the items neither side paired, in their own
// order. Two items that read back the same are interchangeable, so a match
// keeps its own spelling wherever the script moved it.
func pairByFingerprint(after, before []*yaml.Node) ([]*yaml.Node, []*yaml.Node) {
	if len(after) == 0 || len(before) == 0 {
		return after, before
	}
	byPrint := map[string][]*yaml.Node{}
	for _, item := range before {
		key := fingerprint(item)
		byPrint[key] = append(byPrint[key], item)
	}
	used := map[*yaml.Node]bool{}
	var afterRest []*yaml.Node
	for _, item := range after {
		key := fingerprint(item)
		list := byPrint[key]
		if len(list) == 0 {
			afterRest = append(afterRest, item)
			continue
		}
		byPrint[key] = list[1:]
		used[list[0]] = true
		restoreOrder(item, list[0])
	}
	var beforeRest []*yaml.Node
	for _, item := range before {
		if !used[item] {
			beforeRest = append(beforeRest, item)
		}
	}
	return afterRest, beforeRest
}

// itemName returns the value of a mapping item's "name" key, and "" for any
// other node: only mappings are paired by name, lists of scalars keep their
// order.
func itemName(n *yaml.Node) string {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return ""
	}
	if v := mapGet(n, "name"); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

// hasAlias reports whether an alias node (or a merge key) occurs under n.
func hasAlias(n *yaml.Node) bool {
	found := false
	var visit func(*yaml.Node)
	visit = func(n *yaml.Node) {
		if n == nil || found {
			return
		}
		if n.Kind == yaml.AliasNode {
			found = true
			return
		}
		for _, c := range n.Content {
			visit(c)
		}
	}
	visit(n)
	return found
}

// sortKeys puts the pairs of m in the key order of before; keys m does not
// share with it stay behind, in their own order.
func sortKeys(m, before *yaml.Node) {
	if len(m.Content) < 4 || len(before.Content) < 2 {
		return
	}
	pos := make(map[string]int, len(before.Content)/2)
	for i := 0; i+1 < len(before.Content); i += 2 {
		if _, known := pos[before.Content[i].Value]; !known {
			pos[before.Content[i].Value] = i
		}
	}
	type pair struct{ k, v *yaml.Node }
	pairs := make([]pair, 0, len(m.Content)/2)
	for i := 0; i+1 < len(m.Content); i += 2 {
		pairs = append(pairs, pair{m.Content[i], m.Content[i+1]})
	}
	slices.SortStableFunc(pairs, func(x, y pair) int {
		xi, xok := pos[x.k.Value]
		yi, yok := pos[y.k.Value]
		switch {
		case xok && yok:
			return xi - yi
		case xok:
			return -1
		case yok:
			return 1
		}
		return 0
	})
	out := make([]*yaml.Node, 0, len(m.Content))
	for _, p := range pairs {
		out = append(out, p.k, p.v)
	}
	m.Content = out
}

// fingerprint identifies a node by content, ignoring quoting and key order.
func fingerprint(n *yaml.Node) string {
	if s, ok := fastRuleStringFingerprint(n); ok {
		return s
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return "?" + n.Value
	}
	// 与 documentJSON 保持一致：把非字符串键（map[any]any）规整为字符串键，
	// 避免含数字键的配置在原样返回零差异比对和来源归属中失配。
	data, err := json.Marshal(jsonSafe(v))
	if err != nil {
		return "?" + n.Value
	}
	return string(data)
}

func fastRuleStringFingerprint(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag != "!!str" || n.Style == yaml.LiteralStyle || n.Style == yaml.FoldedStyle {
		return "", false
	}
	v := n.Value
	if !hasRulePrefix(v) || !utf8.ValidString(v) {
		return "", false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c < 0x20 || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return "", false
		}
	}
	if strings.ContainsRune(v, '\u2028') || strings.ContainsRune(v, '\u2029') {
		return "", false
	}
	return `"` + v + `"`, true
}

func hasRulePrefix(s string) bool {
	for _, p := range []string{
		"DOMAIN-SUFFIX,", "DOMAIN-KEYWORD,", "DOMAIN-REGEX,", "DOMAIN,",
		"IP-CIDR6,", "IP-CIDR,", "SRC-IP-CIDR,",
		"GEOIP,", "GEOSITE,", "RULE-SET,",
		"PROCESS-NAME,", "PROCESS-PATH,",
		"DST-PORT,", "SRC-PORT,", "NETWORK,",
		"AND,", "OR,", "NOT,", "MATCH,",
	} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func compose(in Input) (Output, error) {
	var root *yaml.Node
	var err error
	if len(strings.TrimSpace(string(in.Subscription))) == 0 && len(in.ManualNodes) > 0 {
		root = mapNode("rules", strSeq([]string{"MATCH," + ManualGroupName}))
	} else {
		root, err = parseDoc(in.Subscription)
		if err != nil {
			return Output{}, fmt.Errorf(i18n.T("订阅内容%s"), err.Error())
		}
	}
	c := &composer{root: root, layer: layerSub, skipLines: in.SkipLines, profileName: in.SubName,
		logScript: in.ScriptLog, keySrc: map[string]string{},
		nodeSrc: map[*yaml.Node]string{}, own: map[*yaml.Node]string{}}
	for i := 0; i+1 < len(root.Content); i += 2 {
		c.keySrc[root.Content[i].Value] = layerSub
	}

	// 允许局域网 off: what the subscription itself listens on stays on
	// this machine (lan.go); the override layers below are the user's own.
	var lanWarns []string
	if !in.Managed.AllowLAN {
		lanWarns = confineSubscription(root, in.DNS.TakeOver)
	}

	if err := c.applyOverrideLayer(Layer{Name: layerSubOverride, Text: in.SubOverride}); err != nil {
		return Output{}, err
	}
	if err := c.applyOverrideLayer(Layer{Name: layerGlobal, Text: in.GlobalOverride}); err != nil {
		return Output{}, err
	}
	for _, l := range in.Overrides {
		if err := c.applyOverrideLayer(l); err != nil {
			return Output{}, err
		}
	}
	// A script layer replaces the whole document (applyScriptLayer), so the
	// local root must follow c.root: everything below reads it.
	root = c.root

	// ---- Lanflow settings ----
	c.layer = layerLanflow
	if in.DNS.TakeOver {
		c.set("dns", dnsNode(in.DNS, in.Managed.IPv6))
		if len(in.DNS.Hosts) > 0 {
			c.set("hosts", kvMap(in.DNS.Hosts))
		}
	} else if d := deref(mapGet(root, "dns")); in.Managed.TUN && dnsMissingOrDisabled(d) {
		c.set("dns", dnsNode(model.DNSSettings{
			FakeIPFilter:     DefaultFakeIPFilter,
			DirectNameserver: []string{"system"},
		}, in.Managed.IPv6))
	}

	if in.Sniffer.TakeOver {
		c.set("sniffer", snifferNode(in.Sniffer))
	} else {
		sn := c.sub("sniffer")
		mapSet(sn, "enable", boolNode(in.Sniffer.Enable))
	}

	applyGeo(c, in.Geo)

	if !in.Managed.IPv6 {
		// IPv6 off: no AAAA from whichever dns section is in force, and
		// IPv6 destinations refused ahead of the subscription's rules (see
		// TUNInet6Address). The custom rules, added next, stay in front of
		// it: a user's own IP-CIDR6 rule is a deliberate exception.
		if d := deref(mapGet(root, "dns")); d != nil && d.Kind == yaml.MappingNode {
			mapSet(d, "ipv6", boolNode(false))
		}
		rs := c.seq("rules")
		rs.Content = append([]*yaml.Node{c.mark(strNode(ipv6RejectRule))}, rs.Content...)
	}

	if in.Advanced.BlockQUIC {
		rs := c.seq("rules")
		rs.Content = append([]*yaml.Node{c.mark(strNode(blockNonCNQUICRule))}, rs.Content...)
	}

	c.layer = layerManualNodes
	if err := c.addManualNodes(in.ManualNodes, in.LockedNodes); err != nil {
		return Output{}, err
	}

	c.layer = layerChains
	chainNotes := c.addProxyChains(in.ProxyChains, in.CustomRules)

	c.layer = layerCustom
	if len(in.CustomRules) > 0 {
		if err := c.addCustomRules(in.CustomRules); err != nil {
			return Output{}, err
		}
	}

	// ---- Managed fields ----
	c.layer = layerLanflow
	m := in.Managed
	port := m.MixedPort
	if port <= 0 {
		port = 7890
	}
	c.set("mixed-port", intNode(port))
	c.set("allow-lan", boolNode(m.AllowLAN))
	if m.AllowLAN {
		c.set("bind-address", strNode("*"))
	}
	mode := string(m.Mode)
	if mode == "" {
		mode = string(model.ModeRule)
	}
	c.set("mode", strNode(mode))
	level := m.LogLevel
	if level == "" {
		level = "info"
	}
	c.set("log-level", strNode(level))
	c.set("ipv6", boolNode(true)) // always: see TUNInet6Address

	prof := c.sub("profile")
	mapSet(prof, "store-selected", boolNode(true))

	tun := c.sub("tun")
	stack := m.TUNStack
	if stack == "" {
		stack = "mixed"
	}
	mapSet(tun, "enable", boolNode(m.TUN))
	mapSet(tun, "stack", strNode(stack))
	mapSet(tun, "auto-route", boolNode(true))
	mapSet(tun, "inet6-address", strSeq([]string{TUNInet6Address}))
	mapSet(tun, "auto-detect-interface", boolNode(true))
	mapSet(tun, "dns-hijack", strSeq([]string{"any:53", "tcp://any:53"}))
	mapSet(tun, "strict-route", boolNode(false))
	mapDelete(tun, "dns-mode") // only 高级 › DNS 模式 sets it (advanced.go)
	switch runtime.GOOS {
	case "darwin":
		mapSet(tun, "device", strNode(TUNDevice)) // a fixed name tells our utun from aTrust's
	case "windows":
		mapSet(tun, "device", strNode(WindowsTUNDevice))
	case "linux":
		mapSet(tun, "device", strNode(LinuxTUNDevice))
	}

	// Probe listener and group are always removed first so that a stale
	// copy in an override cannot linger.
	removeNamed(deref(mapGet(root, "listeners")), probeListenerName)
	removeNamed(deref(mapGet(root, "proxy-groups")), probeGroupName)
	if m.ProbePort > 0 {
		ls := c.seq("listeners")
		ls.Content = append(ls.Content, c.mark(mapNode(
			"name", strNode(probeListenerName),
			"type", strNode("http"),
			"listen", strNode("127.0.0.1"),
			"port", intNode(m.ProbePort),
			"proxy", strNode(probeGroupName),
		)))
		gs := c.seq("proxy-groups")
		// The core falls back to the first member when the selected node is
		// gone (an updated proxy provider): with DIRECT there, the rest of a
		// probe would leave from this machine under the node's name.
		gs.Content = append(gs.Content, c.mark(mapNode(
			"name", strNode(probeGroupName),
			"type", strNode("select"),
			"proxies", strSeq([]string{"REJECT"}),
			"include-all", boolNode(true),
			"hidden", boolNode(true),
		)))
	}

	applyCapture(c, in.Capture)
	applyAdvanced(c, in.Advanced)
	applyCoexist(c, in.Coexist, m.TUN)
	applyTailscale(c, in.Tailscale, m.TUN)
	hoistCaptureRules(c)
	c.layer = layerChains
	ownGlobal := excludeChainClones(c)
	warns := lanWarns
	for _, n := range chainNotes {
		warns = append(warns, ChainWarningPrefix+n.Error())
	}
	warns = append(warns, scrubCaptureRefs(c)...)
	warns = append(warns, captureFindProcess(c, in.Capture)...)
	c.layer = layerLanflow

	for _, k := range strippedKeys {
		mapDelete(root, k)
		delete(c.keySrc, k)
	}
	applyAdvancedPorts(c, in.Advanced, port)
	if err := resolveDanglingAliases(root); err != nil {
		return Output{}, err
	}

	out := Output{Groups: groupNames(root, true), Warnings: warns, ChainNotes: chainNotes, CustomIndex: c.customIndex()}
	if ownGlobal {
		// GLOBAL written out only to leave the chain clones out of it
		// (chains.go): not a group of the configuration's own
		out.Groups = slices.DeleteFunc(out.Groups, func(n string) bool { return n == "GLOBAL" })
	}
	if in.SkipLines {
		if len(c.root.Content) == 0 {
			out.YAML = []byte("{}\n")
		} else {
			c.root.Style = 0
			out.YAML, err = encodeDoc(c.root)
			if err != nil {
				return Output{}, err
			}
		}
	} else {
		out.YAML, out.Lines, err = c.render()
		if err != nil {
			return Output{}, err
		}
	}
	return out, nil
}

// ---- Lanflow sections ----

func dnsMissingOrDisabled(d *yaml.Node) bool {
	if d == nil || d.Kind != yaml.MappingNode || len(d.Content) == 0 {
		return true
	}
	en := deref(mapGet(d, "enable"))
	return en != nil && strings.EqualFold(strings.TrimSpace(en.Value), "false")
}

func kvMap(kv []model.KV) *yaml.Node {
	n := mapNode()
	for _, p := range kv {
		mapSet(n, p.Key, strNode(p.Value))
	}
	return n
}

func dnsNeedsBootstrap(entries []string) bool {
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		lower := strings.ToLower(s)
		if lower == "system" || strings.HasPrefix(lower, "rcode://") || strings.HasPrefix(lower, "dhcp://") || strings.HasPrefix(lower, "tailscale://") {
			continue
		}
		host := s
		if strings.Contains(s, "://") {
			u, err := url.Parse(s)
			if err != nil {
				continue
			}
			host = u.Hostname()
		} else if h, _, err := net.SplitHostPort(s); err == nil {
			host = h
		} else {
			// Strip optional #interface/group suffix in Mihomo DNS syntax.
			if i := strings.IndexByte(host, '#'); i >= 0 {
				host = host[:i]
			}
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
		}
		host = strings.Trim(host, "[]")
		if host != "" && net.ParseIP(host) == nil {
			return true
		}
	}
	return false
}

func dnsNode(d model.DNSSettings, ipv6 bool) *yaml.Node {
	mode := d.EnhancedMode
	if mode == "" {
		mode = "fake-ip"
	}
	ns := d.Nameserver
	if len(ns) == 0 {
		ns = defaultNameservers
	}
	n := mapNode(
		"enable", boolNode(true),
		"ipv6", boolNode(ipv6),
		"enhanced-mode", strNode(mode),
		"cache-algorithm", strNode("arc"),
	)
	if mode == "fake-ip" {
		mapSet(n, "fake-ip-range", strNode("198.18.0.1/16"))
		if len(d.FakeIPFilter) > 0 {
			mapSet(n, "fake-ip-filter", strSeq(d.FakeIPFilter))
		}
	}
	policyVals := make([]string, 0, len(d.Policy))
	for _, p := range d.Policy {
		policyVals = append(policyVals, p.Value)
	}
	if dnsNeedsBootstrap(ns) || dnsNeedsBootstrap(d.ProxyServerNameserver) || dnsNeedsBootstrap(d.DirectNameserver) || dnsNeedsBootstrap(policyVals) {
		mapSet(n, "default-nameserver", strSeq(DefaultBootstrapDNS))
	}
	mapSet(n, "nameserver", strSeq(ns))
	if len(d.ProxyServerNameserver) > 0 {
		mapSet(n, "proxy-server-nameserver", strSeq(d.ProxyServerNameserver))
	}
	if len(d.DirectNameserver) > 0 {
		mapSet(n, "direct-nameserver", strSeq(d.DirectNameserver))
	}
	if len(d.Policy) > 0 {
		mapSet(n, "nameserver-policy", kvMap(d.Policy))
	}
	if d.RespectRules {
		mapSet(n, "respect-rules", boolNode(true))
	}
	mapSet(n, "use-system-hosts", boolNode(d.UseSystemHosts))
	if len(d.Hosts) > 0 {
		mapSet(n, "use-hosts", boolNode(true))
	}
	return n
}

// splitPorts turns "80, 8080-8880" into ["80", "8080-8880"].
func splitPorts(s, def string) []string {
	if strings.TrimSpace(s) == "" {
		s = def
	}
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func snifferNode(s model.SnifferSettings) *yaml.Node {
	n := mapNode(
		"enable", boolNode(s.Enable),
		"override-destination", boolNode(s.OverrideDestination),
		"parse-pure-ip", boolNode(s.ParsePureIP),
	)
	sniff := mapNode()
	if s.HTTP {
		mapSet(sniff, "HTTP", mapNode("ports", strSeq(splitPorts(s.HTTPPorts, "80, 8080-8880")), "override-destination", boolNode(s.OverrideDestination)))
	}
	if s.TLS {
		mapSet(sniff, "TLS", mapNode("ports", strSeq(splitPorts(s.TLSPorts, "443, 8443"))))
	}
	if s.QUIC {
		mapSet(sniff, "QUIC", mapNode("ports", strSeq(splitPorts(s.QUICPorts, "443, 8443"))))
	}
	mapSet(n, "sniff", sniff)
	if len(s.ForceDomain) > 0 {
		mapSet(n, "force-domain", strSeq(s.ForceDomain))
	}
	if len(s.SkipDomain) > 0 {
		mapSet(n, "skip-domain", strSeq(s.SkipDomain))
	}
	if len(s.SkipDstAddress) > 0 {
		mapSet(n, "skip-dst-address", strSeq(s.SkipDstAddress))
	}
	return n
}

func applyGeo(c *composer, g model.GeoSettings) {
	if g.GeoIP == "" && g.GeoSite == "" && g.MMDB == "" && g.ASN == "" && g.Mode == "" && !g.AutoUpdate && g.IntervalHours == 0 {
		return
	}
	if g.GeoIP != "" || g.GeoSite != "" || g.MMDB != "" || g.ASN != "" {
		gx := c.sub("geox-url")
		for k, v := range map[string]string{"geoip": g.GeoIP, "geosite": g.GeoSite, "mmdb": g.MMDB, "asn": g.ASN} {
			if v != "" {
				mapSet(gx, k, strNode(v))
			}
		}
		// Deterministic key order for the four URLs.
		sortMapping(gx, []string{"geoip", "geosite", "mmdb", "asn"})
	}
	if g.Mode != "" {
		c.set("geodata-mode", boolNode(g.Mode == "dat"))
	}
	c.set("geo-auto-update", boolNode(g.AutoUpdate))
	if g.IntervalHours > 0 {
		c.set("geo-update-interval", intNode(g.IntervalHours))
	}
}

// sortMapping reorders the keys of m listed in order to the front, in that
// order, keeping everything else after them in their original order.
func sortMapping(m *yaml.Node, order []string) {
	var front, rest []*yaml.Node
	seen := map[string]bool{}
	for _, k := range order {
		if i := mapIndex(m, k); i >= 0 {
			front = append(front, m.Content[i], m.Content[i+1])
			seen[k] = true
		}
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !seen[m.Content[i].Value] {
			rest = append(rest, m.Content[i], m.Content[i+1])
		}
	}
	m.Content = append(front, rest...)
}

// ---- custom rules ----

// namesOf returns the `name` of each mapping item in a sequence.
func namesOf(seq *yaml.Node) []string {
	seq = deref(seq)
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil
	}
	var out []string
	for _, it := range seq.Content {
		if n := deref(mapGet(deref(it), "name")); n != nil && n.Kind == yaml.ScalarNode {
			out = append(out, n.Value)
		}
	}
	return out
}

// groupNames returns proxy-group names in order, optionally hiding the probe group.
func groupNames(root *yaml.Node, hideProbe bool) []string {
	names := namesOf(mapGet(root, "proxy-groups"))
	if !hideProbe {
		return names
	}
	out := names[:0:0]
	for _, n := range names {
		if n != probeGroupName {
			out = append(out, n)
		}
	}
	return out
}

func (c *composer) addCustomRules(rules []model.CustomRule) error {
	targets := map[string]bool{}
	for _, t := range builtinTargets {
		targets[t] = true
	}
	for _, n := range groupNames(c.root, true) {
		targets[n] = true
	}
	for _, n := range namesOf(mapGet(c.root, "proxies")) {
		targets[n] = true
	}
	groups := groupNames(c.root, true)

	items := make([]*yaml.Node, 0, len(rules))
	for i, r := range rules {
		typ := strings.ToUpper(strings.TrimSpace(r.Type))
		payload := strings.TrimSpace(r.Payload)
		target := strings.TrimSpace(r.Target)
		if typ == "" || payload == "" {
			return fmt.Errorf(i18n.T("自定义规则第 %d 条缺少类型或内容，请补全后再试"), i+1)
		}
		if target == "" {
			return fmt.Errorf(i18n.T("自定义规则第 %d 条「%s,%s」没有目标，请选择一个代理组、DIRECT 或 REJECT"), i+1, typ, payload)
		}
		if !targets[target] {
			hint := i18n.T("请选择一个代理组、DIRECT 或 REJECT")
			if len(groups) > 0 {
				hint += i18n.Tf("（当前订阅的代理组：%s）", strings.Join(groups, i18n.T("、")))
			}
			return fmt.Errorf(i18n.T("自定义规则第 %d 条「%s,%s」的目标「%s」不存在：%s"), i+1, typ, payload, target, hint)
		}
		line := typ + "," + payload + "," + target
		if typ == "IP-CIDR" {
			line += ",no-resolve"
		}
		items = append(items, c.mark(strNode(line)))
	}
	c.customNodes = items
	rs := c.seq("rules")
	rs.Content = append(slices.Clone(items), rs.Content...)
	return nil
}

// customIndex returns where each custom rule ended up in the final rules,
// -1 for one that is not there. Call it once nothing changes the rules any
// more: the layers after the custom rules put theirs in front, move and
// drop lines. A custom rule dropped because another layer has the very same
// line stands for the line that stayed; a line belongs to one custom rule
// only, the first (the core never gets to an identical one behind it).
func (c *composer) customIndex() []int {
	if len(c.customNodes) == 0 {
		return nil
	}
	out := make([]int, len(c.customNodes))
	at := make(map[*yaml.Node]int, len(c.customNodes)) // node -> custom rule
	for i, n := range c.customNodes {
		out[i] = -1
		at[n] = i
	}
	rs := deref(mapGet(c.root, "rules"))
	if rs == nil || rs.Kind != yaml.SequenceNode {
		return out
	}
	missing := len(out)
	taken := make(map[int]bool, len(out))
	for idx, n := range rs.Content {
		if i, ok := at[n]; ok {
			out[i], taken[idx] = idx, true
			missing--
		}
	}
	if missing == 0 {
		return out
	}
	lost := map[string][]int{} // text -> custom rules without a line, in order
	for i, n := range c.customNodes {
		if out[i] < 0 {
			lost[n.Value] = append(lost[n.Value], i)
		}
	}
	for idx, n := range rs.Content {
		n = deref(n)
		if taken[idx] || n == nil || n.Kind != yaml.ScalarNode {
			continue
		}
		if l := lost[n.Value]; len(l) > 0 {
			out[l[0]] = idx
			lost[n.Value] = l[1:]
		}
	}
	return out
}

// removeNamed deletes mapping items whose `name` equals name from seq.
func removeNamed(seq *yaml.Node, name string) {
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return
	}
	out := seq.Content[:0]
	for _, it := range seq.Content {
		if n := deref(mapGet(deref(it), "name")); n != nil && n.Value == name {
			continue
		}
		out = append(out, it)
	}
	seq.Content = out
}

// resolveDanglingAliases replaces alias nodes whose anchor is no longer in
// the tree (because an override replaced it, or its key was stripped) by a
// copy of the target. The copies are counted: nested aliases multiply, and
// a document made for that is refused (errAliasBomb) before it is expanded.
func resolveDanglingAliases(root *yaml.Node) error {
	anchors := map[*yaml.Node]bool{}
	walk(root, func(n *yaml.Node) {
		if n.Anchor != "" {
			anchors[n] = true
		}
	})
	budget := maxAliasNodes
	var fix func(n *yaml.Node) error
	fix = func(n *yaml.Node) error {
		for i, ch := range n.Content {
			if ch.Kind == yaml.AliasNode && ch.Alias != nil && !anchors[ch.Alias] {
				cp := cloneBudget(ch.Alias, &budget)
				if cp == nil {
					return errAliasBomb
				}
				cp.Anchor = ""
				n.Content[i] = cp
				if err := fix(cp); err != nil {
					return err
				}
				continue
			}
			if err := fix(ch); err != nil {
				return err
			}
		}
		return nil
	}
	return fix(root)
}

// cloneNode copies n and its descendants.
func cloneNode(n *yaml.Node) *yaml.Node {
	budget := int(^uint(0) >> 1)
	return cloneBudget(n, &budget)
}

// cloneBudget is cloneNode taking one from budget per node; nil when the
// budget runs out.
func cloneBudget(n *yaml.Node, budget *int) *yaml.Node {
	if n == nil {
		return nil
	}
	if *budget--; *budget < 0 {
		return nil
	}
	cp := *n
	cp.Content = make([]*yaml.Node, len(n.Content))
	for i, ch := range n.Content {
		if ch == nil {
			continue
		}
		if cp.Content[i] = cloneBudget(ch, budget); cp.Content[i] == nil {
			return nil
		}
	}
	return &cp
}

// ---- rendering ----

// render encodes the document key by key so each top-level key (and each
// rule) can be attributed to its layer.
func (c *composer) render() ([]byte, []model.RuntimeLine, error) {
	root := c.root
	if len(root.Content) == 0 {
		return []byte("{}\n"), []model.RuntimeLine{{Text: "{}", Source: layerLanflow}}, nil
	}
	var sb strings.Builder
	var lines []model.RuntimeLine
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		single := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{k, v}}
		text, err := encodeDoc(single)
		if err != nil {
			return nil, nil, err
		}
		sb.Write(text)
		src := c.keySrc[k.Value]
		if src == "" {
			src = layerSub
		}
		ls := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
		if deref(v).Kind == yaml.SequenceNode {
			lines = append(lines, c.seqLines(ls, deref(v), src)...)
			continue
		}
		for j, l := range ls {
			rl := model.RuntimeLine{Text: l}
			if j == 0 {
				rl.Source = src
			}
			lines = append(lines, rl)
		}
	}
	return []byte(sb.String()), lines, nil
}

// seqLines attributes each item of a top-level sequence (rules, proxies,
// proxy-groups, listeners...). ls is the encoded text of the single-key
// document, whose first line is the key.
func (c *composer) seqLines(ls []string, seq *yaml.Node, keySrc string) []model.RuntimeLine {
	out := make([]model.RuntimeLine, 0, len(ls))
	out = append(out, model.RuntimeLine{Text: ls[0], Source: keySrc})
	if len(ls) < 2 {
		return out
	}
	prefix := ls[1][:len(ls[1])-len(strings.TrimLeft(ls[1], " "))] + "- "
	starts := 0
	for _, l := range ls[1:] {
		if strings.HasPrefix(l, prefix) {
			starts++
		}
	}
	if starts != len(seq.Content) {
		// Unexpected layout (e.g. flow style); fall back to per-key attribution.
		for _, l := range ls[1:] {
			out = append(out, model.RuntimeLine{Text: l})
		}
		return out
	}
	idx := -1
	for _, l := range ls[1:] {
		rl := model.RuntimeLine{Text: l}
		if strings.HasPrefix(l, prefix) {
			idx++
			src := c.nodeSrc[seq.Content[idx]]
			if src == "" {
				src = layerSub
			}
			rl.Source = src
		}
		out = append(out, rl)
	}
	return out
}
