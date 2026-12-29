package proxies

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func TestManualNodeDialogAllProtocolsAndCRUD(t *testing.T) {
	api := fake.NewInstant()
	e, toasts := testEnv(api)
	p := New(e)
	tt := envtest.NewSketchTester(t, p.View, 900, 720)

	if err := tt.Click("添加节点"); err != nil {
		t.Fatalf("click 添加节点: %v", err)
	}
	if menu := tt.Menu(); !slices.Equal(menu, []string{"从剪贴板导入", "手动填写…"}) {
		t.Fatalf("unexpected menu items: %q", menu)
	}
	if err := tt.ChooseMenuItem("手动填写…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if first := protoOptions[0]; !p.manual.open || p.manual.typ != first.typ || p.manual.port != first.defaultPort {
		t.Fatalf("expected the form of the first protocol, got open=%v typ=%q port=%q", p.manual.open, p.manual.typ, p.manual.port)
	}

	// Verify all 11 supported protocols are selectable and switch cleanly.
	for _, opt := range protoOptions {
		p.manual.applyProtoSwitch(opt)
		tt.Frame()
		if !tt.HasText(opt.label) {
			t.Fatalf("expected protocol label %q in dialog", opt.label)
		}
	}

	// Fill and save a Shadowsocks node.
	p.manual.applyProtoSwitch(protoOptionForType(model.ProxyTypeSS))
	p.manual.name = "manual-ss-hk"
	p.manual.server = "1.2.3.4"
	p.manual.port = "8388"
	p.manual.cipher = "aes-128-gcm"
	p.manual.password = "secret"
	p.saveManualNode()
	tt.Frame()

	if p.manual.open {
		t.Fatalf("expected dialog to close after save, err=%q", p.manual.err)
	}
	nodes := api.ManualNodes()
	if len(nodes) != 1 || nodes[0].Name != "manual-ss-hk" {
		t.Fatalf("ManualNodes = %+v", nodes)
	}
	// the saved node shows on the page: nothing else is said
	if len(*toasts) != 0 {
		t.Fatalf("toasts after save: %v", *toasts)
	}

	// Open edit dialog and update port.
	p.openManualNode(nodes[0])
	tt.Frame()
	p.manual.port = "9388"
	p.saveManualNode()
	tt.Frame()
	if got := api.ManualNodes(); len(got) != 1 || got[0].Port != 9388 {
		t.Fatalf("edited ManualNodes = %+v", got)
	}

	// Delete node.
	p.deleteManualNode(api.ManualNodes()[0].ID, api.ManualNodes()[0].Name)
	p.e.FlushUndo() // the time to take it back is over
	tt.Frame()
	if got := api.ManualNodes(); len(got) != 0 {
		t.Fatalf("expected 0 nodes after delete, got %+v", got)
	}
}

