package rpc

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal(%T): %v", v, err)
	}
	return string(b)
}

func assertNoSecrets(t *testing.T, got string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(got, s) {
			t.Errorf("redacted output leaked secret %q: %s", s, got)
		}
	}
}

func TestRedactValueManualNodeAndContainers(t *testing.T) {
	node := model.ManualNode{
		ID:             "node-1",
		Name:           "HK Reality",
		Type:           model.ProxyTypeVLESS,
		Server:         "hk.example.com",
		Port:           443,
		Username:       "alice",
		Password:       "pw-secret-1",
		UUID:           "11111111-2222-3333-4444-555555555555",
		Token:          "tuic-secret-token",
		AuthStr:        "hy1-secret-authstr",
		SSOptsPassword: "ssopts-secret-pw",
		ObfsPassword:   "obfs-secret-pw",
		RealityShortID: "deadbeef1234",
	}
	secrets := []string{
		node.Password, node.UUID, node.Token, node.AuthStr,
		node.SSOptsPassword, node.ObfsPassword, node.RealityShortID,
	}

	cases := []struct {
		name string
		val  any
	}{
		{"ManualNode", node},
		{"*ManualNode", &node},
		{"[]ManualNode", []model.ManualNode{node}},
		{"[]*ManualNode", []*model.ManualNode{&node, nil}},
		{"[]any{ManualNode}", []any{node}},
		{"[]any{*ManualNode}", []any{&node}},
		{"map[string]ManualNode", map[string]model.ManualNode{"k": node}},
		{"struct{Node ManualNode}", struct{ Node model.ManualNode }{Node: node}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mustJSON(t, RedactValue(tc.val))
			assertNoSecrets(t, got, secrets...)
			if !strings.Contains(got, `"HK Reality"`) || !strings.Contains(got, `"***"`) {
				t.Fatalf("unexpected redacted output: %s", got)
			}
		})
	}
	// Original struct must not be mutated.
	if node.Password != "pw-secret-1" || node.RealityShortID != "deadbeef1234" {
		t.Fatalf("RedactValue mutated input: %+v", node)
	}

	// summarize uses []any internally and must redact ManualNode too.
	sum := summarize("SaveManualNode", []reflect.Value{reflect.ValueOf(node)})
	assertNoSecrets(t, sum, secrets...)
}

func TestRedactValueSettingsInAnySlice(t *testing.T) {
	s := model.Settings{
		Mode: model.ModeRule,
		Advanced: model.AdvancedSettings{
			Authentication:   []string{"alice:s3cr3tpass", "rawonly"},
			SkipAuthPrefixes: []string{"127.0.0.1/8"},
		},
		WebDAV: model.WebDAVSettings{
			URL: "https://user:davpw@dav.example.com/private/path?token=tok123",
		},
		AgentGrants: []model.AgentGrant{{Agent: "claude", Allow: true}},
	}

	for _, tc := range []struct {
		name string
		val  any
	}{
		{"Settings", s},
		{"*Settings", &s},
		{"[]any{Settings}", []any{s}},
		{"[]any{Settings, Settings}", []any{s, s}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustJSON(t, RedactValue(tc.val))
			assertNoSecrets(t, got, "s3cr3tpass", "rawonly", "davpw", "private/path", "tok123", "claude")
			if !strings.Contains(got, "alice:***") {
				t.Errorf("expected masked auth entry alice:***, got: %s", got)
			}
			if !strings.Contains(got, "127.0.0.1/8") {
				t.Errorf("expected SkipAuthPrefixes preserved, got: %s", got)
			}
		})
	}

	sum := summarize("SaveSettings", []reflect.Value{reflect.ValueOf(s)})
	assertNoSecrets(t, sum, "s3cr3tpass", "rawonly", "davpw", "tok123")
}

