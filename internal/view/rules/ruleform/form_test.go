package ruleform

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

func testEnv(f *fake.Fake) *env.Env {
	return &env.Env{API: f, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(string, bool) {},
		Run:      func(job func() error, _ string) { _ = job() },
		Confirm:  func(_, _, _ string, _ bool, onOK func()) { onOK() },
		Redraw:   func() {},
	}
}

// The dialog refuses what the service refuses, in the same words, before it
// asks the service.
func TestValidateIsTheServiceCheck(t *testing.T) {
	for _, r := range []model.CustomRule{
		{Type: "DOMAIN-SUFFIX", Payload: "*.Google.com", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "例子.中国", Target: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "a.*.com", Target: "DIRECT"},
		{Type: "DOMAIN", Payload: "*.google.com", Target: "DIRECT"},
		{Type: "DOMAIN-KEYWORD", Payload: "谷歌", Target: "DIRECT"},
		{Type: "IP-CIDR", Payload: "1.2.3.0/08", Target: "DIRECT"},
		{Type: "IP-CIDR", Payload: "::ffff:1.2.3.4", Target: "DIRECT"},
		{Type: "PROCESS-NAME", Payload: "Google Chrome", Target: "DIRECT"},
		{Type: "GEOSITE", Payload: "cn", Target: "DIRECT"},
		{Type: "DOMAIN", Payload: "a.com"},
	} {
		want := ""
		if _, err := app.NormalizeCustomRule(r); err != nil {
			want = err.Error()
		}
		if got := Validate(r); got != want {
			t.Errorf("Validate(%+v) = %q, want %q", r, got, want)
		}
	}
}

func TestSaveNormalizesAndExplains(t *testing.T) {
	f := fake.NewInstant()
	e := testEnv(f)
	var form Form
	form.Open(model.CustomRule{Type: "DOMAIN-SUFFIX", Payload: " *.例子.中国 ", Target: "DIRECT"})
	tt := ui.NewTester(func(c *ui.Context) { form.View(c, e) }, 800, 600)
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if form.IsOpen() {
		t.Fatalf("not saved: %s", form.Error())
	}
	saved := f.CustomRules()[0]
	if saved.Payload != "xn--fsqu00a.xn--fiqs8s" {
		t.Fatalf("saved %+v", saved)
	}

	form.Open(model.CustomRule{ID: saved.ID, Type: "DOMAIN", Payload: "*.google.com", Target: "REJECT"})
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if !form.IsOpen() || !strings.Contains(form.Error(), "请把类型改为「域名后缀」，内容写 google.com") || !tt.HasText(form.Error()) {
		t.Fatalf("open %v, error %q, shown %q", form.IsOpen(), form.Error(), tt.Texts())
	}
	if f.CustomRules()[0] != saved {
		t.Fatalf("the refused rule was saved: %+v", f.CustomRules()[0])
	}
}