func TestManualNodeImportFromClipboard(t *testing.T) {
	api := fake.NewInstant()
	e, _ := testEnv(api)
	var notes []env.Note
	e.Notify = func(n env.Note) { notes = append(notes, n) }
	refused := func(why string) bool {
		n := notes[len(notes)-1]
		return n.Level == env.Attention && n.Title == "节点没有导入" && n.Detail == why && n.Raw == ""
	}
	p := New(e)
	tt := envtest.NewSketchTester(t, p.View, 900, 720)

	// 1. Empty clipboard shows error toast and keeps dialog closed.
	tt.SetClipboard("   ")
	if err := tt.Click("添加节点"); err != nil {
		t.Fatalf("click 添加节点: %v", err)
	}
	if err := tt.ChooseMenuItem("从剪贴板导入"); err != nil {
		t.Fatalf("choose 从剪贴板导入: %v", err)
	}
	tt.Frame()
	if p.manual.open {
		t.Fatal("expected dialog to remain closed for empty clipboard")
	}
	if len(notes) == 0 || !refused("剪贴板为空") {
		t.Fatalf("expected empty clipboard toast, got %+v", notes)
	}

	// 2. Unrecognized text shows unsupported format toast.
	tt.SetClipboard("not a proxy link")
	if err := tt.Click("添加节点"); err != nil {
		t.Fatalf("click 添加节点: %v", err)
	}
	if err := tt.ChooseMenuItem("从剪贴板导入"); err != nil {
		t.Fatalf("choose 从剪贴板导入: %v", err)
	}
	tt.Frame()
	if p.manual.open {
		t.Fatal("expected dialog to remain closed for invalid clipboard")
	}
	if !refused("剪贴板中没有可识别的节点信息") {
		t.Fatalf("expected unsupported format toast, got %+v", notes)
	}

	// 3. Valid VLESS Reality URI opens edit modal prefilled, allows edit, and saves.
	tt.SetClipboard("vless://22222222-2222-2222-2222-222222222222@vless.example.com:443?flow=xtls-rprx-vision&security=reality&sni=cdn.example.com&fp=chrome&pbk=pubkey123&sid=abcd#Clipboard%20VLESS")
	if err := tt.Click("添加节点"); err != nil {
		t.Fatalf("click 添加节点: %v", err)
	}
	if err := tt.ChooseMenuItem("从剪贴板导入"); err != nil {
		t.Fatalf("choose 从剪贴板导入: %v", err)
	}
	tt.Frame()
	if !p.manual.open {
		t.Fatal("expected edit modal to open after clipboard import")
	}
	if p.manual.typ != model.ProxyTypeVLESS || p.manual.name != "Clipboard VLESS" ||
		p.manual.server != "vless.example.com" || p.manual.port != "443" ||
		p.manual.uuid != "22222222-2222-2222-2222-222222222222" ||
		p.manual.flow != "xtls-rprx-vision" || p.manual.sni != "cdn.example.com" ||
		p.manual.realityPublicKey != "pubkey123" || p.manual.realityShortID != "abcd" ||
		!p.manual.advanced {
		t.Fatalf("unexpected prefilled dialog state: %+v", p.manual)
	}
	p.manual.name = "Clipboard VLESS Edited"
	p.saveManualNode()
	tt.Frame()
	if p.manual.open {
		t.Fatalf("expected dialog to close after save, err=%q", p.manual.err)
	}
	nodes := api.ManualNodes()
	if len(nodes) != 1 || nodes[0].Name != "Clipboard VLESS Edited" || nodes[0].RealityPublicKey != "pubkey123" {
		t.Fatalf("ManualNodes = %+v", nodes)
	}

	// 4. Clash YAML snippet opens edit modal prefilled and saves cleanly.
	tt.SetClipboard("- name: yaml-ss\n  type: ss\n  server: ss.example.com\n  port: 8388\n  cipher: aes-128-gcm\n  password: pw")
	if err := tt.Click("添加节点"); err != nil {
		t.Fatalf("click 添加节点: %v", err)
	}
	if err := tt.ChooseMenuItem("从剪贴板导入"); err != nil {
		t.Fatalf("choose 从剪贴板导入: %v", err)
	}
	tt.Frame()
	if !p.manual.open || p.manual.typ != model.ProxyTypeSS || p.manual.name != "yaml-ss" || p.manual.server != "ss.example.com" {
		t.Fatalf("unexpected YAML prefilled state: %+v", p.manual)
	}
	p.saveManualNode()
	tt.Frame()
	if p.manual.open || len(api.ManualNodes()) != 2 {
		t.Fatalf("expected 2 saved nodes, open=%v err=%q nodes=%+v", p.manual.open, p.manual.err, api.ManualNodes())
	}
}

