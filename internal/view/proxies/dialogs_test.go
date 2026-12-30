package proxies

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

var forms = []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone}

// settled is a window of p on the device of form, high enough for a whole form.
func settled(p *Page, form env.Form) *ui.Tester {
	p.e.SetForm(form)
	view := envtest.Themed(form, p.View)
	ready := false
	tt := ui.NewTester(func(c *ui.Context) {
		if ready {
			view(c)
		}
	}, 1000, 2600)
	tt.SetScale(envtest.SketchScale)
	tt.SetWindowHidden(true)
	ready = true
	tt.Frame()
	return tt
}

func leapSecond(tt *ui.Tester) {
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
}

// press presses the control with role and name and lets what it opens come in.
func press(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	clickIn(t, tt, role, name)
	leapSecond(tt)
}

// fill replaces what the field called name holds.
func fill(t *testing.T, tt *ui.Tester, name, value string) {
	t.Helper()
	clickIn(t, tt, ui.RoleTextField, name)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	tt.Frame()
	if a, _ := tt.AccessByRole(ui.RoleTextField, name); !a.Password && a.Value != value {
		t.Fatalf("%s: %q, typed %q", name, a.Value, value)
	}
}

// pickMenu chooses option of the row called name, which opens a menu.
func pickMenu(t *testing.T, tt *ui.Tester, name, option string) {
	t.Helper()
	clickIn(t, tt, ui.RoleMenuButton, name)
	if err := tt.ChooseMenuItem(option); err != nil {
		t.Fatalf("%s: %v: %q", name, err, tt.Menu())
	}
	leapSecond(tt)
}

// pickRow chooses option of the row called name, which opens a list: by its
// search field, as the list is not high enough for all its options.
func pickRow(t *testing.T, tt *ui.Tester, name, option string) {
	t.Helper()
	press(t, tt, ui.RolePopUpButton, name)
	var search ui.Rect // the list's comes after the page's
	for _, a := range tt.AccessAll() {
		if a.Search {
			search = a.Bounds
		}
	}
	tt.ClickAt(search.X+search.W/2, search.Y+search.H/2)
	tt.Type(option)
	leapSecond(tt)
	press(t, tt, ui.RoleRadio, option)
}

// step is one thing done in the form: typed into a field, chosen of a few,
// switched or, for advanced options, unfolded.
type step struct {
	what         byte // 't', 'c', 's', 'o'
	label, value string
}

