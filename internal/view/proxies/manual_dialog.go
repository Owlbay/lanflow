package proxies

import (
	"errors"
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

var protoLabels = func() []string {
	out := make([]string, len(protoOptions))
	for i, o := range protoOptions {
		out[i] = o.label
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

// fieldError is what is wrong with one input of a form: it shows under that
// input, which is scrolled to and given the focus, until something is typed
// there. An error that no input answers for goes under the form instead.
type fieldError struct {
	field string // the input's key, "" for none
	msg   string
	focus bool // the focus has yet to go there
}

// input is env.Input for the input of key, with its error.
func (e *fieldError) input(c *ui.Context, key string, value *string) ui.Element {
	msg := ""
	if e.field == key {
		msg = e.msg
	}
	in := env.Input(c.Key(key), value, msg)
	if msg != "" && e.focus {
		e.focus = false
		in.Focus(ui.FocusOptions{PreventScroll: true})
	}
	if in.Changed() && e.field == key {
		*e = fieldError{}
		c.Invalidate() // the field is drawn with its error already
	}
	return in
}

// row is manualRow for a row that holds the inputs of keys: with an error
// under one of them, the fields line up by their tops.
func (e *fieldError) row(c *ui.Context, fn func(), keys ...string) {
	row := manualRow(c, fn)
	if slices.Contains(keys, e.field) {
		row.AlignItems(ui.Start)
	}
}

type manualNodeDialog struct {
	bad     fieldError
	open    bool
	session int
	saving  bool
	err     string
	shown   string            // the error drawn last (env.DialogError)
	orig    *manualNodeDialog // fields as the dialog opened

	id         string
	typ        string
	protoLabel string
	name       string
	server     string
	port       string
	udp        bool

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

func protoOptionForLabel(label string) protoOption {
	for _, o := range protoOptions {
		if o.label == label {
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
			p.e.Toast(i18n.T("剪贴板为空"), true)
		case errors.Is(err, profile.ErrUnsupportedNodeFormat):
			p.e.Toast(i18n.T("剪贴板中没有可识别的节点信息"), true)
		default:
			p.e.Toast(i18n.Tf("无法解析剪贴板中的节点信息：%s", err.Error()), true)
		}
		return
	}
	p.openManualNode(node)
}

func (p *Page) addNodeMenu(c *ui.Context, m *ui.Menu) {
	if env.Item(m, i18n.T("导入剪贴板")).Chosen() {
		p.importManualNodeFromClipboard(c)
	}
	m.Separator()
	for _, opt := range protoOptions {
		if env.Item(m, opt.label).Chosen() {
			p.openAddManualNodeOfType(opt.typ)
		}
	}
}

func (p *Page) openManualNode(n model.ManualNode) {
	// a node on its way out stays out: saving it would bring it back
	if p.e.Undoing(manualUndoKey(n.ID)) {
		return
	}
	if n.Type == "" {
		n.Type = model.ProxyTypeSOCKS5
	}
	opt := protoOptionForType(n.Type)
	port := ""
	if n.Port > 0 {
		port = strconv.Itoa(n.Port)
	} else {
		port = opt.defaultPort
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
	if congestion == "" {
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
		id:                n.ID,
		typ:               opt.typ,
		protoLabel:        opt.label,
		name:              n.Name,
		server:            n.Server,
		port:              port,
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
		advanced:          advanced,
	}
	orig := p.manual.fields()
	p.manual.orig = &orig
}

// fields is d without what is not the node's: what remains tells whether
// the user changed anything.
func (d manualNodeDialog) fields() manualNodeDialog {
	d.open, d.saving, d.advanced = false, false, false
	d.session, d.err, d.shown, d.orig = 0, "", "", nil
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

func (d *manualNodeDialog) applyProtoSwitch(opt protoOption) {
	prevOpt := protoOptionForType(d.typ)
	d.typ = opt.typ
	if d.port == "" || d.port == prevOpt.defaultPort {
		d.port = opt.defaultPort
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
	case model.ProxyTypeAnyTLS:
		d.udp = true
	}
	d.err, d.bad = "", fieldError{}
}

func (p *Page) manualDialogView(c *ui.Context) {
	d := &p.manual
	if !d.open {
		return
	}
	k := env.Tokens(c)
	title := i18n.T("添加节点")
	if d.id != "" {
		title = i18n.T("编辑节点")
	}
	var footer func()
	if d.id != "" {
		footer = func() {
			del := env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("删除"), Disabled: d.saving})
			if del.TextColor(k.BadText).Clicked() {
				d.open = false
				p.deleteManualNode(d.id, d.orig.name)
			}
		}
	}

	env.Dialog(c, &d.open, env.DialogOptions{
		Title: title, Width: 480,
		OK:      &env.Btn{Label: i18n.T("保存"), Busy: d.saving, OnClick: p.saveManualNode},
		Unsaved: d.orig != nil && d.fields() != *d.orig,
	}, func() {
		ui.Column(c.Key(d.session)).Gap(12).Children(func() {
			manualField(c, i18n.T("协议"), func() {
				sel := env.Select(c.Key("proto"), i18n.T("协议"), &d.protoLabel, protoLabels).Disabled(d.saving)
				if sel.Changed() {
					d.applyProtoSwitch(protoOptionForLabel(d.protoLabel))
				}
			})
			if d.typ == model.ProxyTypeTrojanGo {
				env.Text(c, env.TextCaption, i18n.T("不支持 Trojan Go 原生 mux。")).TextColor(k.Muted)
			}
			manualField(c, i18n.T("节点名称"), func() {
				in := d.bad.input(c, "name", &d.name).Label(i18n.T("节点名称")).ReadOnly(d.saving)
				if d.id == "" {
					in.AutoFocus()
				}
				if in.Changed() {
					d.err = ""
				}
			})
			d.bad.row(c, func() {
				manualCell(c, 0, func() {
					manualField(c, i18n.T("服务器"), func() {
						in := d.bad.input(c, "server", &d.server).Placeholder("example.com").
							Label(i18n.T("服务器")).Font("monospace").ReadOnly(d.saving)
						if in.Changed() {
							d.err = ""
						}
					})
				})
				manualCell(c, 116, func() {
					manualField(c, i18n.T("节点端口"), func() {
						in := d.bad.input(c, "port", &d.port).Keyboard(ui.KeyboardNumber).Placeholder("443").
							Label(i18n.T("节点端口")).Font("monospace").FontFeatures("tnum").ReadOnly(d.saving)
						if in.Changed() {
							d.err = ""
						}
					})
				})
			}, "server", "port")

			p.manualProtocolFields(c, d)

			env.DialogError(c, d.err, &d.shown)
		})
	}, footer)
}

func (p *Page) manualProtocolFields(c *ui.Context, d *manualNodeDialog) {
	switch d.typ {
	case model.ProxyTypeSOCKS5:
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("用户名（可选）"), func() {
					env.Input(c.Key("user"), &d.username, "").Label(i18n.T("用户名")).ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("密码（可选）"), func() {
					d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
				})
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
			manualOption(c, &d.tls, i18n.T("启用 TLS"), d.saving)
			if d.tls {
				manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
			}
		})

	case model.ProxyTypeHTTP:
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("用户名（可选）"), func() {
					env.Input(c.Key("user"), &d.username, "").Label(i18n.T("用户名")).ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("密码（可选）"), func() {
					d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
				})
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.tls, i18n.T("HTTPS（TLS）"), d.saving)
			if d.tls {
				manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
			}
		})
		if d.tls {
			manualField(c, "SNI", func() {
				env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
			})
		}

	case model.ProxyTypeSS:
		manualField(c, i18n.T("加密方式（Cipher）"), func() {
			d.bad.input(c, "cipher", &d.cipher).Placeholder("aes-128-gcm / chacha20-ietf-poly1305").
				Label(i18n.T("加密方式")).Font("monospace").ReadOnly(d.saving)
		})
		manualField(c, i18n.T("密码"), func() {
			d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
		})
		manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
		manualAdvanced(c, i18n.T("高级：插件（obfs / v2ray-plugin）"), &d.advanced, func() {
			ui.Column(c).Gap(12).Children(func() {
				manualField(c, i18n.T("插件名称（可选）"), func() {
					env.Input(c.Key("plugin"), &d.plugin, "").Placeholder("obfs").Label(i18n.T("插件名称")).Font("monospace").ReadOnly(d.saving)
				})
				if strings.TrimSpace(d.plugin) != "" {
					manualRow(c, func() {
						manualCell(c, 0, func() {
							manualField(c, i18n.T("插件模式"), func() {
								env.Input(c.Key("pmode"), &d.pluginMode, "").Placeholder("tls / websocket").Label(i18n.T("插件模式")).Font("monospace").ReadOnly(d.saving)
							})
						})
						manualCell(c, 0, func() {
							manualField(c, i18n.T("插件 Host"), func() {
								env.Input(c.Key("phost"), &d.pluginHost, "").Placeholder("example.com").Label(i18n.T("插件 Host")).Font("monospace").ReadOnly(d.saving)
							})
						})
					})
				}
			})
		})

	case model.ProxyTypeVMess:
		manualField(c, "UUID", func() {
			d.bad.input(c, "uuid", &d.uuid).Placeholder("00000000-0000-0000-0000-000000000000").
				Label("UUID").Font("monospace").ReadOnly(d.saving)
		})
		d.bad.row(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("加密方式（Cipher）"), func() {
					d.bad.input(c, "cipher", &d.cipher).Placeholder("auto").Label(i18n.T("加密方式")).Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 100, func() {
				manualField(c, "AlterID", func() {
					env.Input(c.Key("aid"), &d.alterID, "").Keyboard(ui.KeyboardNumber).Placeholder("0").Label("AlterID").Font("monospace").FontFeatures("tnum").ReadOnly(d.saving)
				})
			})
		}, "cipher")
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
			manualOption(c, &d.tls, i18n.T("启用 TLS"), d.saving)
			if d.tls {
				manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
			}
		})
		if d.tls {
			manualRow(c, func() {
				manualCell(c, 0, func() {
					manualField(c, "SNI / ServerName", func() {
						env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
					})
				})
				manualCell(c, 0, func() {
					manualField(c, i18n.T("客户端指纹（可选）"), func() {
						env.Input(c.Key("fp"), &d.clientFingerprint, "").Placeholder("chrome").Label(i18n.T("客户端指纹")).Font("monospace").ReadOnly(d.saving)
					})
				})
			})
		}
		manualTransportFields(c, d)

	case model.ProxyTypeVLESS:
		manualField(c, "UUID", func() {
			d.bad.input(c, "uuid", &d.uuid).Placeholder("00000000-0000-0000-0000-000000000000").
				Label("UUID").Font("monospace").ReadOnly(d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("流控（Flow，可选）"), func() {
					env.Input(c.Key("flow"), &d.flow, "").Placeholder("xtls-rprx-vision").Label("Flow").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("数据包编码（可选）"), func() {
					env.Input(c.Key("pkt"), &d.packetEncoding, "").Placeholder("xudp").Label(i18n.T("数据包编码")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
			manualOption(c, &d.tls, i18n.T("启用 TLS"), d.saving)
			manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI / ServerName", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("客户端指纹（可选）"), func() {
					env.Input(c.Key("fp"), &d.clientFingerprint, "").Placeholder("chrome").Label(i18n.T("客户端指纹")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		manualTransportFields(c, d)
		manualAdvanced(c, i18n.T("高级：Reality"), &d.advanced, func() {
			manualRow(c, func() {
				manualCell(c, 0, func() {
					manualField(c, "Public Key", func() {
						env.Input(c.Key("rpub"), &d.realityPublicKey, "").Label("Public Key").Font("monospace").ReadOnly(d.saving)
					})
				})
				manualCell(c, 140, func() {
					manualField(c, "Short ID", func() {
						env.Input(c.Key("rsid"), &d.realityShortID, "").Label("Short ID").Font("monospace").ReadOnly(d.saving)
					})
				})
			})
		})

	case model.ProxyTypeTrojan, model.ProxyTypeTrojanGo:
		manualField(c, i18n.T("密码"), func() {
			d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
			manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("客户端指纹（可选）"), func() {
					env.Input(c.Key("fp"), &d.clientFingerprint, "").Placeholder("chrome").Label(i18n.T("客户端指纹")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		manualField(c, i18n.T("ALPN（逗号分隔，可选）"), func() {
			env.Input(c.Key("alpn"), &d.alpn, "").Placeholder("h2, http/1.1").Label("ALPN").Font("monospace").ReadOnly(d.saving)
		})
		manualTransportFields(c, d)
		if d.typ == model.ProxyTypeTrojanGo {
			manualOption(c, &d.ssOptsEnabled, i18n.T("启用 Shadowsocks 二次加密（ss-opts）"), d.saving)
			if d.ssOptsEnabled {
				d.bad.row(c, func() {
					manualCell(c, 0, func() {
						manualField(c, i18n.T("SS 加密方式"), func() {
							env.Select(c.Key("ssmethod"), i18n.T("SS 加密方式"), &d.ssOptsMethod, ssOptsMethodChoice).Disabled(d.saving)
						})
					})
					manualCell(c, 0, func() {
						manualField(c, i18n.T("SS 密码"), func() {
							d.bad.input(c, "sspass", &d.ssOptsPassword).Label(i18n.T("SS 密码")).Password().ReadOnly(d.saving)
						})
					})
				}, "sspass")
			}
		}

	case model.ProxyTypeHysteria:
		d.bad.row(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("上行带宽（必填）"), func() {
					d.bad.input(c, "up", &d.up).Placeholder("50 Mbps").Label(i18n.T("上行带宽")).Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("下行带宽（必填）"), func() {
					d.bad.input(c, "down", &d.down).Placeholder("200 Mbps").Label(i18n.T("下行带宽")).Font("monospace").ReadOnly(d.saving)
				})
			})
		}, "up", "down")
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("认证密钥（auth-str）"), func() {
					env.Input(c.Key("auth"), &d.authStr, "").Label(i18n.T("认证密钥")).Password().ReadOnly(d.saving)
				})
			})
			manualCell(c, 150, func() {
				manualField(c, i18n.T("传输协议"), func() {
					env.Select(c.Key("hyproto"), i18n.T("传输协议"), &d.hyProtocol, hysteriaProtoOpts).Disabled(d.saving)
				})
			})
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("混淆密钥（obfs，可选）"), func() {
					env.Input(c.Key("obfs"), &d.obfs, "").Label(i18n.T("混淆密钥")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)

	case model.ProxyTypeHysteria2:
		manualField(c, i18n.T("密码"), func() {
			d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 150, func() {
				manualField(c, i18n.T("跳跃端口（可选）"), func() {
					env.Input(c.Key("ports"), &d.ports, "").Placeholder("443-8443").Label(i18n.T("跳跃端口")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
		manualAdvanced(c, i18n.T("高级：带宽限制、混淆（obfs）、ALPN"), &d.advanced, func() {
			ui.Column(c).Gap(12).Children(func() {
				manualRow(c, func() {
					manualCell(c, 0, func() {
						manualField(c, i18n.T("上行带宽（可选）"), func() {
							d.bad.input(c, "up", &d.up).Placeholder("50 Mbps").Label(i18n.T("上行带宽")).Font("monospace").ReadOnly(d.saving)
						})
					})
					manualCell(c, 0, func() {
						manualField(c, i18n.T("下行带宽（可选）"), func() {
							d.bad.input(c, "down", &d.down).Placeholder("200 Mbps").Label(i18n.T("下行带宽")).Font("monospace").ReadOnly(d.saving)
						})
					})
				})
				manualRow(c, func() {
					manualCell(c, 0, func() {
						manualField(c, i18n.T("混淆类型（可选）"), func() {
							env.Input(c.Key("obfs"), &d.obfs, "").Placeholder("salamander").Label(i18n.T("混淆类型")).Font("monospace").ReadOnly(d.saving)
						})
					})
					manualCell(c, 0, func() {
						manualField(c, i18n.T("混淆密码（可选）"), func() {
							env.Input(c.Key("obfspw"), &d.obfsPassword, "").Label(i18n.T("混淆密码")).Password().ReadOnly(d.saving)
						})
					})
				})
				manualField(c, i18n.T("ALPN（逗号分隔，可选）"), func() {
					env.Input(c.Key("alpn"), &d.alpn, "").Placeholder("h3").Label("ALPN").Font("monospace").ReadOnly(d.saving)
				})
			})
		})

	case model.ProxyTypeTUIC:
		manualField(c, i18n.T("UUID（TUIC v5）"), func() {
			d.bad.input(c, "uuid", &d.uuid).Placeholder("00000000-0000-0000-0000-000000000000").
				Label("UUID").Font("monospace").ReadOnly(d.saving)
		})
		manualField(c, i18n.T("密码（TUIC v5）"), func() {
			d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
		})
		manualField(c, i18n.T("Token（仅 TUIC v4，可选）"), func() {
			env.Input(c.Key("token"), &d.token, "").Label("Token").Password().ReadOnly(d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("拥塞控制"), func() {
					env.Select(c.Key("cc"), i18n.T("拥塞控制"), &d.congestion, congestionOptions).Disabled(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("UDP 转发模式"), func() {
					env.Select(c.Key("udpmode"), i18n.T("UDP 转发模式"), &d.udpRelayMode, udpRelayOptions).Disabled(d.saving)
				})
			})
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("ALPN（逗号分隔，可选）"), func() {
					env.Input(c.Key("alpn"), &d.alpn, "").Placeholder("h3").Label("ALPN").Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
			manualOption(c, &d.reduceRTT, "Reduce RTT", d.saving)
			manualOption(c, &d.disableSNI, i18n.T("禁用 SNI"), d.saving)
		})

	case model.ProxyTypeAnyTLS:
		manualField(c, i18n.T("密码"), func() {
			d.bad.input(c, "pass", &d.password).Label(i18n.T("密码")).Password().ReadOnly(d.saving)
		})
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, "SNI", func() {
					env.Input(c.Key("sni"), &d.sni, "").Placeholder("example.com").Label("SNI").Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, i18n.T("客户端指纹（可选）"), func() {
					env.Input(c.Key("fp"), &d.clientFingerprint, "").Placeholder("chrome").Label(i18n.T("客户端指纹")).Font("monospace").ReadOnly(d.saving)
				})
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			manualOption(c, &d.udp, i18n.T("启用 UDP"), d.saving)
			manualOption(c, &d.skipCertVerify, i18n.T("跳过证书验证"), d.saving)
		})
		manualAdvanced(c, i18n.T("高级：ALPN、会话保活"), &d.advanced, func() {
			ui.Column(c).Gap(12).Children(func() {
				manualField(c, i18n.T("ALPN（逗号分隔，可选）"), func() {
					env.Input(c.Key("alpn"), &d.alpn, "").Placeholder("h2, http/1.1").Label("ALPN").Font("monospace").ReadOnly(d.saving)
				})
				manualRow(c, func() {
					manualCell(c, 0, func() {
						manualField(c, i18n.T("检测间隔（秒）"), func() {
							env.Input(c.Key("ichk"), &d.idleCheck, "").Keyboard(ui.KeyboardNumber).Placeholder("30").Label(i18n.T("检测间隔")).Font("monospace").FontFeatures("tnum").ReadOnly(d.saving)
						})
					})
					manualCell(c, 0, func() {
						manualField(c, i18n.T("空闲超时（秒）"), func() {
							env.Input(c.Key("ito"), &d.idleTimeout, "").Keyboard(ui.KeyboardNumber).Placeholder("30").Label(i18n.T("空闲超时")).Font("monospace").FontFeatures("tnum").ReadOnly(d.saving)
						})
					})
					manualCell(c, 0, func() {
						manualField(c, i18n.T("最小空闲会话"), func() {
							env.Input(c.Key("imin"), &d.minIdle, "").Keyboard(ui.KeyboardNumber).Placeholder("0").Label(i18n.T("最小空闲会话")).Font("monospace").FontFeatures("tnum").ReadOnly(d.saving)
						})
					})
				})
			})
		})
	}
}

func manualTransportFields(c *ui.Context, d *manualNodeDialog) {
	manualField(c, i18n.T("传输方式（Network）"), func() {
		env.Select(c.Key("net"), i18n.T("传输方式"), &d.network, networkOptions).Disabled(d.saving)
	})
	switch d.network {
	case "ws":
		manualRow(c, func() {
			manualCell(c, 0, func() {
				manualField(c, i18n.T("WS 路径（可选）"), func() {
					env.Input(c.Key("wspath"), &d.wsPath, "").Placeholder("/ws").Label(i18n.T("WS 路径")).Font("monospace").ReadOnly(d.saving)
				})
			})
			manualCell(c, 0, func() {
				manualField(c, "WS Host", func() {
					env.Input(c.Key("wshost"), &d.wsHost, "").Placeholder("example.com").Label("WS Host").Font("monospace").ReadOnly(d.saving)
				})
			})
		})
	case "grpc":
		manualField(c, "gRPC Service Name", func() {
			env.Input(c.Key("grpc"), &d.grpcServiceName, "").Placeholder("GunService").Label("gRPC Service Name").Font("monospace").ReadOnly(d.saving)
		})
	}
}

func manualField(c *ui.Context, label string, control func()) {
	ui.Column(c).Gap(4).Children(func() {
		env.Text(c, env.TextCaption, label).TextColor(env.Tokens(c).Muted)
		control()
	})
}

// manualRow sets fields side by side, their controls in one line whatever
// the labels take.
func manualRow(c *ui.Context, fn func()) ui.Element {
	return ui.Row(c).Gap(8).FillWidth().AlignItems(ui.End).Children(fn)
}

// manualCell is a field's place in a manualRow: width wide, or, 0, a share
// of what is left.
func manualCell(c *ui.Context, width float32, fn func()) {
	col := ui.Column(c)
	if width > 0 {
		col.Width(width).Shrink(0)
	} else {
		col.Grow(1).Shrink(1).Basis(0).MinWidth(0)
	}
	col.Children(fn)
}

// manualOption is a form's yes or no: what it is on the left and its switch on
// the right. A press on the words flips it too.
func manualOption(c *ui.Context, on *bool, label string, disabled bool) {
	ui.Row(c.Key(label)).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
		flip := func() { *on = !*on }
		// the switch says the label to screen readers
		words := ui.Column(c).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).Justify(ui.Center).
			AccessHidden(true).Disabled(disabled).Cursor(ui.CursorPointer).KeepFocus().OnClick(flip)
		words.Children(func() { env.Text(c, env.TextBody, label) })
		env.Switch(c, env.SwitchRow, env.SwitchOf(*on), label, flip).Disabled(disabled).Shrink(0)
	})
}

// manualAdvanced shows fn's fields under a title that opens and closes them.
func manualAdvanced(c *ui.Context, title string, open *bool, fn func()) {
	ui.Column(c.Key("advanced")).Gap(8).Children(func() {
		parts := ui.CollapsibleBase(c, open)
		parts.Trigger.Gap(6).MinHeight(env.Sizes(c).Control).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		parts.Trigger.Children(func() {
			ui.Icon(c, env.Icon("chevron")).Size(10, 10).Rotate(90 * parts.Progress()).TextColor(env.Tokens(c).Muted)
			env.Text(c, env.TextControl, title).Shrink(1)
		})
		parts.Panel(func() {
			ui.Column(c).Gap(12).Children(fn)
		})
	})
}

func (d *manualNodeDialog) toModel() (model.ManualNode, error) {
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
	}, nil
}

// checkManualNode finds the first input that profile.ValidateManualNode or
// the service would refuse. What no one input answers for (TUIC's password
// or token) is left to them.
func (p *Page) checkManualNode(d *manualNodeDialog) fieldError {
	bad := func(key, msg string) fieldError { return fieldError{field: key, msg: msg, focus: true} }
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
	d.saving = true
	p.e.FlushUndo()
	p.e.Then(func() error {
		_, err := p.e.API.SaveManualNode(n)
		return err
	}, func(err error) {
		d.saving = false
		if err != nil {
			d.err = err.Error()
			return
		}
		d.open = false
	})
}
