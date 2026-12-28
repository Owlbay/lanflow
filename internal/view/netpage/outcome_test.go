package netpage

import (
	"errors"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
)

type noFlush struct{ *fake.Fake }

func (noFlush) FlushDNSCache() error { return errors.New("core: no answer") }

// A cache that was not cleared says so in a card's title, the error behind it.
func TestFlushFailure(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = noFlush{f}
	var said []env.Note
	e.Notify = func(n env.Note) { said = append(said, n) }
	p := New(e)
	tt := open(p, 1400)
	for _, s := range []string{"DNS 查询", "清除 DNS 缓存"} {
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	if len(said) != 1 || said[0].Level != env.Attention || said[0].Title != "DNS 缓存没有清除" || said[0].Raw != "core: no answer" {
		t.Errorf("%+v", said)
	}
}
