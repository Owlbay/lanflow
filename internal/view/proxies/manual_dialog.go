package proxies

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
	"lanflow/internal/view/env"
)

type protoOption struct {
	typ         string
	label       string
	defaultPort string
}

var protoOptions = []protoOption{
	{typ: model.ProxyTypeSOCKS5, label: "SOCKS5", defaultPort: "1080"},
	{typ: model.ProxyTypeHTTP, label: "HTTP", defaultPort: "8080"},
	{typ: model.ProxyTypeSS, label: "Shadowsocks", defaultPort: "8388"},
	{typ: model.ProxyTypeVMess, label: "VMess", defaultPort: "443"},
	{typ: model.ProxyTypeVLESS, label: "VLESS", defaultPort: "443"},
	{typ: model.ProxyTypeTrojan, label: "Trojan", defaultPort: "443"},
	{typ: model.ProxyTypeTrojanGo, label: "Trojan Go", defaultPort: "443"},
	{typ: model.ProxyTypeHysteria2, label: "Hysteria2", defaultPort: "443"},
	{typ: model.ProxyTypeHysteria, label: "Hysteria", defaultPort: "443"},
	{typ: model.ProxyTypeTUIC, label: "TUIC", defaultPort: "443"},
	{typ: model.ProxyTypeAnyTLS, label: "AnyTLS", defaultPort: "443"},
}

// protoItems are the choices of the form's first row.
var protoItems = func() []env.PickItem {
	out := make([]env.PickItem, len(protoOptions))
	for i, o := range protoOptions {
		out[i] = env.PickItem{Value: o.typ, Label: o.label}
	}
	return out
}()

var (
	networkOptions     = []string{"tcp", "ws", "grpc"}
	congestionOptions  = []string{"bbr", "cubic", "reno"}
	udpRelayOptions    = []string{"native", "quic"}
	hysteriaProtoOpts  = []string{"udp", "wechat-video", "faketcp"}
	ssOptsMethodChoice = []string{"aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305"}
)

// fieldError is what is wrong with one row of a form, which shows it until its
// value changes (env.RowInputOptions). An error that no row answers for goes
// over the form's buttons instead.
type fieldError struct {
	field string // the row's key, "" for none
	msg   string
}

// of is what is wrong with the row of key, "" for nothing.
func (e fieldError) of(key string) string {
	if e.field == key {
		return e.msg
	}
	return ""
}

type manualNodeDialog struct {
	bad     fieldError
	open    bool
	session int
	saving  bool
	err     string
	orig    *manualNodeDialog     // fields as the dialog opened
	node    *model.ManualNode     // the node it opened on, as it is stored
	left    *map[string]protoLeft // the protocols looked at before, by type; a pointer has fields compare

	id     string
	typ    string
	name   string
	server string
	port   string
	udp    bool

	username string
	password string
	uuid     string
	token    string
	authStr  string

	cipher  string
	alterID string

	flow           string
	packetEncoding string

	tls               bool
	sni               string
	skipCertVerify    bool
	clientFingerprint string
	alpn              string
	realityPublicKey  string
	realityShortID    string

	network         string
	wsPath          string
	wsHost          string
	grpcServiceName string

	plugin     string
	pluginMode string
	pluginHost string

	ssOptsEnabled  bool
	ssOptsMethod   string
	ssOptsPassword string

	hyProtocol   string
	ports        string
	up           string
	down         string
	obfs         string
	obfsPassword string

	congestion   string
	udpRelayMode string
	reduceRTT    bool
	disableSNI   bool

	idleCheck   string
	idleTimeout string
	minIdle     string

	tfo  bool
	smux bool

	advanced bool
}

func protoOptionForType(typ string) protoOption {
	for _, o := range protoOptions {
		if o.typ == typ {
			return o
		}
	}
	return protoOptions[0]
}

func defaultManualNodeForType(typ string) model.ManualNode {
	opt := protoOptionForType(typ)
	port, _ := strconv.Atoi(opt.defaultPort)
	n := model.ManualNode{
		Type: opt.typ,
		Port: port,
	}
	switch opt.typ {
	case model.ProxyTypeSOCKS5:
		n.UDP = true
	case model.ProxyTypeSS:
		n.Cipher = "aes-128-gcm"
		n.UDP = true
	case model.ProxyTypeVMess:
		n.Cipher = "auto"
		n.UDP = true
	case model.ProxyTypeVLESS:
		n.TLS = true
		n.UDP = true
	case model.ProxyTypeTrojan, model.ProxyTypeTrojanGo:
		n.TLS = true
		n.UDP = true
	case model.ProxyTypeAnyTLS:
		n.TLS = true
		n.UDP = true
	}
	return n
}

