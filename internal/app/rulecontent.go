package app

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/net/idna"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

// The core compares a rule's content with the connection as it is: it
// lowercases domains but neither drops a leading "*." or a trailing dot nor
// turns 例子.中国 into punycode, so such a rule loads and never matches
// (mihomo rules/common). What the user saves or imports from a file is
// therefore written the way the core compares it, or refused.

// NormalizeCustomRule checks a rule the user made and returns it with its
// content as the core compares it. The error is for the user and says how to
// fix the rule; the rule dialog shows it as is. Rules that are stored already
// and those configuration sync or a data pack brings only go through
// validateCustomRule.
func NormalizeCustomRule(r model.CustomRule) (model.CustomRule, error) {
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Payload = strings.TrimSpace(r.Payload)
	r.Target = strings.TrimSpace(r.Target)
	if r.Payload == "" {
		return r, errors.New(i18n.T("请填写规则内容"))
	}
	if r.Target == "" {
		return r, errors.New(i18n.T("请选择走向"))
	}
	var p string
	var err error
	switch r.Type {
	case "DOMAIN-SUFFIX":
		p, err = suffixContent(r.Payload)
	case "DOMAIN":
		p, err = domainContent(r.Payload)
	case "DOMAIN-KEYWORD":
		p, err = keywordContent(r.Payload)
	case "IP-CIDR":
		p, err = cidrContent(r.Payload)
	case "PROCESS-NAME":
		p = r.Payload
		if strings.ContainsAny(p, ", \t\r\n") {
			err = errors.New(i18n.T("进程名不能包含空格或逗号"))
		}
	default:
		err = fmt.Errorf(i18n.T("不支持的规则类型「%s」"), r.Type)
	}
	if err != nil {
		return r, err
	}
	r.Payload = p
	return r, nil
}

// CoreRulePayload is the content of a stored rule as the core reads and
// reports it. When it differs from what NormalizeCustomRule makes of the
// rule, the core never matches the rule as it is stored.
func CoreRulePayload(r model.CustomRule) string {
	p := strings.TrimSpace(r.Payload)
	switch r.Type {
	case "DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD":
		return strings.ToLower(p)
	case "IP-CIDR":
		if n, err := netip.ParsePrefix(p); err == nil {
			return n.String()
		}
	}
	return p
}

// foldWidth replaces the characters a Chinese input method types for the
// ASCII ones that matter in a domain: the full stops and the wildcards.
func foldWidth(d string) string {
	return strings.Map(func(c rune) rune {
		switch c {
		case '。', '．', '｡':
			return '.'
		case '＊':
			return '*'
		case '＋':
			return '+'
		}
		return c
	}, d)
}

// trimWildcard drops one leading "*.", "+." or ".", the ways other tools
// write "this domain and its subdomains".
func trimWildcard(d string) string {
	for _, pre := range []string{"*.", "+.", "."} {
		if s, ok := strings.CutPrefix(d, pre); ok {
			return s
		}
	}
	return d
}

func suffixContent(p string) (string, error) {
	d := trimWildcard(foldWidth(p))
	if strings.ContainsAny(d, "*+") {
		return "", errors.New(i18n.T("域名后缀已包含所有子域名，不支持通配符 * 和 +，请只写域名，例如 example.com"))
	}
	return ruleDomain(d)
}

func domainContent(p string) (string, error) {
	d := foldWidth(p)
	if strings.ContainsAny(d, "*+") {
		if base, err := asciiDomain(trimWildcard(d)); err == nil {
			if err := notIP(base); err != nil {
				return "", err
			}
			return "", errors.New(i18n.Tf("完整域名不支持通配符。要匹配它的所有子域名，请把类型改为「域名后缀」，内容写 %s", base))
		}
		return "", errors.New(i18n.T("完整域名不支持通配符 * 和 +。请写完整的域名，或把类型改为「域名后缀」，内容写 example.com 这样的域名"))
	}
	return ruleDomain(d)
}

func ruleDomain(d string) (string, error) {
	a, err := asciiDomain(d)
	if err != nil {
		if err := notIP(d); err != nil { // IPv6, or a range
			return "", err
		}
		return "", errors.New(i18n.T("域名格式不正确，例如 example.com（不含协议、端口和路径）"))
	}
	return a, notIP(a)
}

