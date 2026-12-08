package conns

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// rows returns src filtered by the search and in the table's order. The
// result is kept until the lists, the tab, the search or the order
// change, so a build for anything else does not filter and sort again.
func (p *Page) rows(src []model.Connection) []model.Connection {
	sc := &p.sorted
	q := strings.ToLower(strings.TrimSpace(p.query))
	if sc.ok && sc.gen == p.gen && sc.tab == p.tab && sc.proto == p.proto && sc.query == q && sc.sort == p.sort {
		return sc.rows
	}
	rows := sortRows(p.filter(src), p.sort)
	sc.ok, sc.gen, sc.tab, sc.proto, sc.query, sc.sort, sc.rows = true, p.gen, p.tab, p.proto, q, p.sort, rows
	return rows
}

func (p *Page) filter(src []model.Connection) []model.Connection {
	q := strings.ToLower(strings.TrimSpace(p.query))
	matchProto := func(cn model.Connection) bool {
		switch p.proto {
		case 1:
			return strings.EqualFold(cn.Network, "tcp")
		case 2:
			return strings.EqualFold(cn.Network, "udp")
		default:
			return true
		}
	}
	out := make([]model.Connection, 0, len(src))
	if q == "" {
		p.hay = nil
		if p.proto == 0 {
			return append(out, src...)
		}
		for _, cn := range src {
			if matchProto(cn) {
				out = append(out, cn)
			}
		}
		return out
	}
	// The search texts of the connections still listed carry over; those
	// of closed-and-gone connections are dropped.
	old := p.hay
	p.hay = make(map[string]hayText, len(src))
	for _, cn := range src {
		if !matchProto(cn) {
			continue
		}
		h, ok := p.hay[cn.ID]
		if !ok || !h.of(cn) {
			if h, ok = old[cn.ID]; !ok || !h.of(cn) {
				h = hayText{host: cn.Host, process: cn.Process, processPath: cn.ProcessPath, chains: len(cn.Chains), retChains: len(cn.CaptureReturnChains), text: strings.ToLower(haystack(cn))}
			}
			p.hay[cn.ID] = h
		}
		if strings.Contains(h.text, q) {
			out = append(out, cn)
		}
	}
	return out
}

// exportCSV asks for a destination path and writes the given connections as a
// UTF-8 CSV file off the UI thread.
func (p *Page) exportCSV(rows []model.Connection) {
	e := p.e
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       i18n.T("导出连接列表"),
			DefaultPath: "lanflow-connections.csv",
		})
		if err != nil || path == "" {
			return
		}
		var buf bytes.Buffer
		buf.WriteString("\xef\xbb\xbf") // UTF-8 BOM for Excel compatibility
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"ID", "Host", "DstIP", "Network", "Inbound", "Process", "Rule", "RulePayload", "Chain", "Upload", "Download", "Start"})
		for _, cn := range rows {
			_ = w.Write([]string{
				cn.ID,
				csvCell(cn.Host),
				cn.DstIP,
				cn.Network,
				cn.Type,
				csvCell(cn.Process),
				csvCell(cn.Rule),
				csvCell(cn.RulePayload),
				csvCell(chain(cn)),
				strconv.FormatInt(cn.Upload, 10),
				strconv.FormatInt(cn.Download, 10),
				cn.Start.Format(time.RFC3339),
			})
		}
		w.Flush()
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			e.Toast(err.Error(), true)
			return
		}
		e.Toast(i18n.Tn(len(rows), "已导出 %d 条连接", len(rows)), false)
	}()
}

// csvCell keeps a spreadsheet from reading a value as a formula: a cell
// that starts with = + - @ or a control character gets a leading quote.
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// hayText is a connection's cached search text, with the fields that may
// still change during its life (the process found late, the chain
// resolved), to tell when it is out of date.
type hayText struct {
	host, process, processPath string
	chains                     int
	retChains                  int
	text                       string
}

func (h hayText) of(cn model.Connection) bool {
	return h.host == cn.Host && h.process == cn.Process && h.processPath == cn.ProcessPath && h.chains == len(cn.Chains) && h.retChains == len(cn.CaptureReturnChains)
}