// protocolSteps fill in every field each protocol has, in the order they are
// shown in, and nodes are what that saves.
var protocolSteps = []struct {
	label string
	steps []step
	node  model.ManualNode
}{
	{"SOCKS5", []step{{'t', "用户名（可选）", "me"}, {'t', "密码（可选）", "pw"}, {'s', "启用 UDP", ""}, {'s', "启用 TLS", ""}, {'s', "跳过证书验证", ""},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeSOCKS5, Username: "me", Password: "pw", TLS: true, SkipCertVerify: true, TFO: true, Smux: true}},
	{"HTTP", []step{{'t', "用户名（可选）", "me"}, {'t', "密码（可选）", "pw"}, {'s', "HTTPS（TLS）", ""}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeHTTP, Username: "me", Password: "pw", TLS: true, SkipCertVerify: true, SNI: "sni", TFO: true, Smux: true}},
	{"Shadowsocks", []step{{'t', "加密方式", "aes-256-gcm"}, {'t', "密码", "pw"}, {'s', "启用 UDP", ""},
		{'o', "高级：插件（obfs / v2ray-plugin）", ""}, {'t', "插件名称（可选）", "obfs"}, {'t', "插件模式", "tls"}, {'t', "插件 Host", "h"},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeSS, Cipher: "aes-256-gcm", Password: "pw", Plugin: "obfs", PluginMode: "tls", PluginHost: "h", TFO: true, Smux: true}},
	{"VMess", []step{{'t', "UUID", "u"}, {'t', "加密方式", "none"}, {'t', "AlterID", "7"}, {'s', "启用 UDP", ""}, {'s', "启用 TLS", ""},
		{'s', "跳过证书验证", ""}, {'t', "SNI / ServerName", "sni"}, {'t', "客户端指纹（可选）", "chrome"},
		{'c', "传输方式", "ws"}, {'t', "WS 路径（可选）", "/p"}, {'t', "WS Host", "h"},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeVMess, UUID: "u", Cipher: "none", AlterID: 7, TLS: true, SkipCertVerify: true, SNI: "sni",
			ClientFingerprint: "chrome", Network: "ws", WSPath: "/p", WSHost: "h", TFO: true, Smux: true}},
	{"VLESS", []step{{'t', "UUID", "u"}, {'t', "流控（Flow，可选）", "f"}, {'t', "数据包编码（可选）", "xudp"}, {'s', "启用 UDP", ""}, {'s', "启用 TLS", ""},
		{'s', "跳过证书验证", ""}, {'t', "SNI / ServerName", "sni"}, {'t', "客户端指纹（可选）", "chrome"},
		{'c', "传输方式", "grpc"}, {'t', "gRPC Service Name", "g"},
		{'o', "高级：Reality", ""}, {'t', "Public Key", "pk"}, {'t', "Short ID", "ab"},
		{'s', "TCP Fast Open", ""}},
		model.ManualNode{Type: model.ProxyTypeVLESS, UUID: "u", Flow: "f", PacketEncoding: "xudp", SkipCertVerify: true, SNI: "sni",
			ClientFingerprint: "chrome", Network: "grpc", GRPCServiceName: "g", RealityPublicKey: "pk", RealityShortID: "ab", TFO: true}},
	{"Trojan", []step{{'t', "密码", "pw"}, {'s', "启用 UDP", ""}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"},
		{'t', "客户端指纹（可选）", "chrome"}, {'t', "ALPN（逗号分隔，可选）", "h2, h3"},
		{'c', "传输方式", "ws"}, {'t', "WS 路径（可选）", "/p"}, {'t', "WS Host", "h"},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeTrojan, Password: "pw", TLS: true, SkipCertVerify: true, SNI: "sni", ClientFingerprint: "chrome",
			ALPN: []string{"h2", "h3"}, Network: "ws", WSPath: "/p", WSHost: "h", TFO: true, Smux: true}},
	{"Trojan Go", []step{{'t', "密码", "pw"}, {'s', "启用 UDP", ""}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"},
		{'t', "客户端指纹（可选）", "chrome"}, {'t', "ALPN（逗号分隔，可选）", "h2"},
		{'c', "传输方式", "grpc"}, {'t', "gRPC Service Name", "g"},
		{'s', "启用 Shadowsocks 二次加密（ss-opts）", ""}, {'c', "SS 加密方式", "chacha20-ietf-poly1305"}, {'t', "SS 密码", "ss"},
		{'s', "TCP Fast Open", ""}, {'s', "多路复用 (Smux)", ""}},
		model.ManualNode{Type: model.ProxyTypeTrojanGo, Password: "pw", TLS: true, SkipCertVerify: true, SNI: "sni", ClientFingerprint: "chrome",
			ALPN: []string{"h2"}, Network: "grpc", GRPCServiceName: "g", SSOptsEnabled: true, SSOptsMethod: "chacha20-ietf-poly1305", SSOptsPassword: "ss", TFO: true, Smux: true}},
	{"Hysteria2", []step{{'t', "密码", "pw"}, {'t', "跳跃端口（可选）", "1-2"}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"},
		{'o', "高级：带宽限制、混淆（obfs）、ALPN", ""}, {'t', "上行带宽（可选）", "1 Mbps"}, {'t', "下行带宽（可选）", "2 Mbps"},
		{'t', "混淆类型（可选）", "salamander"}, {'t', "混淆密码（可选）", "op"}, {'t', "ALPN（逗号分隔，可选）", "h3"}},
		model.ManualNode{Type: model.ProxyTypeHysteria2, Password: "pw", Ports: "1-2", SkipCertVerify: true, SNI: "sni",
			Up: "1 Mbps", Down: "2 Mbps", Obfs: "salamander", ObfsPassword: "op", ALPN: []string{"h3"}}},
	{"Hysteria", []step{{'t', "上行带宽（必填）", "1 Mbps"}, {'t', "下行带宽（必填）", "2 Mbps"}, {'t', "认证密钥（auth-str）", "a"},
		{'t', "混淆密钥（obfs，可选）", "o"}, {'c', "传输协议", "faketcp"}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"}},
		model.ManualNode{Type: model.ProxyTypeHysteria, Up: "1 Mbps", Down: "2 Mbps", AuthStr: "a", Obfs: "o", Protocol: "faketcp", SkipCertVerify: true, SNI: "sni"}},
	{"TUIC", []step{{'t', "UUID（TUIC v5）", "u"}, {'t', "密码（TUIC v5）", "pw"}, {'t', "Token（仅 TUIC v4，可选）", "tk"},
		{'c', "拥塞控制", "cubic"}, {'c', "UDP 转发模式", "quic"}, {'s', "Reduce RTT", ""},
		{'s', "跳过证书验证", ""}, {'s', "禁用 SNI", ""}, {'t', "SNI", "sni"}, {'t', "ALPN（逗号分隔，可选）", "h3"}},
		model.ManualNode{Type: model.ProxyTypeTUIC, UUID: "u", Password: "pw", Token: "tk", CongestionController: "cubic", UDPRelayMode: "quic",
			ReduceRTT: true, SkipCertVerify: true, DisableSNI: true, SNI: "sni", ALPN: []string{"h3"}}},
	{"AnyTLS", []step{{'t', "密码", "pw"}, {'s', "启用 UDP", ""}, {'s', "跳过证书验证", ""}, {'t', "SNI", "sni"}, {'t', "客户端指纹（可选）", "chrome"},
		{'o', "高级：ALPN、会话保活", ""}, {'t', "ALPN（逗号分隔，可选）", "h2"}, {'t', "检测间隔（秒）", "3"}, {'t', "空闲超时（秒）", "4"}, {'t', "最小空闲会话", "5"},
		{'s', "TCP Fast Open", ""}},
		model.ManualNode{Type: model.ProxyTypeAnyTLS, Password: "pw", TLS: true, SkipCertVerify: true, SNI: "sni", ClientFingerprint: "chrome",
			ALPN: []string{"h2"}, IdleSessionCheckInterval: 3, IdleSessionTimeout: 4, MinIdleSession: 5, TFO: true}},
}

// TestAddEveryProtocol: a node of every protocol is added in the form alone,
// from the header's menu to 保存, with every field the protocol has; no field
// is there that is not filled in here.
func TestAddEveryProtocol(t *testing.T) {
	if len(protocolSteps) != 11 || len(protoOptions) != 11 {
		t.Fatalf("%d protocols, the form has %d", len(protocolSteps), len(protoOptions))
	}
	for i, x := range protocolSteps {
		form := forms[i%len(forms)]
		t.Run(x.label, func(t *testing.T) {
			api := fake.NewInstant()
			e, toasts := testEnv(api)
			p := New(e)
			tt := settled(p, form)
			if form == env.FormPhone { // whose header is the window's: TestPhoneProxies
				p.addManualNode()
				tt.Frame()
			} else {
				clickIn(t, tt, ui.RoleMenuButton, "添加节点")
				if err := tt.ChooseMenuItem("手动填写…"); err != nil {
					t.Fatal(err)
				}
			}
			tt.Advance(time.Second)
			tt.Frame()
			if a := firstField(tt); a.Name != "协议" {
				t.Errorf("the first row is %q", a.Name)
			}
			if p.manual.typ != protoOptionForType(x.node.Type).typ {
				pickRow(t, tt, "协议", x.label)
			}
			if a, ok := tt.AccessByRole(ui.RolePopUpButton, "协议"); !ok || a.Value != x.label {
				t.Fatalf("the protocol is %q (%v)", a.Value, ok)
			}
			seen := []string{"协议", "节点名称", "服务器", "端口"}
			fill(t, tt, "节点名称", "新 "+x.label)
			fill(t, tt, "服务器", "example.com")
			fill(t, tt, "端口", "1234")
			for _, s := range x.steps {
				switch s.what {
				case 't':
					fill(t, tt, s.label, s.value)
				case 'c':
					pickMenu(t, tt, s.label, s.value)
				case 's':
					press(t, tt, ui.RoleSwitch, s.label)
				case 'o':
					press(t, tt, ui.RoleDisclosure, s.label)
				}
				seen = append(seen, s.label)
			}
			if got := fields(tt); !slices.Equal(got, seen) {
				t.Errorf("rows\n%q, filled in\n%q", got, seen)
			}
			press(t, tt, ui.RoleButton, "保存")
			got := api.ManualNodes()
			if len(got) != 1 || p.manual.open || len(*toasts) != 0 {
				t.Fatalf("saved %+v, open %v, %q, %+v, %q", got, p.manual.open, p.manual.err, p.manual.bad, *toasts)
			}
			want := x.node
			want.ID, want.Name, want.Server, want.Port = got[0].ID, "新 "+x.label, "example.com", 1234
			// What the form shows and nobody changed is saved as shown, of all protocols.
			d := manualDefaults(want)
			if !reflect.DeepEqual(got[0], d) {
				t.Errorf("saved\n%+v, want\n%+v", got[0], d)
			}
		})
	}
}

// manualDefaults adds to n what the form of a new node has at first and n
// does not set.
func manualDefaults(n model.ManualNode) model.ManualNode {
	set := func(v *string, def string) {
		if *v == "" {
			*v = def
		}
	}
	set(&n.Protocol, "udp")
	set(&n.CongestionController, "bbr")
	set(&n.UDPRelayMode, "native")
	set(&n.SSOptsMethod, "aes-128-gcm")
	return n
}

// fields are the names of the rows of the dialog that hold a value, from the
// top.
func fields(tt *ui.Tester) []string {
	var dialog ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleDialog {
			dialog = a.Bounds
		}
	}
	var all []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		switch a.Role {
		case ui.RoleTextField, ui.RoleSwitch, ui.RolePopUpButton, ui.RoleMenuButton, ui.RoleDisclosure:
			if a.Bounds.X > dialog.X && a.Bounds.X < dialog.X+dialog.W && a.Bounds.Y > dialog.Y {
				all = append(all, a)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b ui.AccessInfo) int { return int(a.Bounds.Y - b.Bounds.Y) })
	names := make([]string, len(all))
	for i, a := range all {
		names[i] = a.Name
	}
	return names
}