func TestRedactValueReplayRequestAndResult(t *testing.T) {
	reqBody := []byte(`{"user":"alice","password":"body-secret-value"}`)
	req := model.ReplayRequest{
		Method: "POST",
		URL:    "https://api.example.com/v1/login?api_key=querysecret",
		Header: []model.KV{
			{Key: "Content-Type", Value: "application/json"},
			{Key: "Authorization", Value: "Bearer super-jwt-token"},
			{Key: "Cookie", Value: "session=cookie-secret-val"},
			{Key: "Set-Cookie", Value: "sid=set-cookie-secret"},
			{Key: "X-Api-Key", Value: "x-api-key-secret"},
		},
		Body: reqBody,
	}
	gotReq := mustJSON(t, RedactValue(req))
	assertNoSecrets(t, gotReq,
		"body-secret-value",
		base64.StdEncoding.EncodeToString(reqBody),
		"querysecret",
		"super-jwt-token",
		"cookie-secret-val",
		"set-cookie-secret",
		"x-api-key-secret",
	)
	if !strings.Contains(gotReq, `"application/json"`) {
		t.Errorf("non-sensitive header lost: %s", gotReq)
	}
	if !strings.Contains(gotReq, "(47 bytes)") {
		t.Errorf("expected body length summary, got: %s", gotReq)
	}
	if !strings.Contains(gotReq, "bytes, hidden)") {
		t.Errorf("expected hidden header marker, got: %s", gotReq)
	}

	// Also verify inside []any (summarize) and inside a struct wrapper.
	sumReq := summarize("ReplayRequest", []reflect.Value{reflect.ValueOf(req)})
	assertNoSecrets(t, sumReq, "body-secret-value", base64.StdEncoding.EncodeToString(reqBody), "super-jwt-token", "cookie-secret-val", "x-api-key-secret")

	respBody := []byte(`{"access_token":"resp-secret-token-xyz"}`)
	res := model.ReplayResult{
		Status:     200,
		StatusText: "200 OK",
		Proto:      "HTTP/1.1",
		Header: []model.KV{
			{Key: "Content-Type", Value: "application/json"},
			{Key: "Set-Cookie", Value: "refresh=resp-cookie-secret; HttpOnly"},
			{Key: "X-Api-Key", Value: "resp-apikey-secret"},
		},
		Body:     respBody,
		BodySize: int64(len(respBody)),
		Via:      "core",
	}
	gotRes := mustJSON(t, RedactValue(res))
	assertNoSecrets(t, gotRes,
		"resp-secret-token-xyz",
		base64.StdEncoding.EncodeToString(respBody),
		"resp-cookie-secret",
		"resp-apikey-secret",
	)
	if !strings.Contains(gotRes, "(40 bytes)") {
		t.Errorf("expected response body length summary, got: %s", gotRes)
	}

	// Wrapped in a struct (exercises structToMap fallback when field type changes).
	wrapped := struct {
		Req model.ReplayRequest `json:"req"`
		Res model.ReplayResult  `json:"res"`
	}{Req: req, Res: res}
	gotWrap := mustJSON(t, RedactValue(wrapped))
	assertNoSecrets(t, gotWrap, "body-secret-value", "resp-secret-token-xyz", "super-jwt-token", "resp-cookie-secret")
}

