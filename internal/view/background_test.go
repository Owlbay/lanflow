package view

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
)

// The service process asks for agents' consent with a notice and a tray item;
// where it has no window to open, with a dialog of the system.
func TestBackgroundConsent(t *testing.T) {
	api := fake.NewInstant()
	b := NewBackground(api, BackgroundOptions{})
	var mu sync.Mutex // the dialog runs on another goroutine
	var asked, answers []string
	choice := 1 // 仅本次
	b.ask = func(title, body string, buttons []string, cancel int) int {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, title+"|"+strings.Join(buttons, ","))
		return choice
	}
	answer := func(a string) {
		mu.Lock()
		answers = append(answers, a)
		mu.Unlock()
	}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(answers)
	}
	b.AskAgentConsent(AgentConsent{Client: "mcp:claude", Agent: "claude", Kind: "write", Summary: `SetMode("global")`}, answer)
	if len(b.AgentAsks()) != 1 || len(api.Messages().Pending) != 1 {
		t.Fatalf("%d requests, in 消息 %d", len(b.AgentAsks()), len(api.Messages().Pending))
	}
	items := b.extraItems()
	if len(items) != 1 || !strings.Contains(items[0].Label, "claude") {
		t.Fatalf("tray items %v", items)
	}
	items[0].Click(items[0], nil) // runs the dialog in a goroutine
	waitUntil(t, func() bool { return len(b.AgentAsks()) == 0 })
	waitUntil(t, func() bool { return count() == 1 })
	mu.Lock()
	defer mu.Unlock()
	if answers[0] != "once" || !strings.Contains(asked[0], "始终允许,仅本次,拒绝") {
		t.Fatalf("answers %v, asked %v", answers, asked)
	}

	// A sensitive read: two buttons; dismissing the dialog denies.
	choice = -1
	mu.Unlock()
	b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "sensitive"}, answer)
	b.decide(b.AgentAsks()[0].ID)
	mu.Lock()
	if answers[1] != "deny" || !strings.Contains(asked[1], "允许,拒绝") {
		t.Fatalf("answers %v, asked %v", answers, asked)
	}

	// Withdrawn: no answer, the item goes.
	mu.Unlock()
	withdraw := b.AskAgentConsent(AgentConsent{Client: "ctl", Kind: "danger"}, answer)
	withdraw(false)
	mu.Lock()
	if len(b.AgentAsks()) != 0 || len(answers) != 2 {
		t.Fatalf("withdraw: %d requests, answers %v", len(b.AgentAsks()), answers)
	}
}

// The service process turns System notices into notifications and asks
// before quitting while the system proxy is on.
func TestBackgroundNoticesAndQuit(t *testing.T) {
	f := fake.NewInstant()
	var opened []string
	b := NewBackground(f, BackgroundOptions{ShowWindow: func(arg string) { opened = append(opened, arg) }})
	system := spySystem(b.sys)
	b.SystemNotice(app.NewNotice(app.EvConnRecovered, "x", "")) // not System: nothing
	crash := app.NewNotice(app.EvConnDown, "内核退出", "")
	b.SystemNotice(crash)
	if told := system.told(); len(told) != 1 || told[0] != "内核退出" {
		t.Fatalf("notified %q", told)
	}
	crash.Resolved = true
	b.SystemNotice(crash) // over: it goes
	if len(system.told()) != 1 || !slices.Equal(system.gone, []string{crash.Key}) {
		t.Fatalf("notified %q, taken away %q", system.told(), system.gone)
	}
	b.ask = func(string, string, []string, int) int { return 1 } // 取消
	if !f.Status().SystemProxy || b.ConfirmQuit() {
		t.Fatal("quit not confirmed while the system proxy is on")
	}
	_ = f.SetSystemProxy(false)
	if !b.ConfirmQuit() {
		t.Fatal("quit asked without the system proxy")
	}
	// TUN without the helper opens the window to ask there.
	if !f.TUNHelperInstalled() {
		b.setTUN(true)
		if opened[len(opened)-1] != OpenTUN {
			t.Fatalf("opened %v", opened)
		}
	}
	// Shortcuts are remembered before the app runs.
	if err := b.SetShortcut(model.ShortcutTUN, "CmdOrCtrl+Alt+T"); err != nil || b.keys.get(model.ShortcutTUN) != "CmdOrCtrl+Alt+T" {
		t.Fatalf("shortcut: %v", err)
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