func (p *Page) openAddManualNodeOfType(typ string) {
	p.openManualNode(defaultManualNodeForType(typ))
}

func (p *Page) importManualNodeFromClipboard(c *ui.Context) {
	node, err := profile.ParseManualNodeClipboard(c.ReadClipboard())
	if err != nil {
		switch {
		case errors.Is(err, profile.ErrClipboardEmpty):
			err = env.Explained(i18n.T("剪贴板为空"))
		case errors.Is(err, profile.ErrUnsupportedNodeFormat):
			err = env.Explained(i18n.T("剪贴板中没有可识别的节点信息"))
		}
		p.e.Failed(i18n.T("节点没有导入"), err) // from a menu: there is no field to say it under
		return
	}
	p.openManualNode(node)
}

func (p *Page) addNodeMenu(c *ui.Context, m *ui.Menu) {
	if env.Item(m, i18n.T("从剪贴板导入")).Chosen() {
		p.importManualNodeFromClipboard(c)
	}
	if env.Item(m, i18n.T("手动填写…")).Chosen() {
		p.addManualNode()
	}
}

// addManualNode opens the form for a new node, whose first row is the protocol.
func (p *Page) addManualNode() { p.openAddManualNodeOfType(protoOptions[0].typ) }

func (p *Page) openManualNode(n model.ManualNode) {
	// a node on its way out stays out: saving it would bring it back
	if p.e.Undoing(manualUndoKey(n.ID)) {
		return
	}
	if n.Type == "" {
		n.Type = model.ProxyTypeSOCKS5
	}
	opt := protoOptionForType(n.Type)
	if n.Port <= 0 {
		n.Port, _ = strconv.Atoi(opt.defaultPort)
	}
	network := n.Network
	if network == "" {
		network = "tcp"
	}
	hyProto := n.Protocol
	if hyProto == "" {
		hyProto = "udp"
	}
	congestion := n.CongestionController
	if congestion == "" && n.ID == "" { // a stored node leaves it to the core
		congestion = "bbr"
	}
	udpRelay := n.UDPRelayMode
	if udpRelay == "" {
		udpRelay = "native"
	}
	ssMethod := n.SSOptsMethod
	if ssMethod == "" {
		ssMethod = "aes-128-gcm"
	}
	cipher := n.Cipher
	if cipher == "" {
		switch n.Type {
		case model.ProxyTypeSS:
			cipher = "aes-128-gcm"
		case model.ProxyTypeVMess:
			cipher = "auto"
		}
	}
	idleCheck := ""
	if n.IdleSessionCheckInterval > 0 {
		idleCheck = strconv.Itoa(n.IdleSessionCheckInterval)
	}
	idleTimeout := ""
	if n.IdleSessionTimeout > 0 {
		idleTimeout = strconv.Itoa(n.IdleSessionTimeout)
	}
	minIdle := ""
	if n.MinIdleSession > 0 {
		minIdle = strconv.Itoa(n.MinIdleSession)
	}
	alterID := ""
	if n.AlterID > 0 {
		alterID = strconv.Itoa(n.AlterID)
	}
	advanced := false
	switch opt.typ {
	case model.ProxyTypeSS:
		advanced = n.Plugin != ""
	case model.ProxyTypeVLESS:
		advanced = n.RealityPublicKey != "" || n.RealityShortID != ""
	case model.ProxyTypeHysteria2:
		advanced = n.Up != "" || n.Down != "" || n.Obfs != "" || n.ObfsPassword != "" || len(n.ALPN) > 0
	case model.ProxyTypeAnyTLS:
		advanced = len(n.ALPN) > 0 || n.IdleSessionCheckInterval > 0 || n.IdleSessionTimeout > 0 || n.MinIdleSession > 0
	}
	p.manual = manualNodeDialog{
		open:              true,
		session:           p.manual.session + 1,
		node:              &n,
		left:              &map[string]protoLeft{},
		id:                n.ID,
		typ:               opt.typ,
		name:              n.Name,
		server:            n.Server,
		port:              strconv.Itoa(n.Port),
		udp:               n.UDP,
		username:          n.Username,
		password:          n.Password,
		uuid:              n.UUID,
		token:             n.Token,
		authStr:           n.AuthStr,
		cipher:            cipher,
		alterID:           alterID,
		flow:              n.Flow,
		packetEncoding:    n.PacketEncoding,
		tls:               n.TLS,
		sni:               n.SNI,
		skipCertVerify:    n.SkipCertVerify,
		clientFingerprint: n.ClientFingerprint,
		alpn:              strings.Join(n.ALPN, ", "),
		realityPublicKey:  n.RealityPublicKey,
		realityShortID:    n.RealityShortID,
		network:           network,
		wsPath:            n.WSPath,
		wsHost:            n.WSHost,
		grpcServiceName:   n.GRPCServiceName,
		plugin:            n.Plugin,
		pluginMode:        n.PluginMode,
		pluginHost:        n.PluginHost,
		ssOptsEnabled:     n.SSOptsEnabled,
		ssOptsMethod:      ssMethod,
		ssOptsPassword:    n.SSOptsPassword,
		hyProtocol:        hyProto,
		ports:             n.Ports,
		up:                n.Up,
		down:              n.Down,
		obfs:              n.Obfs,
		obfsPassword:      n.ObfsPassword,
		congestion:        congestion,
		udpRelayMode:      udpRelay,
		reduceRTT:         n.ReduceRTT,
		disableSNI:        n.DisableSNI,
		idleCheck:         idleCheck,
		idleTimeout:       idleTimeout,
		minIdle:           minIdle,
		tfo:               n.TFO,
		smux:              n.Smux,
		advanced:          advanced,
	}
	orig := p.manual.fields()
	p.manual.orig = &orig
}