func firstField(tt *ui.Tester) ui.AccessInfo {
	names := fields(tt)
	if len(names) == 0 {
		return ui.AccessInfo{}
	}
	return ui.AccessInfo{Name: names[0]}
}

// filledNode has something in every field of a node, whether its protocol
// has it or not.
func filledNode(typ string) model.ManualNode {
	var n model.ManualNode
	v := reflect.ValueOf(&n).Elem()
	for i := range v.NumField() {
		switch f := v.Field(i); f.Kind() {
		case reflect.String:
			f.SetString("x" + v.Type().Field(i).Name)
		case reflect.Int:
			f.SetInt(int64(100 + i))
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{"one", "two, and a half"}))
		default:
			panic(v.Type().Field(i).Name)
		}
	}
	n.Type = typ
	return n
}

// TestEditKeepsTheRest: a stored node that is opened and saved is what it was,
// also in the fields its protocol does not show, in those with a value the form
// does not offer and in those that are not set; and one field that is changed
// changes only itself.
func TestEditKeepsTheRest(t *testing.T) {
	for _, o := range protoOptions {
		for what, n := range map[string]model.ManualNode{
			"full": filledNode(o.typ),
			"bare": {ID: "id", Name: "n", Type: o.typ, Server: "s", Port: 1},
		} {
			e, _ := testEnv(fake.NewInstant())
			p := New(e)
			p.openManualNode(n)
			if got, err := p.manual.toModel(); err != nil || !reflect.DeepEqual(got, n) {
				t.Errorf("%s, %s: saved\n%+v (%v), was\n%+v", o.label, what, got, err, n)
			}
			if p.manual.fields() != *p.manual.orig {
				t.Errorf("%s, %s: an untouched form counts as changed", o.label, what)
			}
			want := n
			want.Server = "other"
			p.manual.server = "other"
			if got, err := p.manual.toModel(); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s, %s: with another server\n%+v (%v), want\n%+v", o.label, what, got, err, want)
			}
		}
	}

	// Through to the service, with the button.
	api := fake.NewInstant()
	n := filledNode(model.ProxyTypeTUIC)
	n.ID, n.CongestionController = "", ""
	n, err := api.SaveManualNode(n)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	tt := settled(p, env.FormDesktop)
	p.openManualNode(n)
	tt.Frame()
	tt.Advance(time.Second)
	if a, _ := tt.AccessByRole(ui.RoleMenuButton, "拥塞控制"); a.Value != "默认" {
		t.Errorf("an unset congestion control shows as %q", a.Value)
	}
	press(t, tt, ui.RoleButton, "保存")
	if got := api.ManualNodes(); p.manual.open || len(got) != 1 || !reflect.DeepEqual(got[0], n) {
		t.Errorf("saved\n%+v, was\n%+v", got, n)
	}
}

