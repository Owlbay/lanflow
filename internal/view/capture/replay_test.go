package capture

import (
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

func waitFor(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		tt.Frame()
		if cond() {
			tt.Frame() // draw what the condition waited for
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out; texts %q", tt.Texts())
}

// 编辑并重新发送: the editor fills from the record (pseudo headers out,
// real credentials in), sends, and shows the answer.
func TestReplayEditor(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 900)
	p.openReplay(3, false)
	waitFor(t, tt, func() bool { p.rp.mu.Lock(); defer p.rp.mu.Unlock(); return !p.rp.loading })
	p.rp.mu.Lock()
	method, url, hdrs, body := p.rp.method, p.rp.url, p.rp.headers, p.rp.body
	p.rp.mu.Unlock()
	if method != "POST" || !strings.HasPrefix(url, "https://") || strings.Contains(hdrs, ":authority") || !strings.Contains(body, "hunter2hunter2") {
		t.Fatalf("filled: %s %s\n%s\n%s", method, url, hdrs, body)
	}
	if !tt.HasText("重新发送请求") {
		t.Fatalf("editor not shown: %q", tt.Texts())
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("200 OK") })
	p.rp.mu.Lock()
	curlDarwin := p.rp.curlFor("darwin")
	curlWin := p.rp.curlFor("windows")
	p.rp.mu.Unlock()
	if !strings.HasPrefix(curlDarwin, "curl -X 'POST' 'https://") || !strings.Contains(curlDarwin, "--data-raw") {
		t.Fatalf("darwin curl: %s", curlDarwin)
	}
	if !strings.HasPrefix(curlWin, "curl.exe -X 'POST' 'https://") || !strings.Contains(curlWin, "--data-raw") {
		t.Fatalf("windows curl: %s", curlWin)
	}
	if out := os.Getenv("REPLAY_PREVIEW"); out != "" {
		tt.SetScale(2)
		tt.Advance(time.Second)
		tt.Frame()
		w, _ := os.Create(out)
		png.Encode(w, tt.Image())
		w.Close()
	}
}

// TestReplaySendsWhatIsComposed: 发送 is usable with an address that an input
// method still composes, sends to it, and leaves the keyboard up.
func TestReplaySendsWhatIsComposed(t *testing.T) {
	arg := ""
	e, _ := testEnv(fake.NewInstant(), &arg)
	p := New(e)
	tt := ui.NewTester(envtest.Themed(env.FormTablet, p.View), 1180, 820)
	p.openReplay(3, false)
	waitFor(t, tt, func() bool { p.rp.mu.Lock(); defer p.rp.mu.Unlock(); return !p.rp.loading })
	p.rp.mu.Lock()
	p.rp.url = ""
	p.rp.mu.Unlock()
	tt.Frame()
	tt.Advance(time.Second)
	at := func(r ui.Role, name string) (x, y float32) {
		t.Helper()
		a, ok := tt.AccessByRole(r, name)
		if !ok || a.Disabled {
			t.Fatalf("%s: %+v", name, a)
		}
		return a.Bounds.X + a.Bounds.W/2, a.Bounds.Y + a.Bounds.H/2
	}
	step := func() {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		if up, _ := tt.TextInputActive(); !up {
			t.Error("the keyboard goes")
		}
	}
	tt.ClickAt(at(ui.RoleTextField, "网址"))
	step()
	tt.Compose("https://example.com/new", 23)
	step()
	x, y := at(ui.RoleButton, "发送")
	tt.FingerDown(x, y)
	step()
	tt.FingerUp(x, y)
	step()
	waitFor(t, tt, func() bool { return tt.HasText("200 OK") })
	p.rp.mu.Lock()
	defer p.rp.mu.Unlock()
	if p.rp.url != "https://example.com/new" {
		t.Errorf("sent to %q", p.rp.url)
	}
}

func TestParseHeaderLines(t *testing.T) {
	got := parseHeaderLines("A: 1\r\n\n  B :two: parts \nnovalue\n:x")
	want := []model.KV{{Key: "A", Value: "1"}, {Key: "B", Value: "two: parts"}, {Key: "novalue", Value: ""}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v", got)
		}
	}
}

// Pausing recording drops the connection rows and the topic.
func TestPauseRecording(t *testing.T) {
	api := fake.NewInstant()
	arg := ""
	e, _ := testEnv(api, &arg)
	p := New(e)
	tt := newTester(p.View, 1300, 800)
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !api.CaptureStatus().Settings.NoRecord || !tt.HasText("继续") {
		t.Fatalf("not paused: %q", tt.Texts())
	}
	if p.Wants("conns") {
		t.Fatal("still wants connections")
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if api.CaptureStatus().Settings.NoRecord || !p.Wants("conns") {
		t.Fatal("not resumed")
	}
}