// fields is d without what is not the node's: what remains tells whether
// the user changed anything.
func (d manualNodeDialog) fields() manualNodeDialog {
	d.open, d.saving, d.advanced = false, false, false
	d.session, d.err, d.orig, d.node, d.left = 0, "", nil, nil, nil
	d.bad = fieldError{}
	return d
}

// manualUndoKey names a manual node whose deletion can be taken back.
func manualUndoKey(id string) string { return "node:" + id }

// deleteManualNode deletes a node once its notification is gone. Until then
// the page leaves out what Env.Undoing(manualUndoKey(id)) names.
func (p *Page) deleteManualNode(id, name string) {
	p.e.Undoable(env.Undo{
		Key:    manualUndoKey(id),
		Title:  i18n.Tf("已删除「%s」", name),
		Commit: func() error { return p.e.API.DeleteManualNode(id) },
	})
}

// protoLeft is what the form had of a protocol as another one was chosen, in
// the fields that start as the protocol does.
type protoLeft struct {
	port, cipher     string
	congestion       string
	udp, tls, ssOpts bool
}

// applyProtoSwitch goes on to the protocol opt: as it was left, if the form had
// it before, so that one chosen by mistake costs nothing, or as it starts.
func (d *manualNodeDialog) applyProtoSwitch(opt protoOption) {
	if opt.typ == d.typ {
		return
	}
	left := *d.left
	left[d.typ] = protoLeft{port: d.port, cipher: d.cipher, congestion: d.congestion, udp: d.udp, tls: d.tls, ssOpts: d.ssOptsEnabled}
	ownPort := d.port != "" && d.port != protoOptionForType(d.typ).defaultPort
	d.typ = opt.typ
	d.err, d.bad = "", fieldError{}
	was, back := left[opt.typ]
	if !back {
		was.port = opt.defaultPort
	}
	if !ownPort {
		d.port = was.port
	}
	if back {
		d.cipher, d.congestion = was.cipher, was.congestion
		d.udp, d.tls, d.ssOptsEnabled = was.udp, was.tls, was.ssOpts
		return
	}
	switch opt.typ {
	case model.ProxyTypeSS:
		if d.cipher == "" || d.cipher == "auto" {
			d.cipher = "aes-128-gcm"
		}
		d.udp = true
	case model.ProxyTypeVMess:
		if d.cipher == "" || d.cipher == "aes-128-gcm" {
			d.cipher = "auto"
		}
		d.udp = true
	case model.ProxyTypeVLESS:
		d.tls = true
		d.udp = true
	case model.ProxyTypeTrojan:
		d.udp = true
	case model.ProxyTypeTrojanGo:
		d.udp = true
		d.ssOptsEnabled = true
	case model.ProxyTypeTUIC:
		if d.congestion == "" {
			d.congestion = "bbr"
		}
	case model.ProxyTypeAnyTLS:
		d.udp = true
	}
	if d.id == "" { // a new node starts as its protocol does, whichever came before
		def := defaultManualNodeForType(opt.typ)
		d.udp, d.tls, d.ssOptsEnabled = def.UDP, def.TLS, def.SSOptsEnabled
	} else if opt.typ != model.ProxyTypeTrojanGo {
		d.ssOptsEnabled = false // no other form shows it, and trojan would have it still
	}
}