// TestSwitchProtocol: a new node has what its protocol starts with, whichever
// was looked at before. A stored one keeps what is on, but not what only the
// protocol it leaves shows.
func TestSwitchProtocol(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	for _, o := range protoOptions {
		p.addManualNode()
		for _, between := range protoOptions {
			p.manual.applyProtoSwitch(between)
		}
		p.manual.applyProtoSwitch(o)
		n, err := p.manual.toModel()
		def := manualDefaults(defaultManualNodeForType(o.typ))
		def.Cipher = n.Cipher // of the last that has one
		if def.Network == "" {
			def.Network = n.Network
		}
		if err != nil || !reflect.DeepEqual(n, def) {
			t.Errorf("%s:\n%+v (%v), want\n%+v", o.label, n, err, def)
		}
	}
	p.openManualNode(model.ManualNode{ID: "id", Type: model.ProxyTypeTrojanGo, Port: 1, SSOptsEnabled: true, SkipCertVerify: true})
	p.manual.applyProtoSwitch(protoOptionForType(model.ProxyTypeTrojan))
	if n, _ := p.manual.toModel(); n.SSOptsEnabled || !n.SkipCertVerify {
		t.Errorf("from Trojan Go to Trojan: %+v", n)
	}
}

// TestProtocolByMistake: a protocol chosen by mistake costs nothing. Back at the
// one before, an imported node and a stored one are what they were, and a new
// one has the switches as the user had set them.
func TestProtocolByMistake(t *testing.T) {
	for _, x := range []struct{ name, text, proto, other string }{
		{"socks5 with tls, no udp", "- {name: a, type: socks5, server: s, port: 1, tls: true, skip-cert-verify: true}", "SOCKS5", "HTTP"},
		{"http with tls", "- {name: a, type: http, server: s, port: 1, tls: true, sni: x.com, username: u, password: p}", "HTTP", "SOCKS5"},
		{"vmess with tls", "- {name: a, type: vmess, server: s, port: 443, uuid: u, alterId: 0, cipher: auto, udp: true, tls: true, servername: x.com, network: ws}", "VMess", "VLESS"},
		{"vmess at another's port", "- {name: a, type: vmess, server: s, port: 1080, uuid: u, alterId: 0, cipher: aes-128-gcm, tls: true}", "VMess", "SOCKS5"},
		{"vless without tls", "- {name: a, type: vless, server: s, port: 80, uuid: u, udp: false, tls: false, network: ws}", "VLESS", "VMess"},
		{"ss without udp", "- {name: a, type: ss, server: s, port: 80, password: u, udp: false, cipher: aes-256-gcm}", "Shadowsocks", "VMess"},
	} {
		t.Run(x.name, func(t *testing.T) {
			api := fake.NewInstant()
			e, _ := testEnv(api)
			p := New(e)
			tt := settled(p, env.FormDesktop)
			tt.SetClipboard(x.text)
			clickIn(t, tt, ui.RoleMenuButton, "添加节点")
			if err := tt.ChooseMenuItem("从剪贴板导入"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			tt.Frame()
			was, err := p.manual.toModel()
			if err != nil || !p.manual.open {
				t.Fatalf("open %v, %v", p.manual.open, err)
			}
			for _, to := range []string{x.proto, x.other, "Trojan", x.proto} {
				pickRow(t, tt, "协议", to)
			}
			if p.manual.fields() != *p.manual.orig {
				t.Error("the form counts as changed")
			}
			press(t, tt, ui.RoleButton, "保存")
			got := api.ManualNodes()
			if len(got) != 1 {
				t.Fatalf("not saved: %+v, %q", p.manual.bad, p.manual.err)
			}
			was.ID = got[0].ID
			if !reflect.DeepEqual(got[0], was) {
				t.Errorf("saved\n%+v, imported\n%+v", got[0], was)
			}
			// Stored, it is as safe.
			p.openManualNode(got[0])
			for _, to := range []string{x.other, "Trojan Go", "TUIC", x.proto} {
				for _, o := range protoOptions {
					if o.label == to {
						p.manual.applyProtoSwitch(o)
					}
				}
			}
			n, _ := p.manual.toModel()
			if !reflect.DeepEqual(n, got[0]) {
				t.Errorf("edited\n%+v, stored\n%+v", n, got[0])
			}
		})
	}

	// The user's own switches, and what the other protocol starts with.
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := settled(p, env.FormDesktop)
	p.addManualNode()
	tt.Frame()
	tt.Advance(time.Second)
	press(t, tt, ui.RoleSwitch, "启用 UDP")
	press(t, tt, ui.RoleSwitch, "启用 TLS")
	pickRow(t, tt, "协议", "VMess")
	if d := p.manual; !d.udp || d.tls {
		t.Errorf("VMess starts with UDP %v, TLS %v", d.udp, d.tls)
	}
	pickRow(t, tt, "协议", "SOCKS5")
	if d := p.manual; d.udp || !d.tls {
		t.Errorf("back at SOCKS5: UDP %v, TLS %v", d.udp, d.tls)
	}
	pickRow(t, tt, "协议", "Trojan Go")
	press(t, tt, ui.RoleSwitch, "启用 Shadowsocks 二次加密（ss-opts）")
	pickRow(t, tt, "协议", "Trojan")
	if p.manual.ssOptsEnabled {
		t.Error("Trojan has ss-opts")
	}
	pickRow(t, tt, "协议", "Trojan Go")
	if !p.manual.ssOptsEnabled {
		t.Error("back at Trojan Go ss-opts are off")
	}
}

// TestSaveNeedsNameAndServer: 保存 waits for the name and the server, blanks
// being none; an error of the service goes over the buttons, and with the next
// change.
func TestSaveNeedsNameAndServer(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := settled(p, env.FormDesktop)
	p.addManualNode()
	tt.Frame()
	tt.Advance(time.Second)
	saveOff := func(want bool) {
		t.Helper()
		if a, ok := tt.AccessByRole(ui.RoleButton, "保存"); !ok || a.Disabled != want {
			t.Errorf("保存 with the name %q and the server %q: %+v (%v), want disabled %v", p.manual.name, p.manual.server, a, ok, want)
		}
	}
	saveOff(true)
	fill(t, tt, "服务器", "example.com")
	saveOff(true)
	fill(t, tt, "节点名称", " ")
	saveOff(true)
	fill(t, tt, "节点名称", "n")
	saveOff(false)
	fill(t, tt, "服务器", " ")
	saveOff(true)
	fill(t, tt, "服务器", "example.com")
	saveOff(false)
	p.manual.err = "存不下"
	tt.Frame()
	if !tt.HasText("存不下") {
		t.Fatalf("no error: %q", tt.Texts())
	}
	fill(t, tt, "节点名称", "m")
	tt.Frame()
	if p.manual.err != "" {
		t.Errorf("the error stays: %q", p.manual.err)
	}
}

// chainPage has two chains: 中转, in force, and 备用, which is off.
func chainPage(t *testing.T, form env.Form) (*Page, *fake.Fake, *ui.Tester) {
	t.Helper()
	api := fake.NewInstant()
	if _, err := api.SetProxyChains([]model.ProxyChain{
		{Name: "中转", Hops: []string{"香港 01", "东京 03"}, Enabled: true},
		{Name: "备用", Hops: []string{"东京 03", "香港 01"}},
	}); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	tt := settled(p, form)
	p.openChains()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	return p, api, tt
}

// openRow presses the row of a chain on the words of its lower line.
func openRow(t *testing.T, tt *ui.Tester, chain string) {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleButton, chain)
	if !ok {
		t.Fatalf("no row %q", chain)
	}
	tt.ClickAt(a.Bounds.X+30, a.Bounds.Y+a.Bounds.H*0.7)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
}