// TestManualNodeDialogDelete: 删除 in the dialog asks nothing, and the node is
// gone for good only once the undo is over.
func TestManualNodeDialogDelete(t *testing.T) {
	api := fake.NewInstant()
	node, err := api.SaveManualNode(model.ManualNode{Name: "东京 VPS", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	e.Confirm = func(title, _, _ string, _ bool, _ func()) { t.Errorf("asked %q", title) }
	p := New(e)
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormDesktop, p.View), 900, 720)
	for _, back := range []bool{true, false} {
		p.openManualNode(node)
		tt.Frame()
		envtest.Pass(tt, time.Second)
		if err := tt.Click("删除"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.manual.open || !e.Undoing(manualUndoKey(node.ID)) || len(api.ManualNodes()) != 1 {
			t.Fatalf("after 删除: open=%v nodes=%v", p.manual.open, api.ManualNodes())
		}
		if back {
			e.UndoLast()
		}
		e.FlushUndo()
		if n := len(api.ManualNodes()); back && n != 1 || !back && n != 0 {
			t.Fatalf("undone=%v: %d nodes", back, n)
		}
	}
}

// TestManualNodeDialogUnsaved: a press outside an edited form asks before it
// loses what was typed.
func TestManualNodeDialogUnsaved(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	p := New(e)
	tt := envtest.NewSketchTester(t, envtest.Themed(env.FormDesktop, p.View), 900, 720)
	p.openAddManualNodeOfType(model.ProxyTypeSS)
	tt.Frame()
	envtest.Pass(tt, time.Second)
	tt.ClickAt(5, 5)
	envtest.Pass(tt, time.Second)
	if p.manual.open {
		t.Fatal("an untouched form stays")
	}
	p.openAddManualNodeOfType(model.ProxyTypeSS)
	tt.Frame()
	envtest.Pass(tt, time.Second)
	p.manual.server = "example.com"
	tt.Frame()
	tt.ClickAt(5, 5)
	envtest.Pass(tt, time.Second)
	if !p.manual.open || !tt.HasText("放弃修改？") {
		t.Fatalf("open=%v texts=%q", p.manual.open, tt.Texts())
	}
}

// TestManualNodeDialogPhoneScroll: on a phone with the keyboard up, every
// protocol's form scrolls to its end, and 保存 stays in sight.
func TestManualNodeDialogPhoneScroll(t *testing.T) {
	const w, h, keyboard, top = 390, 844, 336, 47
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	p := New(e)
	for _, o := range protoOptions {
		tt := envtest.NewSketchTester(t, envtest.Themed(env.FormPhone, p.View), w, h)
		tt.SetInsets(top, 0, keyboard, 0)
		p.openAddManualNodeOfType(o.typ)
		p.manual.advanced = true
		p.manual.network = "ws"
		p.manual.tls = true
		p.manual.ssOptsEnabled = true
		tt.Frame()
		envtest.Pass(tt, time.Second)
		inSight := func(r ui.Rect) bool {
			return r.X >= 0 && r.X+r.W <= w && r.Y >= top && r.Y+r.H <= h-keyboard+0.5
		}
		for range 20 {
			tt.Scroll(w/2, 350, 0, 600)
			envtest.Pass(tt, time.Second)
		}
		var last ui.AccessInfo
		for _, a := range tt.AccessAll() {
			if (a.Role == ui.RoleSwitch || a.Role == ui.RoleTextField) && a.Bounds.Y+a.Bounds.H > last.Bounds.Y+last.Bounds.H {
				last = a
			}
		}
		if !inSight(last.Bounds) {
			t.Errorf("%s: the last field %q is at %+v", o.label, last.Name, last.Bounds)
		}
		if a, ok := tt.AccessByRole(ui.RoleButton, "保存"); !ok || !inSight(a.Bounds) || a.Bounds.H < env.TouchSize {
			t.Errorf("%s: 保存 at %+v (%v)", o.label, a.Bounds, ok)
		}
		p.manual.open = false
	}
}

// TestManualNodeDialogFieldErrors: an error one input answers for shows on it,
// which gets the focus, and goes with the next thing typed there.
func TestManualNodeDialogFieldErrors(t *testing.T) {
	api := fake.NewInstant()
	if _, err := api.SaveManualNode(model.ManualNode{Name: "东京", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080}); err != nil {
		t.Fatal(err)
	}
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		e, _ := testEnv(api)
		e.SetForm(form)
		p := New(e)
		tt := envtest.NewSketchTester(t, envtest.Themed(form, p.View), 390, 700)
		p.openAddManualNodeOfType(model.ProxyTypeTrojanGo)
		tt.Frame()
		envtest.Pass(tt, time.Second)
		d := &p.manual
		d.name, d.server, d.password, d.ssOptsPassword = "n", "example.com", "pw", "pw"
		d.ssOptsEnabled = true
		check := func(label, msg string, break_, mend func()) {
			t.Helper()
			break_()
			tt.Frame()
			if err := tt.Click("保存"); err != nil {
				t.Fatal(err)
			}
			envtest.Pass(tt, time.Second)
			a, ok := tt.AccessByRole(ui.RoleTextField, label)
			if !ok || !a.Invalid || !a.Focused || d.err != "" || !tt.HasText(msg) {
				t.Fatalf("form %d, %s: %+v (%v), form error %q", form, label, a, ok, d.err)
			}
			from := a.Bounds.Y + a.Bounds.H
			if a.Value == "" { // an empty field has it where its text would be
				from = a.Bounds.Y
			}
			if r, ok := tt.Find(msg); !ok || r.Y < from || r.Y+r.H > 700 || r.Y > a.Bounds.Y+a.Bounds.H+20 {
				t.Errorf("form %d, %s: the message is at %+v, the field at %+v", form, label, r, a.Bounds)
			}
			tt.Type("1")
			tt.Frame()
			if a, _ := tt.AccessByRole(ui.RoleTextField, label); a.Invalid || tt.HasText(msg) {
				t.Errorf("form %d, %s: the error stays after typing", form, label)
			}
			mend()
		}
		check("端口", "填 1–65535", func() { d.port = "abc" }, func() { d.port = "443" })
		check("端口", "填 1–65535", func() { d.port = "70000" }, func() { d.port = "443" })
		check("节点名称", "已存在名为「东京」的手动节点，请换一个名称。", func() { d.name = "东京" }, func() { d.name = "n" })
		check("密码", "请填写「密码」。", func() { d.password = "" }, func() { d.password = "pw" })
		check("SS 密码", "请填写「SS 密码」。", func() { d.ssOptsPassword = "" }, func() { d.ssOptsPassword = "pw" })
		if len(api.ManualNodes()) != 1 {
			t.Fatalf("saved: %+v", api.ManualNodes())
		}
		d.open = false
	}
}