func TestRedactValueAggregateTemplateAndPreview(t *testing.T) {
	tmpl := model.AggregateTemplate{
		ID:   "tmpl-1",
		Name: "My Template",
		Spec: model.AggregateSpec{
			Sources: []model.AggregateSource{
				{ID: "s1", Kind: model.AggSourceURL, URL: "https://sub.example.com/get?token=agg-url-secret"},
				{ID: "s2", Kind: model.AggSourceLinks, Links: "trojan://agg-link-secret@a.example.com:443#A"},
				{ID: "s3", Kind: model.AggSourceYAML, YAML: "proxies:\n  - {name: Y, type: ss, server: y.example.com, port: 1, password: agg-yaml-secret}\n"},
			},
			Base: "authentication:\n  - baseuser:base-auth-secret\nsecret: base-ctrl-secret\n",
		},
	}
	gotTmpl := mustJSON(t, RedactValue([]model.AggregateTemplate{tmpl}))
	assertNoSecrets(t, gotTmpl, "agg-url-secret", "agg-link-secret", "agg-yaml-secret", "base-auth-secret", "base-ctrl-secret")

	preview := model.AggregatePreview{
		Groups: []string{"Proxy"},
		YAML: `mixed-port: 7890
secret: preview-ctrl-secret
authentication:
  - previewuser:preview-auth-secret
proxies:
  - name: VLESS-Node
    type: vless
    server: v.example.com
    port: 443
    uuid: 99999999-aaaa-bbbb-cccc-dddddddddddd
    reality-opts:
      public-key: pubkey123
      short-id: preview-short-id
  - name: HY2-Node
    type: hysteria2
    server: h.example.com
    port: 443
    password: preview-hy2-password
    obfs: salamander
    obfs-password: preview-obfs-password
  - name: TG-Node
    type: trojan
    server: t.example.com
    port: 443
    password: preview-tg-password
    ss-opts:
      enabled: true
      method: aes-128-gcm
      password: preview-ssopts-password
  - name: TUIC-Node
    type: tuic
    server: u.example.com
    port: 443
    token: preview-tuic-token
  - name: WG-Node
    type: wireguard
    server: w.example.com
    port: 51820
    private-key: preview-wg-privkey
    pre-shared-key: preview-wg-psk
`,
	}
	gotPreview := mustJSON(t, RedactValue(preview))
	assertNoSecrets(t, gotPreview,
		"preview-ctrl-secret",
		"preview-auth-secret",
		"99999999-aaaa-bbbb-cccc-dddddddddddd",
		"preview-short-id",
		"preview-hy2-password",
		"preview-obfs-password",
		"preview-tg-password",
		"preview-ssopts-password",
		"preview-tuic-token",
		"preview-wg-privkey",
		"preview-wg-psk",
	)
	if !strings.Contains(gotPreview, "VLESS-Node") || !strings.Contains(gotPreview, "mixed-port") {
		t.Errorf("expected non-secret preview YAML preserved, got: %s", gotPreview)
	}
}

func TestRedactValueOverrideAndSettingsExport(t *testing.T) {
	ov := model.Override{
		ID:   "ov-1",
		Name: "Auth override",
		Text: "dns:\n  enable: true\nauthentication:\n  - alice:override-secret-1\n+authentication:\n  - bob:override-secret-2\nsecret: override-ctrl-secret\n",
	}
	gotOv := mustJSON(t, RedactValue(ov))
	assertNoSecrets(t, gotOv, "override-secret-1", "override-secret-2", "override-ctrl-secret")
	if !strings.Contains(gotOv, "alice:***") || !strings.Contains(gotOv, "bob:***") {
		t.Errorf("expected masked auth entries in Override, got: %s", gotOv)
	}

	// Malformed YAML fallback must still strip authentication lines.
	badOv := model.Override{
		ID:   "ov-bad",
		Text: "authentication:\n  - carol:fallback-secret\nbroken: [unclosed\n",
	}
	gotBadOv := mustJSON(t, RedactValue(badOv))
	assertNoSecrets(t, gotBadOv, "fallback-secret")
	if !strings.Contains(gotBadOv, "carol:***") {
		t.Errorf("expected masked auth in fallback YAML, got: %s", gotBadOv)
	}

	settings := model.Settings{
		Advanced: model.AdvancedSettings{Authentication: []string{"expuser:export-auth-secret"}},
	}
	exp := model.SettingsExport{
		App:      "lanflow",
		Format:   1,
		Settings: &settings,
		Overrides: &model.Overrides{
			Global: "authentication:\n  - guser:global-ov-secret\n",
			PerSub: map[string]string{"sub1": "authentication:\n  - suser:persub-ov-secret\n"},
			List:   []model.Override{ov},
		},
		ManualNodes: []model.ManualNode{{
			ID:       "mn-1",
			Name:     "Exported Node",
			Type:     model.ProxyTypeSS,
			Server:   "ss.example.com",
			Port:     8388,
			Password: "export-node-secret",
		}},
		Subscriptions: []model.ExportedSubscription{{
			Name: "Sub",
			URL:  "https://sub.example.com/sub?token=export-sub-secret",
		}},
	}
	gotExp := mustJSON(t, RedactValue(exp))
	assertNoSecrets(t, gotExp,
		"export-auth-secret",
		"global-ov-secret",
		"persub-ov-secret",
		"override-secret-1",
		"export-node-secret",
		"export-sub-secret",
	)
	if !strings.Contains(gotExp, "expuser:***") {
		t.Errorf("expected masked settings auth in SettingsExport, got: %s", gotExp)
	}
}