func dialogTitle(tt *ui.Tester) string {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleDialog {
			return a.Name
		}
	}
	return ""
}

// TestChainLayers: the list and the editor are two layers of one dialog. The
// arrow leads back, and loses no change without asking.
func TestChainLayers(t *testing.T) {
	for _, form := range forms {
		p, api, tt := chainPage(t, form)
		if got := dialogTitle(tt); got != "链式代理" {
			t.Fatalf("form %d: the dialog is %q", form, got)
		}
		openRow(t, tt, "备用")
		if got := dialogTitle(tt); got != "编辑链路" || !p.chains.editing || p.chains.draft.name != "备用" {
			t.Fatalf("form %d: the row opens %q, %+v", form, got, p.chains.draft)
		}
		// nothing is changed: the arrow asks nothing
		press(t, tt, ui.RoleButton, "返回")
		if got := dialogTitle(tt); got != "链式代理" || p.chains.editing {
			t.Fatalf("form %d: the arrow leads to %q", form, got)
		}

		openRow(t, tt, "备用")
		fill(t, tt, "名称", "备用二")
		// the list of nodes is a layer of its own on a phone: what was typed waits
		pickRow(t, tt, "落地", "美国 05")
		if d := p.chains.draft; d.name != "备用二" || d.hops[1] != "美国 05" {
			t.Fatalf("form %d: after choosing a hop: %+v", form, d)
		}
		press(t, tt, ui.RoleButton, "返回")
		if !p.chains.editing || !tt.HasText("放弃修改？") {
			t.Fatalf("form %d: the arrow does not ask: %q", form, tt.Texts())
		}
		press(t, tt, ui.RoleButton, "继续编辑")
		if d := p.chains.draft; !p.chains.editing || d.name != "备用二" || d.hops[1] != "美国 05" {
			t.Fatalf("form %d: 继续编辑 leaves %+v", form, d)
		}
		press(t, tt, ui.RoleButton, "保存")
		if got := api.ProxyChains(); p.chains.editing || !p.chains.open || got[1].Name != "备用二" || !slices.Equal(got[1].Hops, []string{"东京 03", "美国 05"}) {
			t.Fatalf("form %d: saved %+v, %q", form, got, p.chains.err)
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "备用二"); !ok {
			t.Errorf("form %d: not in the list: %q", form, tt.Texts())
		}

		openRow(t, tt, "备用二")
		fill(t, tt, "名称", "不要")
		press(t, tt, ui.RoleButton, "返回")
		press(t, tt, ui.RoleButton, "放弃")
		if p.chains.editing || !p.chains.open || api.ProxyChains()[1].Name != "备用二" {
			t.Errorf("form %d: after 放弃: editing %v, open %v", form, p.chains.editing, p.chains.open)
		}
		// the row adds one, and 取消 leads back to the list without asking
		press(t, tt, ui.RoleButton, "新建链路")
		fill(t, tt, "名称", "不要")
		press(t, tt, ui.RoleButton, "取消")
		if p.chains.editing || !p.chains.open || len(api.ProxyChains()) != 2 {
			t.Errorf("form %d: after 取消: editing %v, open %v", form, p.chains.editing, p.chains.open)
		}
	}
}