func (p *Page) manualDialogView(c *ui.Context) {
	d := &p.manual
	if !d.open {
		return
	}
	title := i18n.T("添加节点")
	if d.id != "" {
		title = i18n.T("编辑节点")
	}
	env.Dialog(c.Key("manual-node"), &d.open, env.DialogOptions{
		Title: title,
		OK: &env.Btn{Label: i18n.T("保存"), Busy: d.saving, OnClick: p.saveManualNode,
			Disabled: strings.TrimSpace(d.name) == "" || strings.TrimSpace(d.server) == ""},
		Enter:   true,
		Err:     d.err,
		Unsaved: d.orig != nil && d.fields() != *d.orig,
	}, func() {
		ui.Column(c.Key(d.session)).Gap(12).Children(func() {
			var about env.RowGroupOptions
			if d.typ == model.ProxyTypeTrojanGo {
				about.Note = i18n.T("不支持 Trojan Go 原生 mux。")
			}
			env.RowGroup(c.Key("node"), func() {
				typ := d.typ
				if env.RowChoice(c, env.RowChoiceOptions{Label: i18n.T("协议"), Value: protoOptionForType(typ).label,
					Pick: &env.PickOptions{Title: i18n.T("协议"), Items: protoItems, Value: &typ}}).Changed() {
					d.applyProtoSwitch(protoOptionForType(typ))
					c.Invalidate() // its row is drawn already
				}
				d.text(c, "name", i18n.T("节点名称"), "", &d.name)
			}, about)
			env.RowGroup(c.Key("server"), func() {
				d.code(c, "server", i18n.T("服务器"), "example.com", &d.server)
				d.number(c, "port", i18n.T("端口|节点"), "443", &d.port)
			})
			d.protocolRows(c)
			d.transportTuningRows(c)
			if d.id != "" {
				env.RowGroup(c.Key("delete"), func() {
					env.RowAction(c, env.Btn{Kind: env.Danger, Label: i18n.T("删除"), OnClick: func() {
						d.open = false
						p.deleteManualNode(d.id, d.orig.name)
					}})
				})
			}
		})
	}, nil)
}

// text is the row of a field. key names it to checkManualNode, "" for one that
// is never wrong.
func (d *manualNodeDialog) text(c *ui.Context, key, label, example string, value *string) ui.Element {
	o := env.RowInputOptions{Label: label, Placeholder: example}
	if key != "" {
		o.Err = d.bad.of(key)
	}
	in := env.RowInput(c, value, o)
	if in.Changed() && d.err != "" {
		d.err = ""
		c.Invalidate() // it is drawn already
	}
	return in
}

// code is text for what is no word: an address, a key, the name of a method.
func (d *manualNodeDialog) code(c *ui.Context, key, label, example string, value *string) ui.Element {
	return d.text(c, key, label, example, value).Font("monospace").Autocorrect(false).Capitalize(ui.CapitalizeNone)
}

func (d *manualNodeDialog) number(c *ui.Context, key, label, example string, value *string) {
	d.text(c, key, label, example, value).Font("monospace").FontFeatures("tnum").Keyboard(ui.KeyboardNumber)
}

func (d *manualNodeDialog) secret(c *ui.Context, key, label string, value *string) {
	d.text(c, key, label, "", value).Password()
}

// choice is a row to choose one of a few options in. What a stored node leaves
// to the core shows as the default.
func choice(c *ui.Context, label string, value *string, options []string) {
	env.RowChoice(c, env.RowChoiceOptions{Label: label, Value: *value, Empty: i18n.T("默认"), Options: options,
		OnPick: func(i int) { *value = options[i] }})
}