func TestSummarizeSecretMethods(t *testing.T) {
	secretMethods := []struct {
		method string
		secret string
	}{
		{"SetWebDAVPassword", "webdav-super-secret"},
		{"SetSyncPassphrase", "sync-passphrase-secret"},
		{"UnlockSync", "unlock-passphrase-secret"},
		{"SetTailscaleAuthKey", "tskey-auth-k123456-secret"},
		{"SetFeedbackToken", "fb-bearer-token-secret"},
	}
	for _, tc := range secretMethods {
		t.Run(tc.method, func(t *testing.T) {
			got := summarize(tc.method, []reflect.Value{reflect.ValueOf(tc.secret)})
			assertNoSecrets(t, got, tc.secret)
			if want := tc.method + `("***")`; got != want {
				t.Errorf("summarize(%s) = %q, want %q", tc.method, got, want)
			}
		})
	}

	for _, method := range []string{"RestoreBackupWithPassphrase", "ImportConfigFile", "ExportLanflowPack", "ImportLanflowPackPlan"} {
		t.Run(method+"/passphrase", func(t *testing.T) {
			args := []reflect.Value{reflect.ValueOf("/tmp/x.lanflow"), reflect.ValueOf("pack-passphrase-secret")}
			if method == "ExportLanflowPack" {
				args = append(args, reflect.ValueOf(true))
			}
			got := summarize(method, args)
			assertNoSecrets(t, got, "pack-passphrase-secret")
			if !strings.Contains(got, `"***"`) || !strings.Contains(got, `"/tmp/x.lanflow"`) {
				t.Errorf("summarize(%s) = %q, want path kept and passphrase masked", method, got)
			}
		})
		t.Run(method+"/empty", func(t *testing.T) {
			got := summarize(method, []reflect.Value{reflect.ValueOf("/tmp/x.lanflow"), reflect.ValueOf("")})
			if strings.Contains(got, "***") {
				t.Errorf("summarize(%s) with empty passphrase = %q, want the empty choice visible", method, got)
			}
		})
	}

	t.Run("ImportSubscriptionURL", func(t *testing.T) {
		args := []reflect.Value{
			reflect.ValueOf("https://alice:urlpass@sub.example.com/api/sub?token=subsecret123#frag"),
			reflect.ValueOf("My Sub"),
			reflect.ValueOf("clash-verge"),
			reflect.ValueOf(false),
			reflect.ValueOf(true),
		}
		got := summarize("ImportSubscriptionURL", args)
		assertNoSecrets(t, got, "alice", "urlpass", "subsecret123", "/api/sub", "frag")
		if !strings.Contains(got, "https://***@sub.example.com/***") {
			t.Errorf("expected scheme+host preserved with redacted creds/path, got: %q", got)
		}
		if !strings.Contains(got, `"My Sub"`) {
			t.Errorf("expected subscription name preserved, got: %q", got)
		}

		// Non-URL raw string secret must also be masked.
		raw := summarize("ImportSubscriptionURL", []reflect.Value{
			reflect.ValueOf("raw-opaque-secret-token"),
			reflect.ValueOf("Name"),
			reflect.ValueOf(""),
			reflect.ValueOf(false),
			reflect.ValueOf(false),
		})
		assertNoSecrets(t, raw, "raw-opaque-secret-token")
	})

	t.Run("SaveOverride", func(t *testing.T) {
		got := summarize("SaveOverride", []reflect.Value{
			reflect.ValueOf("global"),
			reflect.ValueOf("yaml"),
			reflect.ValueOf("authentication:\n  - alice:ov-arg-secret\n"),
		})
		assertNoSecrets(t, got, "ov-arg-secret")
		if !strings.Contains(got, "alice:***") {
			t.Errorf("expected masked auth in SaveOverride summary, got: %q", got)
		}
	})

	t.Run("SaveOverrideScript", func(t *testing.T) {
		// 脚本不是 YAML：单行脚本会被当成一个普通标量，按 YAML 脱敏会把它
		// 原样交回（凭据照样进审计日志），所以这里必须走脚本字面量那条路。
		script := `function main(c) { c.authentication = ["alice:one-line-pass"]; c["token"] = "one-line-secret"; return c }`
		for _, method := range []string{"SaveOverride", "PreviewOverride"} {
			got := summarize(method, []reflect.Value{
				reflect.ValueOf("global"),
				reflect.ValueOf(model.OverrideJS),
				reflect.ValueOf(script),
			})
			assertNoSecrets(t, got, "one-line-pass", "one-line-secret")
			if strings.Contains(got, "authentication:\n") {
				t.Errorf("%s rewrote the script as YAML: %q", method, got)
			}
		}
	})
}