// TestChainEditorOpenedByItself: from the page the editor opens alone, and 取消
// leads back to the page.
func TestChainEditorOpenedByItself(t *testing.T) {
	p, _, tt := chainPage(t, env.FormDesktop)
	p.chains.open = false
	tt.Frame()
	tt.Advance(time.Second)
	p.newChain("", "香港 01")
	tt.Frame()
	tt.Advance(time.Second)
	press(t, tt, ui.RoleButton, "取消")
	if p.chains.open {
		t.Error("取消 leads to a list nobody opened")
	}
}

// TestChainRowControls: the switch and the ⋯ of a chain's row do their own, not
// what the row does, which its name does too.
func TestChainRowControls(t *testing.T) {
	p, api, tt := chainPage(t, env.FormDesktop)
	press(t, tt, ui.RoleSwitch, "启用 备用")
	if p.chains.editing || !api.ProxyChains()[1].Enabled {
		t.Fatalf("the switch: editing %v, %+v", p.chains.editing, api.ProxyChains())
	}
	clickIn(t, tt, ui.RoleMenuButton, "更多 备用")
	if got := tt.Menu(); p.chains.editing || !slices.Contains(got, "测试延迟") || !slices.Contains(got, "删除") {
		t.Fatalf("the ⋯: editing %v, menu %q", p.chains.editing, got)
	}
	tt.CloseMenu()
	tt.Advance(time.Second)
	a, _ := tt.AccessByRole(ui.RoleButton, "备用")
	tt.ClickAt(a.Bounds.X+20, a.Bounds.Y+a.Bounds.H*0.3)
	tt.Frame()
	if !p.chains.editing {
		t.Error("the name does not open the chain")
	}
}