// protocolRows are the blocks of what the protocol has of its own: what one
// signs in with, how it connects, and, folded away, what few need. What two
// protocols both have is the same row of the same block.
func (d *manualNodeDialog) protocolRows(c *ui.Context) {
	account := func(fn func()) { env.RowGroup(c.Key("account"), fn) }
	link := func(fn func()) { env.RowGroup(c.Key("link"), fn) }
	password := func() { d.secret(c, "pass", i18n.T("密码"), &d.password) }
	udp := func() { env.RowSwitch(c, i18n.T("启用 UDP"), "", &d.udp) }
	tls := func(label string) { env.RowSwitch(c, label, "", &d.tls) }
	skipVerify := func() { env.RowSwitch(c, i18n.T("跳过证书验证"), "", &d.skipCertVerify) }
	sni := func(label string) { d.code(c, "", label, "example.com", &d.sni) }
	fingerprint := func() { d.code(c, "", i18n.T("客户端指纹（可选）"), "chrome", &d.clientFingerprint) }
	alpn := func(example string) { d.code(c, "", i18n.T("ALPN（逗号分隔，可选）"), example, &d.alpn) }

	switch d.typ {
	case model.ProxyTypeSOCKS5, model.ProxyTypeHTTP:
		account(func() {
			d.text(c, "", i18n.T("用户名（可选）"), "", &d.username).Autocorrect(false).Capitalize(ui.CapitalizeNone)
			d.secret(c, "", i18n.T("密码（可选）"), &d.password)
		})
		link(func() {
			http := d.typ == model.ProxyTypeHTTP
			if http {
				tls(i18n.T("HTTPS（TLS）"))
			} else {
				udp()
				tls(i18n.T("启用 TLS"))
			}
			if d.tls {
				skipVerify()
				if http {
					sni("SNI")
				}
			}
		})

	case model.ProxyTypeSS:
		account(func() {
			d.code(c, "cipher", i18n.T("加密方式"), "aes-128-gcm", &d.cipher)
			password()
		})
		link(udp)
		d.advancedRows(c, i18n.T("高级：插件（obfs / v2ray-plugin）"), func() {
			d.code(c, "", i18n.T("插件名称（可选）"), "obfs", &d.plugin)
			if strings.TrimSpace(d.plugin) != "" {
				d.code(c, "", i18n.T("插件模式"), "tls / websocket", &d.pluginMode)
				d.code(c, "", i18n.T("插件 Host"), "example.com", &d.pluginHost)
			}
		})

	case model.ProxyTypeVMess:
		account(func() {
			d.code(c, "uuid", "UUID", "", &d.uuid)
			d.code(c, "cipher", i18n.T("加密方式"), "auto", &d.cipher)
			d.number(c, "", "AlterID", "0", &d.alterID)
		})
		link(func() {
			udp()
			tls(i18n.T("启用 TLS"))
			if d.tls {
				skipVerify()
				sni("SNI / ServerName")
				fingerprint()
			}
			d.transportRows(c)
		})

	case model.ProxyTypeVLESS:
		account(func() {
			d.code(c, "uuid", "UUID", "", &d.uuid)
			d.code(c, "", i18n.T("流控（Flow，可选）"), "xtls-rprx-vision", &d.flow)
			d.code(c, "", i18n.T("数据包编码（可选）"), "xudp", &d.packetEncoding)
		})
		link(func() { // TLS or not: Reality has it on by itself
			udp()
			tls(i18n.T("启用 TLS"))
			skipVerify()
			sni("SNI / ServerName")
			fingerprint()
			d.transportRows(c)
		})
		d.advancedRows(c, i18n.T("高级：Reality"), func() {
			d.code(c, "", "Public Key", "", &d.realityPublicKey)
			d.code(c, "", "Short ID", "", &d.realityShortID)
		})

	case model.ProxyTypeTrojan, model.ProxyTypeTrojanGo:
		account(password)
		link(func() {
			udp()
			skipVerify()
			sni("SNI")
			fingerprint()
			alpn("h2, http/1.1")
			d.transportRows(c)
		})
		if d.typ == model.ProxyTypeTrojanGo {
			env.RowGroup(c.Key("ss"), func() {
				env.RowSwitch(c, i18n.T("启用 Shadowsocks 二次加密（ss-opts）"), "", &d.ssOptsEnabled)
				if d.ssOptsEnabled {
					choice(c, i18n.T("SS 加密方式"), &d.ssOptsMethod, ssOptsMethodChoice)
					d.secret(c, "sspass", i18n.T("SS 密码"), &d.ssOptsPassword)
				}
			})
		}

	case model.ProxyTypeHysteria:
		env.RowGroup(c.Key("speed"), func() {
			d.code(c, "up", i18n.T("上行带宽（必填）"), "50 Mbps", &d.up)
			d.code(c, "down", i18n.T("下行带宽（必填）"), "200 Mbps", &d.down)
		})
		account(func() {
			d.secret(c, "", i18n.T("认证密钥（auth-str）"), &d.authStr)
			d.code(c, "", i18n.T("混淆密钥（obfs，可选）"), "", &d.obfs)
			choice(c, i18n.T("传输协议"), &d.hyProtocol, hysteriaProtoOpts)
		})
		link(func() {
			skipVerify()
			sni("SNI")
		})

	case model.ProxyTypeHysteria2:
		account(password)
		link(func() {
			d.code(c, "", i18n.T("跳跃端口（可选）"), "443-8443", &d.ports)
			skipVerify()
			sni("SNI")
		})
		d.advancedRows(c, i18n.T("高级：带宽限制、混淆（obfs）、ALPN"), func() {
			d.code(c, "", i18n.T("上行带宽（可选）"), "50 Mbps", &d.up)
			d.code(c, "", i18n.T("下行带宽（可选）"), "200 Mbps", &d.down)
			d.code(c, "", i18n.T("混淆类型（可选）"), "salamander", &d.obfs)
			d.secret(c, "", i18n.T("混淆密码（可选）"), &d.obfsPassword)
			alpn("h3")
		})

	case model.ProxyTypeTUIC:
		account(func() {
			d.code(c, "", i18n.T("UUID（TUIC v5）"), "", &d.uuid)
			d.secret(c, "", i18n.T("密码（TUIC v5）"), &d.password)
			d.secret(c, "", i18n.T("Token（仅 TUIC v4，可选）"), &d.token)
		})
		env.RowGroup(c.Key("quic"), func() {
			choice(c, i18n.T("拥塞控制"), &d.congestion, congestionOptions)
			choice(c, i18n.T("UDP 转发模式"), &d.udpRelayMode, udpRelayOptions)
			env.RowSwitch(c, "Reduce RTT", "", &d.reduceRTT)
		})
		link(func() {
			skipVerify()
			env.RowSwitch(c, i18n.T("禁用 SNI"), "", &d.disableSNI)
			sni("SNI")
			alpn("h3")
		})

	case model.ProxyTypeAnyTLS:
		account(password)
		link(func() {
			udp()
			skipVerify()
			sni("SNI")
			fingerprint()
		})
		d.advancedRows(c, i18n.T("高级：ALPN、会话保活"), func() {
			alpn("h2, http/1.1")
			d.number(c, "", i18n.T("检测间隔（秒）"), "30", &d.idleCheck)
			d.number(c, "", i18n.T("空闲超时（秒）"), "30", &d.idleTimeout)
			d.number(c, "", i18n.T("最小空闲会话"), "0", &d.minIdle)
		})
	}
}