// REV-004：业务层可继承已存类型，授权和审计生成摘要时却只有调用参数。
func TestOverrideSummaryRedaction(t *testing.T) {
	const script = `function main(c){c.authentication=["alice:demo-pass"];c["token"]="demo-token";return c;}`
	const config = "mode: rule\nauthentication: [\"alice:demo-pass\"]\n"
	for _, tc := range []struct{ name, typ, text, keep string }{
		{"显式脚本", model.OverrideJS, script, "return c;"},
		{"继承脚本", "", script, "return c;"},
		{"脚本含冒号", "", `function main(c){c.note="a: b";c.authentication=["alice:demo-pass"];return c;}`, "return c;"},
		{"凭据含空格", "", `function main(c){c.authentication=["alice: demo-pass"];return c;}`, "return c;"},
		{"未知类型", "unknown", script, "return c;"},
		{"显式配置", model.OverrideYAML, config, "alice:***"},
		{"默认配置", "", config, "alice:***"},
	} {
		for _, method := range []string{"SaveOverride", "PreviewOverride"} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				args := []reflect.Value{reflect.ValueOf("global"), reflect.ValueOf(tc.typ), reflect.ValueOf(tc.text)}
				summary := summarize(method, args)
				assertNoSecrets(t, summary, "demo-pass", "demo-token")
				if !strings.Contains(summary, tc.keep) || !strings.Contains(summary, "***") {
					t.Errorf("摘要应保留非敏感内容及掩码，实际为 %q", summary)
				}
				audit := &auditLog{}
				audit.add(&session{}, method, args, nil)
				if entries := audit.recent(1); len(entries) != 1 || entries[0].Params != summary {
					t.Errorf("审计参数与授权摘要不一致：%+v", entries)
				}
			})
		}
	}
}

// REV-015：旧字段没有自己的类型，列表也可能缺失或来自脚本类型引入前的版本。
func TestRedactOverridesLegacyViews(t *testing.T) {
	const global = `function main(c){c.authentication=["alice:global-pass"];return c;}`
	const sub = `function main(c){c["token"]="sub-token";return c;}`
	const config = "mode: rule\nauthentication: [\"bob:yaml-pass\"]\n"
	t.Run("同一标识的旧正文不同", func(t *testing.T) {
		in := model.Overrides{Global: global, List: []model.Override{{ID: "global", Type: model.OverrideYAML, Text: config}}}
		got := redactOverrides(in)
		assertNoSecrets(t, mustJSON(t, got), "global-pass", "yaml-pass")
		if !strings.Contains(got.Global, "return c;") || !strings.Contains(got.List[0].Text, "mode: rule") {
			t.Error("不同版本的正文应分别保留")
		}
	})
	for _, tc := range []struct {
		name, typ string
		withList  bool
	}{
		{"有类型", model.OverrideJS, true}, {"缺类型", "", true}, {"缺列表", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := model.Overrides{Global: global, PerSub: map[string]string{"sub": sub, "cfg": config}}
			if tc.withList {
				in.List = []model.Override{
					{ID: "sub", Type: tc.typ, Text: sub},
					{ID: "cfg", Text: config},
					{ID: "global", Type: tc.typ, Text: global},
				}
			}
			before := mustJSON(t, in)
			got := redactOverrides(in)
			assertNoSecrets(t, mustJSON(t, got), "global-pass", "sub-token", "yaml-pass")
			if !strings.Contains(got.Global, "return c;") || !strings.Contains(got.PerSub["sub"], "return c;") ||
				!strings.Contains(got.PerSub["cfg"], "bob:***") || !strings.Contains(got.PerSub["cfg"], "mode: rule") {
				t.Errorf("旧字段丢失了非敏感内容：%+v", got)
			}
			if (in.List == nil) != (got.List == nil) || len(in.List) != len(got.List) {
				t.Fatal("脱敏改变了列表结构")
			}
			for _, item := range got.List {
				legacy := got.PerSub[item.ID]
				if item.ID == "global" {
					legacy = got.Global
				}
				if item.Text != legacy {
					t.Errorf("条目 %s 的列表与旧字段正文不一致", item.ID)
				}
			}
			if mustJSON(t, in) != before {
				t.Error("脱敏修改了原始覆写")
			}
		})
	}
}

