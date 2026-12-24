package env_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// TestHeaderHeightWithoutTools: a page's header is as high, and its title at
// the same place, with buttons beside the title or not.
func TestHeaderHeightWithoutTools(t *testing.T) {
	for _, form := range []env.Form{env.FormTablet, env.FormDesktop} {
		at := func(tools func(c *ui.Context)) (title, below float32) {
			tt := ui.NewTester(envtest.Themed(form, func(c *ui.Context) {
				var fn func()
				if tools != nil {
					fn = func() { tools(c) }
				}
				ui.Column(c).Fill().Children(func() {
					env.PageHeader(c, "检测", "", fn)
					env.Text(c, env.TextBody, "正文")
				})
			}), 1000, 600)
			h, _ := tt.Find("检测")
			b, _ := tt.Find("正文")
			return h.Y, b.Y
		}
		t1, b1 := at(nil)
		t2, b2 := at(func(c *ui.Context) {
			env.HeaderTools(c, env.Tools{Primary: &env.Btn{Label: "开始"}})
		})
		if t1 != t2 || b1 != b2 || b1 == 0 {
			t.Errorf("form %v: the title at %v, the page at %v; with a button at %v and %v", form, t1, b1, t2, b2)
		}
	}
}