func (d *manualNodeDialog) transportTuningRows(c *ui.Context) {
	isQUIC := d.typ == model.ProxyTypeHysteria || d.typ == model.ProxyTypeHysteria2 || d.typ == model.ProxyTypeTUIC
	if isQUIC {
		return
	}
	canSmux := d.typ != model.ProxyTypeAnyTLS && !(d.typ == model.ProxyTypeVLESS && strings.TrimSpace(d.flow) != "")
	env.RowGroup(c.Key("tuning"), func() {
		env.RowSwitch(c, "TCP Fast Open", i18n.T("降低高延迟链路下短连接的握手开销"), &d.tfo)
		if canSmux {
			env.RowSwitch(c, i18n.T("多路复用 (Smux)"), i18n.T("在单个 TCP 连接上复用多条子流"), &d.smux)
		}
	})
}

func (d *manualNodeDialog) transportRows(c *ui.Context) {
	choice(c, i18n.T("传输方式"), &d.network, networkOptions)
	switch d.network {
	case "ws":
		d.code(c, "", i18n.T("WS 路径（可选）"), "/ws", &d.wsPath)
		d.code(c, "", "WS Host", "example.com", &d.wsHost)
	case "grpc":
		d.code(c, "", "gRPC Service Name", "GunService", &d.grpcServiceName)
	}
}