// TestManualOptionSize: a yes or no is a row of the height of its device's.
func TestManualOptionSize(t *testing.T) {
	for form, want := range map[env.Form]float32{env.FormDesktop: 44, env.FormTablet: 52, env.FormPhone: 52} {
		e, _ := testEnv(fake.NewInstant())
		e.SetForm(form)
		p := New(e)
		tt := envtest.NewSketchTester(t, envtest.Themed(form, p.View), 900, 900)
		p.openAddManualNodeOfType(model.ProxyTypeSS)
		tt.Frame()
		envtest.Pass(tt, time.Second)
		if a, ok := tt.AccessByRole(ui.RoleSwitch, "启用 UDP"); !ok || a.Bounds.H != want {
			t.Errorf("form %d: %+v (%v), want %v high", form, a.Bounds, ok, want)
		}
	}
}

// TestOptionSwitches: a form's yes or no is a row that is the switch and says
// its state, which a press at its end or on its words flips, and Space; none of
// it while saving. The dialog that holds it closes.
func TestOptionSwitches(t *testing.T) {
	for _, form := range []env.Form{env.FormDesktop, env.FormPhone} {
		e, _ := testEnv(fake.NewInstant())
		e.SetForm(form)
		p := New(e)
		tt := envtest.NewSketchTester(t, envtest.Themed(form, p.View), 390, 844)
		for _, x := range []struct {
			label string
			open  func()
			on    func() bool
			save  func(bool)
			shut  func()
		}{
			{"启用 UDP", func() { p.openAddManualNodeOfType(model.ProxyTypeSS) },
				func() bool { return p.manual.udp }, func(v bool) { p.manual.saving = v }, func() { p.manual.open = false }},
			{"启用这条链路", func() { p.newChain("", "") },
				func() bool { return p.chains.draft.enabled }, func(v bool) { p.chains.saving = v }, func() { p.chains.open = false }},
		} {
			x.open()
			tt.Frame()
			envtest.Pass(tt, time.Second)
			start := x.on()
			check := func(how string, want bool) {
				t.Helper()
				tt.Frame()
				a, ok := tt.AccessByRole(ui.RoleSwitch, x.label)
				if !ok || a.Checked != want || x.on() != want {
					t.Fatalf("form %d, %s, %s: %+v (%v), value %v, want %v", form, x.label, how, a, ok, x.on(), want)
				}
			}
			check("open", start)
			a, _ := tt.AccessByRole(ui.RoleSwitch, x.label)
			words, end := a.Bounds.X+20, a.Bounds.X+a.Bounds.W-30
			tt.ClickAt(end, a.Bounds.Y+a.Bounds.H/2)
			check("the switch", !start)
			tt.ClickAt(words, a.Bounds.Y+a.Bounds.H/2)
			check("the words", start)
			tt.ClickAt(end, a.Bounds.Y+a.Bounds.H/2)
			check("the switch again", !start)
			// a finger does not take the focus from a field, a keyboard gets there
			for range 20 {
				if a, _ := tt.AccessByRole(ui.RoleSwitch, x.label); a.Focused {
					break
				}
				tt.Key(0, ui.KeyTab)
				tt.Frame()
			}
			tt.Key(0, ui.KeySpace)
			check("Space", start)
			x.save(true)
			tt.Frame()
			tt.ClickAt(end, a.Bounds.Y+a.Bounds.H/2)
			check("the switch while saving", start)
			tt.ClickAt(words, a.Bounds.Y+a.Bounds.H/2)
			check("the words while saving", start)
			x.save(false)
			x.shut()
			tt.Frame()
			envtest.Pass(tt, time.Second)
		}
	}
}