// notIP refuses an IP address or range as the content of a domain rule: a
// connection to an address has no domain to compare.
func notIP(d string) error {
	p, err := cidrContent(trimBrackets(d))
	if err != nil {
		return nil
	}
	return errors.New(i18n.Tf("域名规则不会命中 IP 地址，请把类型改为「IP 段」，内容写 %s", p))
}

func keywordContent(p string) (string, error) {
	if strings.ContainsAny(p, ", \t\r\n") {
		return "", errors.New(i18n.T("关键字不能包含空格或逗号"))
	}
	if !isASCII(p) {
		return "", errors.New(i18n.T("关键字含有中文等非英文字符时不会命中任何域名，请改用英文关键字；中文域名请把类型改为「域名后缀」"))
	}
	p = strings.ToLower(p)
	for _, c := range []byte(p) {
		if !hostByte(c) && c != '.' {
			return "", errors.New(i18n.T("关键字只能包含字母、数字、点、连字符和下划线，请只写关键字，不要带通配符、协议、端口或路径，例如 google"))
		}
	}
	return p, nil
}

// hostByte reports whether c may be in a label of a lowercase host name.
func hostByte(c byte) bool {
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_'
}

// cidrContent keeps the host bits (192.168.1.5/24): the core does, and
// ignores them when it matches.
func cidrContent(p string) (string, error) {
	if !strings.Contains(p, "/") {
		a, err := netip.ParseAddr(p)
		if err != nil || a.Zone() != "" {
			return "", errors.New(i18n.T("IP 段格式不正确，例如 192.168.0.0/16（单个 IP 可写成 1.2.3.4/32）"))
		}
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()).String(), nil
	}
	n, err := netip.ParsePrefix(p)
	if err != nil {
		return "", errors.New(i18n.T("IP 段格式不正确，例如 192.168.0.0/16 或 2001:db8::/32"))
	}
	if a := n.Addr(); a.Is4In6() {
		// The core compares the unmapped address of a connection.
		if n.Bits() < 96 {
			return "", errors.New(i18n.Tf("IPv4 映射地址的前缀长度不能小于 96，请直接写 IPv4 段，例如 %s/32", a.Unmap().String()))
		}
		n = netip.PrefixFrom(a.Unmap(), n.Bits()-96)
	}
	return n.String(), nil
}

// lookupDomain converts domains the way browsers do before they connect. It
// is less strict than idna.Lookup about ASCII names, as real host names are:
// my_host, r3---sn-x.googlevideo.com.
var lookupDomain = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.Transitional(false),
	idna.StrictDomainName(false), idna.CheckHyphens(false))

var errDomain = errors.New("invalid domain")

// asciiDomain returns d as it is on the wire: punycode, in lowercase, without
// the trailing dot.
func asciiDomain(d string) (string, error) {
	d = foldWidth(d)
	if !isASCII(d) {
		var err error
		if d, err = lookupDomain.ToASCII(d); err != nil {
			return "", err
		}
	}
	d = strings.ToLower(strings.TrimSuffix(d, "."))
	if len(d) > 253 {
		return "", errDomain
	}
	for l := range strings.SplitSeq(d, ".") {
		if l == "" || len(l) > 63 {
			return "", errDomain
		}
		for _, c := range []byte(l) {
			if !hostByte(c) {
				return "", errDomain
			}
		}
	}
	return d, nil
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// canonicalHost returns a host as asciiDomain does, or an IP address (in
// brackets or not) in its shortest form, IPv4-mapped ones as IPv4.
func canonicalHost(h string) (string, error) {
	if a, err := netip.ParseAddr(trimBrackets(h)); err == nil {
		return a.Unmap().WithZone("").String(), nil
	}
	return asciiDomain(h)
}

// hostKey is canonicalHost for comparing: a host it cannot read stays as it
// is, in lowercase.
func hostKey(h string) string {
	if c, err := canonicalHost(h); err == nil {
		return c
	}
	return strings.ToLower(h)
}

func trimBrackets(h string) string {
	if s, ok := strings.CutPrefix(h, "["); ok {
		if s, ok = strings.CutSuffix(s, "]"); ok {
			return s
		}
	}
	return h
}
