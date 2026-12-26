package proxies

import (
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

// 全部更新 of the providers is told of while their card is folded: only open it
// says when each was updated.
func TestProvidersUpdatedTold(t *testing.T) {
	for _, open_ := range []bool{false, true} {
		f := fake.NewInstant()
		e, toasts := testEnv(f)
		e.Shows = func(p env.Page) bool { return p == env.Proxies }
		p := New(e)
		tt := open(p, 1000, 900)
		p.provOpen = open_
		tt.Frame()
		*toasts = nil
		if err := tt.Click("全部更新"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if told := len(*toasts) == 1; told == open_ {
			t.Errorf("open %v: %q", open_, *toasts)
		}
	}
}