// TestChainHopMenu: the ⋯ of a hop moves it and removes it; what cannot be done
// is off.
func TestChainHopMenu(t *testing.T) {
	for _, form := range forms {
		p, _, tt := chainPage(t, form)
		openRow(t, tt, "中转")
		choose := func(hop, item string, want ...string) {
			t.Helper()
			clickIn(t, tt, ui.RoleMenuButton, "更多 "+hop)
			err := tt.ChooseMenuItem(item)
			tt.Advance(time.Second)
			tt.Frame()
			if want == nil {
				if err == nil {
					t.Fatalf("form %d: %s of %s is not off", form, item, hop)
				}
				tt.CloseMenu()
				tt.Advance(time.Second)
				tt.Frame()
			} else if err != nil || !slices.Equal(p.chains.draft.hops, want) {
				t.Fatalf("form %d: %s of %s: %q (%v), want %q", form, item, hop, p.chains.draft.hops, err, want)
			}
		}
		choose("入口", "上移")
		choose("落地", "下移")
		choose("入口", "移除") // a chain has two at least
		choose("入口", "下移", "东京 03", "香港 01")
		choose("落地", "上移", "香港 01", "东京 03")
		press(t, tt, ui.RoleButton, "添加一跳")
		if got := p.chains.draft.hops; !slices.Equal(got, []string{"香港 01", "", "东京 03"}) {
			t.Fatalf("form %d: after 添加一跳: %q", form, got)
		}
		press(t, tt, ui.RoleButton, "保存")
		if a, _ := tt.AccessByRole(ui.RolePopUpButton, "中间 1"); !a.Invalid || !tt.HasText("还没有选择。") || tt.HasText("第 2 跳") {
			t.Fatalf("form %d: the empty hop: %+v, %q", form, a, tt.Texts())
		}
		choose("中间 1", "移除", "香港 01", "东京 03")
		if p.chains.bad != (fieldError{}) {
			t.Errorf("form %d: the error stays: %+v", form, p.chains.bad)
		}
		for range model.ProxyChainMaxHops - 2 {
			press(t, tt, ui.RoleButton, "添加一跳")
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "添加一跳"); ok || len(p.chains.draft.hops) != model.ProxyChainMaxHops {
			t.Errorf("form %d: %d hops, and another can be added: %v", form, len(p.chains.draft.hops), ok)
		}
	}
}