// advancedRows is a block whose first row, title, opens and closes the rows fn
// builds under it.
func (d *manualNodeDialog) advancedRows(c *ui.Context, title string, fn func()) {
	env.RowGroup(c.Key("advanced"), func() {
		row := env.Clickable(env.RowOf(c, title), title).Role(ui.RoleDisclosure)
		if row.Clicked() {
			d.advanced = !d.advanced
		}
		row.Expanded(d.advanced)
		pressedRow(c, row, row)
		turned := float32(0)
		if d.advanced {
			turned = 1
		}
		turned = row.Animate("open", turned, env.MotionMenu.Duration)
		row.Children(func() {
			env.Text(c, env.TextBody, title).Grow(1).Shrink(1).MinWidth(0)
			ui.Icon(c, env.Icon("chevron")).Size(env.Sizes(c).IconInline, env.Sizes(c).IconInline).Shrink(0).
				Rotate(90 + 180*turned).TextColor(env.Tokens(c).Muted)
		})
		if d.advanced {
			fn()
		}
	})
}

// rowRing is the room between the edge of a row and the ring of the focus in it.
const rowRing = 3

// pressedRow has row, one of env.RowOf, show the pointer over button, which is
// the row itself or lies under all that is in it.
func pressedRow(c *ui.Context, row, button ui.Element) {
	hover := env.Tokens(c).Hover
	button.Radius(env.SunkRadius - rowRing).FocusRingOffset(-rowRing - 2)
	if env.FormOf(c) != env.FormDesktop {
		button.KeepFocus() // the keyboard's going would move the row from under the finger
	}
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if button.Valid() && (button.Hovered() || button.Pressed()) {
			p.Fill(r, hover, 0)
		}
	})
}

// toModel is the node to store. A stored one keeps all that the user left as it
// was, also what the form does not show, or shows as the default it stands for.
func (d *manualNodeDialog) toModel() (model.ManualNode, error) {
	n, err := d.filled()
	if err != nil || d.id == "" {
		return n, err
	}
	was, err := d.orig.filled()
	if err != nil {
		return n, err
	}
	now, old, stored := reflect.ValueOf(&n).Elem(), reflect.ValueOf(was), reflect.ValueOf(model.CloneManualNode(*d.node))
	for i := range now.NumField() {
		if reflect.DeepEqual(now.Field(i).Interface(), old.Field(i).Interface()) {
			now.Field(i).Set(stored.Field(i))
		}
	}
	return n, nil
}

// filled is the node as the form shows it.
func (d *manualNodeDialog) filled() (model.ManualNode, error) {
	port, err := strconv.Atoi(strings.TrimSpace(d.port))
	if err != nil {
		return model.ManualNode{}, err
	}
	var alpn []string
	for _, part := range strings.Split(d.alpn, ",") {
		if s := strings.TrimSpace(part); s != "" {
			alpn = append(alpn, s)
		}
	}
	aid, _ := strconv.Atoi(strings.TrimSpace(d.alterID))
	ic, _ := strconv.Atoi(strings.TrimSpace(d.idleCheck))
	it, _ := strconv.Atoi(strings.TrimSpace(d.idleTimeout))
	im, _ := strconv.Atoi(strings.TrimSpace(d.minIdle))

	netw := d.network
	if d.typ != model.ProxyTypeVMess && d.typ != model.ProxyTypeVLESS &&
		d.typ != model.ProxyTypeTrojan && d.typ != model.ProxyTypeTrojanGo {
		netw = ""
	}
	return model.ManualNode{
		ID:                       d.id,
		Name:                     d.name,
		Type:                     d.typ,
		Server:                   d.server,
		Port:                     port,
		UDP:                      d.udp,
		Username:                 d.username,
		Password:                 d.password,
		UUID:                     d.uuid,
		Token:                    d.token,
		AuthStr:                  d.authStr,
		Cipher:                   d.cipher,
		AlterID:                  aid,
		Flow:                     d.flow,
		PacketEncoding:           d.packetEncoding,
		TLS:                      d.tls,
		SNI:                      d.sni,
		SkipCertVerify:           d.skipCertVerify,
		ClientFingerprint:        d.clientFingerprint,
		ALPN:                     alpn,
		RealityPublicKey:         d.realityPublicKey,
		RealityShortID:           d.realityShortID,
		Network:                  netw,
		WSPath:                   d.wsPath,
		WSHost:                   d.wsHost,
		GRPCServiceName:          d.grpcServiceName,
		Plugin:                   d.plugin,
		PluginMode:               d.pluginMode,
		PluginHost:               d.pluginHost,
		SSOptsEnabled:            d.ssOptsEnabled,
		SSOptsMethod:             d.ssOptsMethod,
		SSOptsPassword:           d.ssOptsPassword,
		Protocol:                 d.hyProtocol,
		Ports:                    d.ports,
		Up:                       d.up,
		Down:                     d.down,
		Obfs:                     d.obfs,
		ObfsPassword:             d.obfsPassword,
		CongestionController:     d.congestion,
		UDPRelayMode:             d.udpRelayMode,
		ReduceRTT:                d.reduceRTT,
		DisableSNI:               d.disableSNI,
		IdleSessionCheckInterval: ic,
		IdleSessionTimeout:       it,
		MinIdleSession:           im,
		TFO:                      d.tfo,
		Smux:                     d.smux && d.typ != model.ProxyTypeHysteria && d.typ != model.ProxyTypeHysteria2 && d.typ != model.ProxyTypeTUIC && d.typ != model.ProxyTypeAnyTLS && !(d.typ == model.ProxyTypeVLESS && strings.TrimSpace(d.flow) != ""),
	}, nil
}