func TestPatchSettingsSummaryRedactsAuthentication(t *testing.T) {
	patch := json.RawMessage(`{"Advanced":{"authentication":["alice:patch-secret-1","bob:patch-secret-2"],"skipAuthPrefixes":["127.0.0.1/8"]},"WebDAV":{"url":"https://u:p@dav.example.com/dir?token=tok"}}`)
	sum := summarizeAny("PatchSettings", []any{patch, json.RawMessage(`false`)})
	assertNoSecrets(t, sum, "patch-secret-1", "patch-secret-2", "u:p", "/dir", "tok")
	if !strings.Contains(sum, "alice:***") || !strings.Contains(sum, "bob:***") {
		t.Errorf("expected masked authentication entries, got: %q", sum)
	}
	if !strings.Contains(sum, "127.0.0.1/8") {
		t.Errorf("expected skipAuthPrefixes preserved, got: %q", sum)
	}

	// Verify case-insensitive field name ("Authentication") and agentOps summary func.
	op := agentOps["PatchSettings"]
	if op.summary == nil {
		t.Fatal("PatchSettings agentOp.summary must be set")
	}
	opSum := op.summary(nil, []json.RawMessage{
		json.RawMessage(`{"advanced":{"Authentication":["carol:upper-secret"]}}`),
		json.RawMessage(`false`),
	})
	assertNoSecrets(t, opSum, "upper-secret")
	if !strings.Contains(opSum, "carol:***") {
		t.Errorf("expected carol:*** in PatchSettings op.summary, got: %q", opSum)
	}
}