// TestDeletedNodeStaysOut: while a deletion can be taken back the node does
// not open to be saved again.
func TestDeletedNodeStaysOut(t *testing.T) {
	api := fake.NewInstant()
	node, err := api.SaveManualNode(model.ManualNode{Name: "东京", Type: model.ProxyTypeSOCKS5, Server: "1.2.3.4", Port: 1080})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(api)
	p := New(e)
	p.deleteManualNode(node.ID, node.Name)
	p.openManualNode(node)
	if p.manual.open {
		t.Fatal("the deleted node opens")
	}
	e.UndoLast()
	p.openManualNode(node)
	if !p.manual.open {
		t.Fatal("not after the undo")
	}
}

// TestManualPortErrorFits: what is wrong with the port takes one line, in
// every language.
func TestManualPortErrorFits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.ZH) })
	for _, lang := range i18n.Languages {
		i18n.SetLang(lang)
		for _, form := range []env.Form{env.FormDesktop, env.FormTablet, env.FormPhone} {
			e, _ := testEnv(fake.NewInstant())
			e.SetForm(form)
			p := New(e)
			tt := envtest.NewSketchTester(t, envtest.Themed(form, p.View), 390, 844)
			p.openAddManualNodeOfType(model.ProxyTypeSOCKS5)
			p.manual.name, p.manual.server, p.manual.port = "n", "example.com", "abc"
			tt.Frame()
			p.saveManualNode()
			tt.Frame()
			envtest.Pass(tt, time.Second)
			r, ok := tt.Find(p.manual.bad.msg)
			line, ok2 := tt.Find(i18n.T("端口|节点")) // one line of the same size
			if !ok || !ok2 || r.H > line.H*1.5 {
				t.Errorf("%v, form %d: %+v (%v), a line is %+v (%v)", lang, form, r, ok, line, ok2)
			}
		}
	}
}