// appBundleName returns the outermost macOS .app bundle name from a process
// path (e.g. "/Applications/Antigravity.app/Contents/.../language_server" ->
// "Antigravity"), or "" when path is not inside an .app bundle.
func appBundleName(path string) string {
	for _, seg := range strings.Split(path, "/") {
		if strings.HasSuffix(seg, ".app") && len(seg) > 4 {
			return strings.TrimSuffix(seg, ".app")
		}
	}
	return ""
}

// processDisplayName formats the process column: for helper binaries inside a
// macOS .app bundle, lead with the owning app name so it is immediately
// recognizable and highlights when searching by app name.
func processDisplayName(cn model.Connection) string {
	if cn.IsInner() {
		return i18n.T("链路前置")
	}
	if cn.Process == "" {
		return "—"
	}
	if app := appBundleName(cn.ProcessPath); app != "" && !strings.EqualFold(app, cn.Process) {
		return app + " · " + cn.Process
	}
	return cn.Process
}

// haystack is the text the search matches: host, process (and its path /
// owning .app bundle), rule with its payload, chain, destination IP and
// source, so a topology node's label (topology_graph.go) finds its connections.
func haystack(cn model.Connection) string {
	src := cn.SourceIP
	if cn.SourcePort != "" {
		src += ":" + cn.SourcePort
	}
	return cn.Host + " " + cn.Process + " " + cn.ProcessPath + " " + ruleName(cn) + " " + cn.RulePayload + " " + chain(cn) + " " + cn.DstIP + " " + src
}

// sortRows returns rows in the order s asks for, newest first among
// equals. Each row's key is taken once, not per comparison (the rule's
// name and the chain are built strings), and the rows are moved once.
func sortRows(rows []model.Connection, s ui.SortOrder) []model.Connection {
	type key struct {
		i     int
		text  string
		num   int64
		start time.Time
	}
	now := time.Now()
	keys := make([]key, len(rows))
	for i := range rows {
		cn := &rows[i]
		k := key{i: i, start: cn.Start}
		switch s.Column {
		case "host":
			k.text = cn.Host
		case "process":
			k.text = processDisplayName(*cn)
		case "rule":
			k.text = ruleName(*cn)
		case "chain":
			k.text = chain(*cn)
		case "up":
			k.num = cn.UpSpeed
		case "total":
			k.num = cn.Download
		case "dur":
			// One clock reading for all rows, so that two connections
			// started together compare equal.
			k.num = int64(durationAt(*cn, now))
		default: // "down"
			k.num = cn.DownSpeed
		}
		keys[i] = k
	}
	slices.SortStableFunc(keys, func(a, b key) int {
		d := cmp.Or(cmp.Compare(a.text, b.text), cmp.Compare(a.num, b.num))
		if s.Descending {
			d = -d
		}
		return cmp.Or(d, b.start.Compare(a.start)) // newest first on ties
	})
	out := make([]model.Connection, len(rows))
	for i, k := range keys {
		out[i] = rows[k.i]
	}
	return out
}

func find(rows []model.Connection, id string) (model.Connection, bool) {
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return model.Connection{}, false
}

func duration(cn model.Connection) time.Duration { return durationAt(cn, time.Now()) }

// durationAt is how long cn has lasted at now, or lasted if it is closed.
func durationAt(cn model.Connection, now time.Time) time.Duration {
	end := now
	if !cn.ClosedAt.IsZero() {
		end = cn.ClosedAt
	}
	if cn.Start.IsZero() {
		return 0
	}
	return end.Sub(cn.Start)
}