// checkManualNode finds the first input that profile.ValidateManualNode or
// the service would refuse. What no one input answers for (TUIC's password
// or token) is left to them.
func (p *Page) checkManualNode(d *manualNodeDialog) fieldError {
	bad := func(key, msg string) fieldError { return fieldError{field: key, msg: msg} }
	missing := func(key, value, label string) (fieldError, bool) {
		if strings.TrimSpace(value) != "" {
			return fieldError{}, false
		}
		return bad(key, i18n.Tf("请填写「%s」。", label)), true
	}
	if e, ok := missing("name", d.name, i18n.T("节点名称")); ok {
		return e
	}
	name := strings.TrimSpace(d.name)
	if slices.ContainsFunc(p.e.API.ManualNodes(), func(n model.ManualNode) bool {
		return n.ID != d.id && n.Name == name && !p.e.Undoing(manualUndoKey(n.ID))
	}) {
		return bad("name", i18n.Tf("已存在名为「%s」的手动节点，请换一个名称。", name))
	}
	if e, ok := missing("server", d.server, i18n.T("服务器")); ok {
		return e
	}
	if port, err := strconv.Atoi(strings.TrimSpace(d.port)); err != nil || port < 1 || port > 65535 {
		return bad("port", i18n.T("填 1–65535"))
	}
	type need struct{ key, value, label string }
	var needs []need
	password := need{"pass", d.password, i18n.T("密码")}
	uuid := need{"uuid", d.uuid, "UUID"}
	switch d.typ {
	case model.ProxyTypeSS:
		needs = []need{{"cipher", d.cipher, i18n.T("加密方式")}, password}
	case model.ProxyTypeVMess, model.ProxyTypeVLESS:
		needs = []need{uuid}
	case model.ProxyTypeTrojan, model.ProxyTypeHysteria2, model.ProxyTypeAnyTLS:
		needs = []need{password}
	case model.ProxyTypeTrojanGo:
		needs = []need{password}
		if d.ssOptsEnabled {
			needs = append(needs, need{"sspass", d.ssOptsPassword, i18n.T("SS 密码")})
		}
	case model.ProxyTypeHysteria:
		needs = []need{{"up", d.up, i18n.T("上行带宽")}, {"down", d.down, i18n.T("下行带宽")}}
	}
	for _, n := range needs {
		if e, ok := missing(n.key, n.value, n.label); ok {
			return e
		}
	}
	return fieldError{}
}

func (p *Page) saveManualNode() {
	d := &p.manual
	if d.saving {
		return
	}
	d.err, d.bad = "", p.checkManualNode(d)
	if d.bad.field != "" {
		return
	}
	n, err := d.toModel()
	if err != nil {
		d.err = err.Error()
		return
	}
	p.e.FlushUndo()
	p.e.WithKey(env.KeyWork{Name: "save-node", Do: func() error {
		_, err := p.e.API.SaveManualNode(n)
		return err
	}, Busy: func(on bool) { d.saving = on }, Done: func(err error) {
		if err != nil {
			d.err = err.Error()
			return
		}
		d.open = false
	}})
}