func TestKeepManualNodeSecrets(t *testing.T) {
	f := fake.NewInstant()
	saved, err := f.SaveManualNode(model.ManualNode{
		Name:           "VLESS Reality",
		Type:           model.ProxyTypeVLESS,
		Server:         "vless.example.com",
		Port:           443,
		UUID:           "11111111-2222-3333-4444-555555555555",
		TLS:            true,
		RealityShortID: "abcd1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	savedTG, err := f.SaveManualNode(model.ManualNode{
		Name:           "TrojanGo Node",
		Type:           model.ProxyTypeTrojanGo,
		Server:         "tg.example.com",
		Port:           443,
		Password:       "tg-real-pw",
		SSOptsEnabled:  true,
		SSOptsMethod:   "aes-128-gcm",
		SSOptsPassword: "ssopts-real-pw",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Editing an existing node with "***" placeholders (as returned by ManualNodes)
	// restores stored secrets.
	editPlaceholder := redactManualNode(saved)
	editPlaceholder.Name = "VLESS Renamed"
	kept, err := keepManualNodeSecrets(f, editPlaceholder)
	if err != nil {
		t.Fatalf("keepManualNodeSecrets with placeholders: %v", err)
	}
	if kept.UUID != saved.UUID || kept.RealityShortID != saved.RealityShortID || kept.Name != "VLESS Renamed" {
		t.Fatalf("secrets not restored from placeholders: %+v", kept)
	}

	// Editing an existing node with empty secret fields also restores stored secrets.
	editEmpty := savedTG
	editEmpty.Name = "TrojanGo Renamed"
	editEmpty.Password = ""
	editEmpty.SSOptsPassword = ""
	keptTG, err := keepManualNodeSecrets(f, editEmpty)
	if err != nil {
		t.Fatalf("keepManualNodeSecrets with empty fields: %v", err)
	}
	if keptTG.Password != "tg-real-pw" || keptTG.SSOptsPassword != "ssopts-real-pw" || keptTG.Name != "TrojanGo Renamed" {
		t.Fatalf("secrets not restored from empty fields: %+v", keptTG)
	}

	// Editing an existing node with a new explicit secret keeps the new secret.
	editNewSecret := savedTG
	editNewSecret.Password = "brand-new-pw"
	editNewSecret.SSOptsPassword = "***"
	keptNew, err := keepManualNodeSecrets(f, editNewSecret)
	if err != nil {
		t.Fatalf("keepManualNodeSecrets with new password: %v", err)
	}
	if keptNew.Password != "brand-new-pw" || keptNew.SSOptsPassword != "ssopts-real-pw" {
		t.Fatalf("unexpected mix of new and restored secrets: %+v", keptNew)
	}

	// Placeholder "***" on a new node (empty ID or unknown ID) must be refused.
	for _, tc := range []struct {
		name string
		node model.ManualNode
	}{
		{"new node password ***", model.ManualNode{Name: "New", Type: model.ProxyTypeSS, Server: "s.example.com", Port: 8388, Cipher: "aes-128-gcm", Password: "***"}},
		{"new node uuid ***", model.ManualNode{Name: "New", Type: model.ProxyTypeVLESS, Server: "s.example.com", Port: 443, UUID: "***"}},
		{"unknown ID token ***", model.ManualNode{ID: "nonexistent", Name: "New", Type: model.ProxyTypeTUIC, Server: "s.example.com", Port: 443, Token: "***"}},
		{"existing node unset field ***", model.ManualNode{ID: saved.ID, Name: "VLESS", Type: model.ProxyTypeVLESS, Server: "vless.example.com", Port: 443, UUID: "***", Password: "***"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := keepManualNodeSecrets(f, tc.node)
			var rpcErr *Error
			if !errors.As(err, &rpcErr) || rpcErr.Code != CodeInvalidParams {
				t.Fatalf("got err %v, want CodeInvalidParams", err)
			}
		})
	}
}

// TestRedactScriptOverride: a JavaScript override is not YAML, so its
// credentials are found in the code: the literals given to credential keys.
func TestRedactScriptOverride(t *testing.T) {
	js := `function main(c) {
  c.proxies.push({name: "x", type: "ss", server: "1.2.3.4", password: "js-secret-1", cipher: "aes"});
  c["secret"] = "js-secret-2";
  const token = 'js-secret-3';
  c.authentication = ["alice:js-secret-4", ` + "`bob:js-secret-8`" + `];
  c.proxies[0].uuid = "js-secret-5";
  c["proxy-providers"] = {p: {url: "https://sub.example.com/api?token=js-secret-6"}};
  if (c.secret == "keep-me") {}
  return c;
}`
	got := redactOverride(model.Override{Type: model.OverrideJS, Text: js}).Text
	assertNoSecrets(t, got, "js-secret-1", "js-secret-2", "js-secret-3", "js-secret-4", "js-secret-5", "js-secret-6", "js-secret-8")
	for _, keep := range []string{`server: "1.2.3.4"`, `cipher: "aes"`, `"keep-me"`, "return c;"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q:\n%s", keep, got)
		}
	}
}

func TestRedactScriptOverrideOneLine(t *testing.T) {
	// A one-line script is valid YAML as a plain scalar, so it used to skip the
	// script literals and come back with its credentials intact.
	js := `function main(c){c.authentication=["alice:one-line-pass"];c["secret"]="one-line-secret";return c;}`
	got := redactOverride(model.Override{Type: model.OverrideJS, Text: js}).Text
	assertNoSecrets(t, got, "one-line-pass", "one-line-secret")
	for _, keep := range []string{"function main(c)", "return c;"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q:\n%s", keep, got)
		}
	}
}

func TestRedactUnfinishedAssignment(t *testing.T) {
	// Text that is not YAML and ends with an assignment whose value is missing:
	// maskScriptValue used to read text[i] past the end and panic, which turned
	// the whole call into an internal error.
	for _, text := range []string{
		"password =",
		"password:",
		"x: [1, 2\npassword =",
		"function main(c) {\n\tc.secret =",
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q panicked: %v", text, r)
				}
			}()
			if got := redactScriptLiterals(text); got != text {
				t.Errorf("%q: got %q, want it unchanged", text, got)
			}
			if got := redactOverride(model.Override{Type: model.OverrideJS, Text: text}).Text; got != text {
				t.Errorf("%q: script override got %q, want it unchanged", text, got)
			}
			_ = redactYAML(text)
		}()
	}
}