// ruleName shows the rule as Mihomo's config spells it (DomainSuffix → DOMAIN-SUFFIX).
func ruleName(cn model.Connection) string {
	switch cn.Rule {
	case "":
		return "—"
	case "Match":
		return "MATCH"
	case "Domain":
		return "DOMAIN"
	case "DomainSuffix":
		return "DOMAIN-SUFFIX"
	case "DomainKeyword":
		return "DOMAIN-KEYWORD"
	case "DomainRegex":
		return "DOMAIN-REGEX"
	case "GeoSite":
		return "GEO-SITE"
	case "GeoIP":
		return "GEO-IP"
	case "IPCIDR":
		return "IPCIDR"
	case "IPCIDR6":
		return "IPCIDR6"
	case "RuleSet":
		return "RULE-SET"
	case "ProcessName":
		return "PROCESS-NAME"
	case "ProcessPath":
		return "PROCESS-PATH"
	case "DstPort":
		return "DST-PORT"
	case "SrcPort":
		return "SRC-PORT"
	case "SrcIPCIDR":
		return "SRC-IPCIDR"
	}
	var b strings.Builder
	for i, r := range cn.Rule {
		if i > 0 && r >= 'A' && r <= 'Z' {
			prev := rune(cn.Rule[i-1])
			if prev < 'A' || prev > 'Z' {
				b.WriteByte('-')
			}
		}
		b.WriteRune(r)
	}
	return strings.ToUpper(b.String())
}

// foldCaptureConns drops the return legs of HTTPS decryption
// (lanflow-mitm-up): their outbound chains are folded onto the
// client-to-agent connections (docs/capture.md §9).
func foldCaptureConns(conns []model.Connection) []model.Connection {
	hasRet := false
	for _, cn := range conns {
		if cn.CaptureReturn {
			hasRet = true
			break
		}
	}
	if !hasRet {
		return conns
	}
	out := make([]model.Connection, 0, len(conns))
	for _, cn := range conns {
		if !cn.CaptureReturn {
			out = append(out, cn)
		}
	}
	return out
}

// displayChains names the nodes a chain generates (profile.ChainClonePrefix)
// by the nodes they clone, in copies; conns itself is left as it is (the
// service's client may hold it).
func displayChains(conns []model.Connection, chains []model.ProxyChain) []model.Connection {
	if len(chains) == 0 {
		return conns
	}
	var out []model.Connection
	mapNames := func(src []string) []string {
		names := make([]string, len(src))
		for j, n := range src {
			names[j] = profile.DisplayName(n, chains)
		}
		return names
	}
	for i, cn := range conns {
		c1 := slices.ContainsFunc(cn.Chains, profile.IsChainClone)
		c2 := slices.ContainsFunc(cn.CaptureReturnChains, profile.IsChainClone)
		if !c1 && !c2 {
			continue
		}
		if out == nil {
			out = slices.Clone(conns)
		}
		if c1 {
			out[i].Chains = mapNames(cn.Chains)
		}
		if c2 {
			out[i].CaptureReturnChains = mapNames(cn.CaptureReturnChains)
		}
	}
	if out == nil {
		return conns
	}
	return out
}

func chain(cn model.Connection) string {
	if cn.CaptureLeg && !cn.CaptureReturn {
		if len(cn.CaptureReturnChains) > 0 {
			return i18n.Tf("已解密 · 回流经 %s", strings.Join(cn.CaptureReturnChains, " › "))
		}
		return i18n.T("已解密")
	}
	if len(cn.Chains) == 0 {
		return "—"
	}
	return strings.Join(cn.Chains, " › ")
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		return h[:i]
	}
	if strings.HasPrefix(h, "[") {
		if j := strings.Index(h, "]"); j > 0 {
			return h[1:j]
		}
	}
	return h
}

// isIP reports whether h, a host without its port, is an IP address
// (bracketed or not) rather than a name: "db.de" and "cafe.be" are names.
func isIP(h string) bool {
	_, err := netip.ParseAddr(strings.Trim(h, "[]"))
	return err == nil
}

// processTip is the 进程 cell's tooltip: the name with the full path.
func processTip(cn model.Connection) string {
	if cn.IsInner() {
		return i18n.T("链式代理的前置跳：澜流与内核为下一跳建立的连接，流量已计入它所服务的连接")
	}
	if cn.ProcessPath == "" {
		return cn.Process
	}
	return cn.Process + "\n" + cn.ProcessPath
}

// ruleTip is the 规则 cell's tooltip: the rule with its payload.
func ruleTip(cn model.Connection) string {
	if cn.RulePayload == "" {
		return ruleName(cn)
	}
	return ruleName(cn) + " " + cn.RulePayload
}