// TestChainHopMended: of two hops that are the same the later one says so, until
// either is changed. A change that mends nothing leaves the error.
func TestChainHopMended(t *testing.T) {
	const twice = "「香港 01」在链路里出现了两次。"
	for _, form := range forms {
		p, _, tt := chainPage(t, form)
		openRow(t, tt, "中转")
		wrong := func(hop string) bool {
			a, _ := tt.AccessByRole(ui.RolePopUpButton, hop)
			return a.Invalid
		}
		for _, change := range []string{"入口", "落地"} {
			p.chains.draft.hops = []string{"香港 01", "香港 01"}
			tt.Frame()
			press(t, tt, ui.RoleButton, "保存")
			if !wrong("落地") || !tt.HasText(twice) {
				t.Fatalf("form %d: no error: %+v", form, p.chains.bad)
			}
			pickRow(t, tt, change, "美国 05")
			if wrong("落地") || tt.HasText(twice) {
				t.Errorf("form %d: after another %s the error stays: %+v", form, change, p.chains.bad)
			}
		}
		p.chains.draft.hops = []string{"", ""}
		tt.Frame()
		press(t, tt, ui.RoleButton, "保存")
		pickRow(t, tt, "落地", "美国 05")
		if !wrong("入口") {
			t.Errorf("form %d: the entry is empty still, and no longer says so", form)
		}
	}
}

// TestChainHopGone: a hop whose node is gone still says which it was, in the
// row and in its list.
func TestChainHopGone(t *testing.T) {
	p, _, tt := chainPage(t, env.FormDesktop)
	openRow(t, tt, "中转")
	p.chains.draft.hops[0] = "走了"
	tt.Frame()
	if a, _ := tt.AccessByRole(ui.RolePopUpButton, "入口"); a.Value != "走了" {
		t.Errorf("the row says %q", a.Value)
	}
	press(t, tt, ui.RolePopUpButton, "入口")
	if a, ok := tt.AccessByRole(ui.RoleRadio, "走了"); !ok || !a.Checked {
		t.Errorf("in the list: %+v (%v)", a, ok)
	}
	press(t, tt, ui.RoleRadio, "香港 02")
	if got := p.chains.draft.hops[0]; got != "香港 02" {
		t.Errorf("chose %q", got)
	}
}

// TestChainTestRow: a chain in force is tested in its editor, which says what
// it measured; one that is changed is not, and says why.
func TestChainTestRow(t *testing.T) {
	p, _, tt := chainPage(t, env.FormDesktop)
	openRow(t, tt, "中转")
	press(t, tt, ui.RoleButton, "测试延迟")
	ms := ""
	for _, s := range tt.Texts() {
		if strings.HasSuffix(s, " ms") {
			ms = s
		}
	}
	if a, _ := tt.AccessByRole(ui.RoleButton, "测试延迟"); a.Disabled || ms == "" {
		t.Errorf("in force: %+v, %q", a, tt.Texts())
	}
	p.chains.draft.enabled = false
	tt.Frame()
	if a, _ := tt.AccessByRole(ui.RoleButton, "测试延迟"); !a.Disabled {
		t.Errorf("changed: %+v", a)
	}
}

// TestGroupMenuAddsNode: 添加节点 of a group's menu opens the form, not a menu
// of its own.
func TestGroupMenuAddsNode(t *testing.T) {
	api := fake.NewInstant()
	if _, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	tt := settled(p, env.FormDesktop)
	if err := tt.RightClick("手动节点"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("添加节点"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	if !p.manual.open || p.manual.id != "" {
		t.Errorf("open %v, %q", p.manual.open, p.manual.id)
	}
}
