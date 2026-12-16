package syncfile

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"lanflow/internal/model"
)

// macTestDoc is a document with every part lanflow.yaml carries: settings,
// YAML and JS overrides, rules, subscriptions with sealed links, manual
// nodes with sealed credentials, proxy chains and the sealed WebDAV
// password, with strings that are awkward for YAML.
func macTestDoc(t *testing.T) (Doc, []byte) {
	t.Helper()
	sh := testSharedEnc()
	key := sh.key
	enc := sh.enc
	seal := func(path, plain string) string {
		t.Helper()
		v, err := Seal(key, path, plain)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	doc := sampleDoc()
	doc.Encryption = &enc
	doc.Overrides = []Override{
		{ID: "global", Name: "全局", Enabled: true, Global: true, Text: "log-level: warning\nipv6: false\n"},
		{ID: "e5f6", Name: "远程: #1", Enabled: false, URL: "https://example.com/ov.yaml", Text: "mode: rule"},
		{ID: "blank", Name: "  前导空格", Enabled: true, Text: "  dns:\n    enable: true\n\n\n"},
		{ID: "js1", Name: "脚本", Enabled: true, Type: model.OverrideJS,
			Text: "function main(config, profileName) {\n\tconfig.mode = 'global'; // tab\n\tconst s = `x: ${profileName}`;\n\treturn config;\n}"},
	}
	doc.CustomRules = []Rule{
		{Type: "DOMAIN-SUFFIX", Payload: "openai.com", Target: "DIRECT"},
		{Type: "DOMAIN", Payload: "true", Target: "null"},
		{Type: "IP-CIDR", Payload: "0123", Target: "~"},
		{Type: "DOMAIN-KEYWORD", Payload: "a: b # c", Target: "节点 \"引号\""},
	}
	doc.Subscriptions = []Subscription{
		{ID: "a1b2c3d4", Name: "机场", URL: seal(SubscriptionPath("a1b2c3d4"), "https://sub.example.com/api?token=s3cret"),
			UserAgent: "clash.meta", ViaProxy: true, AutoUpdateHours: 12, TimeoutSec: 30, Overrides: []string{"e5f6", "js1"}},
		{ID: "k-ref", Name: "钥匙串", URL: SubscriptionRef("k-ref")},
		{ID: "empty", Name: "没有链接", URL: ""},
	}
	doc.ManualNodes = []ManualNode{
		{ID: "mn01", Name: "自建节点", Type: model.ProxyTypeTrojan, Server: "1.2.3.4", Port: 443, UDP: true,
			Password: seal(ManualNodeSecretPath("mn01", "password"), "trojan-pw"), ALPN: []string{"h2", "http/1.1"},
			SNI: "t.example.com", SSOptsEnabled: true, SSOptsMethod: "aes-128-gcm",
			SSOptsPassword: seal(ManualNodeSecretPath("mn01", "ssOptsPassword"), "ss-pw")},
		{ID: "mn02", Name: "vless", Type: model.ProxyTypeVLESS, Server: "v.example.com", Port: 8443,
			UUID: seal(ManualNodeSecretPath("mn02", "uuid"), "b831381d-6324-4d53-ad4f-8cda48b30811"),
			Flow: "xtls-rprx-vision", TLS: true, RealityPublicKey: "pk", RealityShortID: "0123"},
		{ID: "mn03", Name: "hy2", Type: model.ProxyTypeHysteria2, Server: "hy2.example.com", Port: 8443,
			Password: seal(ManualNodeSecretPath("mn03", "password"), "hy-pw"), Obfs: "salamander",
			ObfsPassword: seal(ManualNodeSecretPath("mn03", "obfsPassword"), "obfs-pw"), Up: "50 Mbps", Down: "200 Mbps"},
		{ID: "mn04", Name: "tuic", Type: model.ProxyTypeTUIC, Server: "tu.example.com", Port: 443,
			Token: seal(ManualNodeSecretPath("mn04", "token"), "tok"), CongestionController: "bbr", ReduceRTT: true},
		{ID: "mn05", Name: "hy1", Type: model.ProxyTypeHysteria, Server: "h1.example.com", Port: 443,
			AuthStr: seal(ManualNodeSecretPath("mn05", "authStr"), "auth")},
	}
	doc.ProxyChains = []Chain{
		{ID: "c1", Name: "中转", Hops: []string{"自建节点", "香港 01"}, Enabled: true},
		{ID: "c2", Name: "三跳", Hops: []string{"vless", "hy2", "tuic"}},
	}
	doc.WebDAVPassword = seal(WebDAVPasswordPath, "dav-pw")
	return doc, key
}

// TestFileMACKey: the MAC key is fixed for a sync key and apart from the
// sync key itself and from the data key.
func TestFileMACKey(t *testing.T) {
	t.Parallel()
	sync := bytes.Repeat([]byte{7}, keyLen)
	k1, err := FileMACKey(sync)
	if err != nil || len(k1) != keyLen {
		t.Fatalf("FileMACKey: %d bytes, %v", len(k1), err)
	}
	k2, _ := FileMACKey(sync)
	data, _ := DeriveDataKey(sync)
	other, _ := FileMACKey(bytes.Repeat([]byte{8}, keyLen))
	if !bytes.Equal(k1, k2) || bytes.Equal(k1, sync) || bytes.Equal(k1, data) || bytes.Equal(k1, other) {
		t.Fatal("FileMACKey is not a separate, fixed derivation")
	}
	if _, err := FileMACKey(sync[:16]); err == nil {
		t.Fatal("a short sync key was accepted")
	}
}

// TestFileMACFullDocCanonical: a complete document decodes and encodes
// to the same bytes, before and after stamping — what verification
// relies on.
func TestFileMACFullDocCanonical(t *testing.T) {
	t.Parallel()
	doc, key := macTestDoc(t)
	for _, stamp := range []bool{false, true} {
		d := doc
		if stamp {
			if err := StampDoc(&d, key, 41); err != nil {
				t.Fatal(err)
			}
		}
		data := Encode(d)
		back, err := Decode(data, model.Settings{})
		if err != nil {
			t.Fatalf("stamp=%v Decode: %v\n%s", stamp, err, data)
		}
		if again := Encode(back); !bytes.Equal(again, data) {
			t.Fatalf("stamp=%v: decode/encode changed the bytes:\n%s\n---\n%s", stamp, data, again)
		}
		if len(SealedValues(back)) != 9 {
			t.Fatalf("sealed values lost: %v", SealedValues(back))
		}
	}
}

// TestStampDocRoundTrip: a stamped file verifies after going through the
// file; the stamp is in the encryption block and fixed for the content.
func TestStampDocRoundTrip(t *testing.T) {
	t.Parallel()
	doc, key := macTestDoc(t)
	shared := doc.Encryption
	if err := StampDoc(&doc, key, 7); err != nil {
		t.Fatal(err)
	}
	if shared.Seq != 0 || shared.MAC != "" {
		t.Fatalf("StampDoc changed a block it shares: %+v", *shared)
	}
	if doc.Encryption.Seq != 7 || !isHexSHA256(doc.Encryption.MAC) || strings.ToLower(doc.Encryption.MAC) != doc.Encryption.MAC {
		t.Fatalf("stamp: seq %d mac %q", doc.Encryption.Seq, doc.Encryption.MAC)
	}
	if err := VerifyDoc(doc, key); err != nil {
		t.Fatalf("VerifyDoc of the stamped doc: %v", err)
	}
	data := Encode(doc)
	s := string(data)
	if !strings.Contains(s, "\n  seq: 7\n") || !strings.Contains(s, "\n  mac: "+doc.Encryption.MAC+"\n") {
		t.Fatalf("seq and mac not in the encryption block:\n%s", s[:strings.Index(s, "settings:")])
	}
	back, err := Decode(data, model.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if back.Encryption.Seq != 7 || back.Encryption.MAC != doc.Encryption.MAC {
		t.Fatalf("decoded block %+v", *back.Encryption)
	}
	if err := VerifyDoc(back, key); err != nil {
		t.Fatalf("VerifyDoc after the file: %v", err)
	}
	// the same content and seq give the same MAC; restamping a stamped doc too
	again := back
	if err := StampDoc(&again, key, 7); err != nil || again.Encryption.MAC != doc.Encryption.MAC {
		t.Fatalf("restamp: %v %q", err, again.Encryption.MAC)
	}
	if back.Encryption.MAC != doc.Encryption.MAC {
		t.Fatal("StampDoc changed the block of the doc it was copied from")
	}
	// another seq, another MAC
	if err := StampDoc(&again, key, 8); err != nil || again.Encryption.MAC == doc.Encryption.MAC {
		t.Fatalf("seq 8: %v, same MAC", err)
	}
	// MAC in capitals is the same MAC
	upper := back
	e := *back.Encryption
	e.MAC = strings.ToUpper(e.MAC)
	upper.Encryption = &e
	if err := VerifyDoc(upper, key); err != nil {
		t.Fatalf("upper-case MAC: %v", err)
	}
}

// TestVerifyDocTampered: changing any field, in the doc or in the file's
// text, fails verification; so does another key.
func TestVerifyDocTampered(t *testing.T) {
	t.Parallel()
	doc, key := macTestDoc(t)
	if err := StampDoc(&doc, key, 3); err != nil {
		t.Fatal(err)
	}
	data := Encode(doc)
	fresh := func() Doc {
		d, err := Decode(data, model.Settings{})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if err := VerifyDoc(fresh(), key); err != nil {
		t.Fatal(err)
	}
	other := testSharedEnc().key
	otherKey := append([]byte(nil), other...)
	otherKey[0] ^= 1
	if err := VerifyDoc(fresh(), otherKey); !errors.Is(err, ErrFileBadMAC) {
		t.Fatalf("another key: %v, want ErrFileBadMAC", err)
	}

	edits := map[string]func(d *Doc){
		"seq up":            func(d *Doc) { d.Encryption.Seq = 99 },
		"seq down":          func(d *Doc) { d.Encryption.Seq = 1 },
		"encryption salt":   func(d *Doc) { d.Encryption.Salt = "AAAAAAAAAAAAAAAAAAAAAA==" },
		"mixed port":        func(d *Doc) { d.Settings.MixedPort = 7891 },
		"dns nameserver":    func(d *Doc) { d.Settings.DNS.Nameserver = []string{"https://evil.example/dns-query"} },
		"mode":              func(d *Doc) { d.Settings.Mode = model.ModeGlobal },
		"override text":     func(d *Doc) { d.Overrides[0].Text += "mode: global\n" },
		"js override":       func(d *Doc) { d.Overrides[3].Text = strings.Replace(d.Overrides[3].Text, "'global'", "'direct'", 1) },
		"override type":     func(d *Doc) { d.Overrides[0].Type = model.OverrideYAML },
		"override enabled":  func(d *Doc) { d.Overrides[1].Enabled = true },
		"rule target":       func(d *Doc) { d.CustomRules[0].Target = "REJECT" },
		"rule added":        func(d *Doc) { d.CustomRules = append(d.CustomRules, Rule{"MATCH", "x", "DIRECT"}) },
		"rules reordered":   func(d *Doc) { d.CustomRules[0], d.CustomRules[1] = d.CustomRules[1], d.CustomRules[0] },
		"subscription link": func(d *Doc) { d.Subscriptions[0].URL = "https://evil.example/sub" },
		"subscription via":  func(d *Doc) { d.Subscriptions[0].ViaProxy = false },
		"subscription gone": func(d *Doc) { d.Subscriptions = d.Subscriptions[1:] },
		"node server":       func(d *Doc) { d.ManualNodes[0].Server = "6.6.6.6" },
		"node secret":       func(d *Doc) { d.ManualNodes[2].Password = d.ManualNodes[0].Password },
		"chain hops":        func(d *Doc) { d.ProxyChains[0].Hops[1] = "evil" },
		"chain enabled":     func(d *Doc) { d.ProxyChains[1].Enabled = true },
		"webdav password":   func(d *Doc) { d.WebDAVPassword = WebDAVPasswordRef },
		"webdav url":        func(d *Doc) { d.Settings.WebDAV.URL = "https://evil.example/dav" },
		"chains removed":    func(d *Doc) { d.ProxyChains = nil },
	}
	for name, f := range edits {
		d := fresh()
		e := *d.Encryption
		d.Encryption = &e
		f(&d)
		if err := VerifyDoc(d, key); !errors.Is(err, ErrFileBadMAC) {
			t.Errorf("%s: %v, want ErrFileBadMAC", name, err)
		}
		// through the file as well
		back, err := Decode(Encode(d), model.Settings{})
		if err != nil {
			continue // an edit the decoder refuses is not this test's concern
		}
		if err := VerifyDoc(back, key); !errors.Is(err, ErrFileBadMAC) {
			t.Errorf("%s through the file: %v, want ErrFileBadMAC", name, err)
		}
	}

	// edits of the text
	text := map[string][2]string{
		"port":   {"mixedPort: 7890", "mixedPort: 7891"},
		"seq":    {"  seq: 3\n", "  seq: 4\n"},
		"no seq": {"  seq: 3\n", ""},
		"rule":   {"target: DIRECT", "target: REJECT"},
	}
	for name, r := range text {
		if !strings.Contains(string(data), r[0]) {
			t.Fatalf("%s: %q not in the file", name, r[0])
		}
		changed := strings.Replace(string(data), r[0], r[1], 1)
		d, err := Decode([]byte(changed), model.Settings{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := VerifyDoc(d, key); !errors.Is(err, ErrFileBadMAC) {
			t.Errorf("text %s: %v, want ErrFileBadMAC", name, err)
		}
	}
}

// TestVerifyDocNoMACOrUnsigned: a block without a MAC (an older writer,
// or the MAC stripped) is ErrFileNoMAC; a file without the block is
// ErrFileUnsigned, and cannot be stamped.
func TestVerifyDocNoMACOrUnsigned(t *testing.T) {
	t.Parallel()
	doc, key := macTestDoc(t)
	if err := StampDoc(&doc, key, 5); err != nil {
		t.Fatal(err)
	}
	data := string(Encode(doc))
	macLine := "  mac: " + doc.Encryption.MAC + "\n"
	stripped, err := Decode([]byte(strings.Replace(data, macLine, "", 1)), model.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if stripped.Encryption == nil || stripped.Encryption.MAC != "" || stripped.Encryption.Seq != 5 {
		t.Fatalf("stripped block %+v", stripped.Encryption)
	}
	if err := VerifyDoc(stripped, key); !errors.Is(err, ErrFileNoMAC) {
		t.Fatalf("mac stripped: %v, want ErrFileNoMAC", err)
	}
	unstamped, _ := macTestDoc(t) // as an older version writes it
	if err := VerifyDoc(unstamped, key); !errors.Is(err, ErrFileNoMAC) {
		t.Fatalf("never stamped: %v, want ErrFileNoMAC", err)
	}

	plain := sampleDoc()
	if err := VerifyDoc(plain, key); !errors.Is(err, ErrFileUnsigned) {
		t.Fatalf("no block: %v, want ErrFileUnsigned", err)
	}
	if err := StampDoc(&plain, key, 1); !errors.Is(err, ErrFileUnsigned) || plain.Encryption != nil {
		t.Fatalf("StampDoc without a block: %v", err)
	}
	// the block taken out of a stamped doc (the sealed values with it)
	noBlock := doc
	noBlock.Encryption = nil
	if err := VerifyDoc(noBlock, key); !errors.Is(err, ErrFileUnsigned) {
		t.Fatalf("block removed: %v, want ErrFileUnsigned", err)
	}
	// a MAC that is not hex never matches
	bad := doc
	e := *doc.Encryption
	e.MAC = "not hex"
	bad.Encryption = &e
	if err := VerifyDoc(bad, key); !errors.Is(err, ErrFileBadMAC) {
		t.Fatalf("non-hex MAC: %v, want ErrFileBadMAC", err)
	}
	if err := StampDoc(&doc, key[:8], 1); err == nil {
		t.Fatal("StampDoc with a short key")
	}
}

// TestVerifyDocMACFormat: the file's mac, when present, must be 64 hex
// digits; seq and mac are optional.
func TestVerifyDocMACFormat(t *testing.T) {
	t.Parallel()
	enc := testSharedEnc().enc
	if err := enc.Validate(); err != nil {
		t.Fatalf("block without seq and mac: %v", err)
	}
	for _, mac := range []string{"abc", strings.Repeat("g", 64), strings.Repeat("a", 63), strings.Repeat("a", 66)} {
		e := enc
		e.MAC = mac
		if e.Validate() == nil {
			t.Errorf("mac %q accepted", mac)
		}
		_, err := Decode(Encode(Doc{Encryption: &e}), model.Settings{})
		var fe *Error
		if !errors.As(err, &fe) || fe.Path != "encryption" || fe.Line == 0 {
			t.Errorf("Decode with mac %q: %v", mac, err)
		}
	}
	e := enc
	e.Seq, e.MAC = 12, strings.Repeat("aB", 32)
	if err := e.Validate(); err != nil {
		t.Fatalf("valid seq and mac: %v", err)
	}
}

// TestUnstamped: the encoding without seq and mac is the same for every
// stamp of one configuration and different for another configuration.
func TestUnstamped(t *testing.T) {
	t.Parallel()
	doc, key := macTestDoc(t)
	base := Unstamped(doc)
	if !bytes.Equal(base, Encode(doc)) {
		t.Fatal("Unstamped of an unstamped doc should be its encoding")
	}
	a, b := doc, doc
	if err := StampDoc(&a, key, 1); err != nil {
		t.Fatal(err)
	}
	if err := StampDoc(&b, key, 2); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(Encode(a), Encode(b)) {
		t.Fatal("stamps did not change the encoding")
	}
	if !bytes.Equal(Unstamped(a), base) || !bytes.Equal(Unstamped(b), base) {
		t.Fatal("Unstamped differs between stamps of one configuration")
	}
	if a.Encryption.Seq != 1 || a.Encryption.MAC == "" {
		t.Fatal("Unstamped changed the doc")
	}
	if s := string(Unstamped(a)); strings.Contains(s, "seq:") || strings.Contains(s, "mac:") {
		t.Fatalf("Unstamped kept the stamp:\n%s", s)
	}
	c := a
	c.Settings.MixedPort++
	if bytes.Equal(Unstamped(c), base) {
		t.Fatal("Unstamped hides a change of configuration")
	}
	plain := sampleDoc()
	if !bytes.Equal(Unstamped(plain), Encode(plain)) {
		t.Fatal("Unstamped of a doc without a block should be its encoding")
	}
}
