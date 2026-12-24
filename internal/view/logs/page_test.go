package logs

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/seqring"
	"lanflow/internal/view/colwidth"
	"lanflow/internal/view/env"
)

// logAPI serves a fixed log so tests do not depend on the fake's random lines.
type logAPI struct {
	*fake.Fake
	logs  []model.LogEntry
	epoch uint64 // the number the log was last emptied at
}

func (a *logAPI) Logs() []model.LogEntry { return append([]model.LogEntry(nil), a.logs...) }
func (a *logAPI) ClearLogs() {
	a.epoch += uint64(len(a.logs)) + 1
	a.logs = nil
}
func (a *logAPI) LogsSince(since uint64, limit int) model.LogPage {
	p := seqring.SliceSince(a.logs, a.epoch+uint64(len(a.logs)), a.epoch, since, limit)
	return model.LogPage{Entries: p.Items, Cursor: p.Cursor, Reset: p.Reset, More: p.More}
}

type rec struct{ toasts []string }

func testEnv(api *logAPI) (*env.Env, *rec) {
	r := &rec{}
	e := &env.Env{API: api, Kit: env.Basic(), Mac: true,
		Navigate: func(env.Page, string) {},
		Arg:      func(env.Page) string { return "" },
		Toast:    func(m string, bad bool) { r.toasts = append(r.toasts, m) },
		Run: func(job func() error, ok string) {
			if err := job(); err != nil {
				r.toasts = append(r.toasts, err.Error())
			} else if ok != "" {
				r.toasts = append(r.toasts, ok)
			}
		},
		Confirm: func(title, body, okLabel string, danger bool, onOK func()) { onOK() },
		Redraw:  func() {},
	}
	return e, r
}

func entries(n int) []model.LogEntry {
	base := time.Date(2026, 11, 8, 10, 21, 0, 0, time.Local)
	var out []model.LogEntry
	for i := 0; i < n; i++ {
		l := model.LogEntry{Time: base.Add(time.Duration(i) * time.Second), Level: "info", Payload: fmt.Sprintf("[TCP] 127.0.0.1:%d --> www.google.com:443 match DomainSuffix using 节点选择[东京 03]", 52000+i)}
		switch i % 10 {
		case 3:
			l.Level, l.Payload = "warning", fmt.Sprintf("[DNS] resolve api%d.example.com failed: i/o timeout", i)
		case 7:
			l.Level, l.Payload = "error", fmt.Sprintf("proxy 美国 05 health check failed #%d", i)
		}
		out = append(out, l)
	}
	return out
}

func TestLevelFilterAndSearch(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(20)}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if !tt.HasText("DomainSuffix") || !tt.HasText("resolve api") {
		t.Fatalf("log rows missing: %q", tt.Texts())
	}
	// The filter starts at 全部, which is 信息 and above (docs/design.md §5.5).
	if p.level != levelRank["info"] {
		t.Fatalf("default level %d", p.level)
	}
	// 错误 hides info and warning lines.
	if err := tt.Click("错误 2"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("DomainSuffix") || tt.HasText("resolve api") || !tt.HasText("health check failed") {
		t.Fatalf("level filter: %q", tt.Texts())
	}
	// 警告 takes the errors in.
	if err := tt.Click("警告 4"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("DomainSuffix") || !tt.HasText("resolve api") || !tt.HasText("health check failed") {
		t.Fatalf("level filter: %q", tt.Texts())
	}
	// 全部, then search.
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索日志"); err != nil {
		t.Fatal(err)
	}
	tt.Type("api13")
	for _, s := range tt.Texts() {
		if strings.Contains(s, "DomainSuffix") {
			t.Fatalf("search did not filter: %q", s)
		}
	}
	if !tt.HasText("api13.example.com") {
		t.Fatalf("search result missing: %q", tt.Texts())
	}
	tt.Type("zz")
	if !tt.HasText("没有匹配“api13zz”的日志") {
		t.Fatalf("no-match state: %q", tt.Texts())
	}
}

func TestPauseClearAndCopy(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(5)}
	e, r := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	api.logs = append(api.logs, model.LogEntry{Time: time.Now(), Level: "error", Payload: "NEW LINE"})
	tt.Frame()
	if tt.HasText("NEW LINE") {
		t.Fatal("paused list should not show new lines")
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("NEW LINE") {
		t.Fatal("resumed list should show new lines")
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制全部"); err != nil {
		t.Fatal(err)
	}
	if clip := tt.Clipboard(); !strings.Contains(clip, "NEW LINE") || !strings.Contains(clip, "10:21:00 信息 [TCP]") {
		t.Fatalf("clipboard: %q", clip)
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已复制" {
		t.Fatalf("toasts: %q", r.toasts)
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("清空"); err != nil {
		t.Fatal(err)
	}
	// Gone from the page at once, from the service once 撤销 is past.
	tt.Frame()
	if len(api.logs) == 0 || !tt.HasText("暂无日志") {
		t.Fatalf("clear: %d logs, texts %q", len(api.logs), tt.Texts())
	}
	e.FlushUndo()
	tt.Frame()
	if len(api.logs) != 0 || !tt.HasText("暂无日志") {
		t.Fatalf("clear: %d logs, texts %q", len(api.logs), tt.Texts())
	}
}

func TestFollowBottom(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(400)}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 600)
	if !p.list.AtEnd() {
		t.Fatal("the list should start at its end")
	}
	if tt.HasText("回到底部") {
		t.Fatal("no 回到底部 while following the end")
	}
	// Scroll up: the button appears; new lines mark it.
	tt.Scroll(500, 300, 0, -2000)
	tt.Frame()
	if p.list.AtEnd() || !tt.HasText("回到底部") {
		t.Fatalf("after scrolling up: atEnd=%v texts=%q", p.list.AtEnd(), tt.Texts()[:5])
	}
	api.logs = append(api.logs, model.LogEntry{Time: time.Now(), Level: "info", Payload: "later"})
	tt.Frame()
	if !tt.HasText("回到底部（有新日志）") {
		t.Fatalf("new-log hint missing: %q", tt.Texts()[:6])
	}
	if err := tt.Click("回到底部（有新日志）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.list.AtEnd() || tt.HasText("回到底部") {
		t.Fatal("回到底部 should scroll to the end and hide")
	}
}

// TestCopyAllIgnoresFilter: 「复制全部」 copies every line held, not only the
// lines the level filter and the search show (docs/design.md §5.5).
func TestCopyAllIgnoresFilter(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(20)}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if err := tt.Click("错误 2"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("搜索日志"); err != nil {
		t.Fatal(err)
	}
	tt.Type("#17")
	tt.Frame()
	if tt.HasText("DomainSuffix") || tt.HasText("#7") {
		t.Fatalf("filter not applied: %q", tt.Texts())
	}
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制全部"); err != nil {
		t.Fatal(err)
	}
	clip := tt.Clipboard()
	if n := strings.Count(clip, "\n"); n != 20 {
		t.Fatalf("copied %d lines, want all 20:\n%s", n, clip)
	}
	if !strings.Contains(clip, "信息 [TCP]") || !strings.Contains(clip, "警告 [DNS]") || !strings.Contains(clip, "错误 proxy") {
		t.Fatalf("clipboard lacks hidden lines:\n%s", clip)
	}
}

// TestSplitType: a line's "[TCP] " goes in a column of its own; other
// brackets stay with the message.
func TestSplitType(t *testing.T) {
	for _, c := range []struct{ line, typ, msg string }{
		{"[TCP] a --> b", "TCP", "a --> b"},
		{"[Sniffer] x", "Sniffer", "x"},
		{"plain line", "", "plain line"},
		{"[2001:db8::1] refused", "", "[2001:db8::1] refused"},
		{"[VeryLongType] x", "", "[VeryLongType] x"},
		{"[TCP]x", "", "[TCP]x"},
		{"[] x", "", "[] x"},
	} {
		if typ, msg := splitType(c.line); typ != c.typ || msg != c.msg {
			t.Errorf("%q: %q, %q", c.line, typ, msg)
		}
	}
}

// TestDebugLogs: ⋯ 显示调试日志 takes the debug lines into 全部, and is
// remembered.
func TestDebugLogs(t *testing.T) {
	all := entries(5)
	all[0] = model.LogEntry{Time: all[0].Time, Level: "debug", Payload: "verbose debug msg"}
	api := &logAPI{Fake: fake.NewInstant(), logs: all}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	toggle := func() {
		t.Helper()
		if err := tt.Click("更多"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("显示调试日志"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if tt.HasText("verbose debug msg") {
		t.Fatal("debug lines show unasked")
	}
	toggle()
	if !tt.HasText("verbose debug msg") || !tt.HasText("调试") || api.UIState().LogLevel != "debug" {
		t.Fatalf("asked for: level %q, texts %q", api.UIState().LogLevel, tt.Texts())
	}
	// 全部 keeps them after a look at the errors.
	for _, label := range []string{"错误", "全部"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	if !tt.HasText("verbose debug msg") {
		t.Fatal("全部 lost the debug lines")
	}
	toggle()
	if tt.HasText("verbose debug msg") || api.UIState().LogLevel != "info" {
		t.Fatalf("off again: %q", tt.Texts())
	}
}

// TestEmptyStates: each says what there is to say and no more.
func TestEmptyStates(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant()}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	if !tt.HasText("暂无日志") || tt.HasText("内核未启动") {
		t.Fatalf("running: %q", tt.Texts())
	}
	if err := api.StopCore(); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("内核未启动") {
		t.Fatalf("stopped: %q", tt.Texts())
	}
	p.paused = true
	tt.Frame()
	if !tt.HasText("暂无日志") || tt.HasText("内核未启动") {
		t.Fatalf("paused: %q", tt.Texts())
	}
	p.paused, p.query = false, "nothing"
	tt.Frame()
	if !tt.HasText("没有匹配“nothing”的日志") {
		t.Fatalf("searching: %q", tt.Texts())
	}
}

// TestDynamicLogsDoNotPolluteMeasureCache verifies that rendering >512 unique
// increasingly-long log lines neither inserts into nor evicts the global
// colwidth.measureCache, while still measuring and caching msgW/timeW/levelW.
func TestDynamicLogsDoNotPolluteMeasureCache(t *testing.T) {
	origLang := i18n.Lang()
	i18n.SetLang(i18n.ZH)
	defer i18n.SetLang(origLang)

	base := time.Date(2026, 11, 8, 10, 21, 0, 0, time.Local)
	api := &logAPI{
		Fake: fake.NewInstant(),
		logs: []model.LogEntry{
			{Time: base, Level: "info", Payload: "initial log line"},
		},
	}
	e, _ := testEnv(api)
	p := New(e)

	seedDone := false
	tt := ui.NewTester(func(c *ui.Context) {
		if !seedDone {
			seedDone = true
			for i := 0; i < 16; i++ {
				colwidth.Text(c, "", 0, 0, fmt.Sprintf("sentinel-header-%02d", i))
			}
		}
		p.View(c)
	}, 400, 120)

	if !p.colMetrics.ok || p.colMetrics.timeW <= 0 || p.colMetrics.levelW <= 0 {
		t.Fatalf("colMetrics not populated: %+v", p.colMetrics)
	}
	if !p.vis.msgOK || p.vis.msgW <= 0 {
		t.Fatalf("vis msgW not populated: ok=%v msgW=%v", p.vis.msgOK, p.vis.msgW)
	}
	initialMsgW := p.vis.msgW
	cacheBaseline := colwidth.MeasureCacheLen()
	if cacheBaseline < 16 {
		t.Fatalf("expected sentinel entries in measureCache, got %d", cacheBaseline)
	}

	// Render 520 (> maxMeasureCache=512) unique, strictly longer log payloads.
	for i := 0; i < 520; i++ {
		payload := fmt.Sprintf("dynamic-payload-%04d %s", i, strings.Repeat("a", i+32))
		api.logs[0] = model.LogEntry{
			Time:    base.Add(time.Duration(i+1) * time.Second),
			Level:   "info",
			Payload: payload,
		}
		tt.Frame()
		if got := colwidth.MeasureCacheLen(); got != cacheBaseline {
			t.Fatalf("frame %d polluted/evicted measureCache: got %d, want %d", i, got, cacheBaseline)
		}
	}
	if p.vis.msgW <= initialMsgW {
		t.Fatalf("expected msgW to grow for longer payloads: %v <= %v", p.vis.msgW, initialMsgW)
	}

	// Appending a shorter line preserves the cached longest measurement.
	prevLongest := p.vis.msgLongest
	prevMsgW := p.vis.msgW
	api.logs = append(api.logs, model.LogEntry{
		Time:    base.Add(700 * time.Second),
		Level:   "info",
		Payload: "short",
	})
	tt.Frame()
	if p.vis.msgLongest != prevLongest || p.vis.msgW != prevMsgW {
		t.Fatalf("shorter log invalidated msg cache: longest %q->%q, msgW %v->%v", prevLongest, p.vis.msgLongest, prevMsgW, p.vis.msgW)
	}
	if got := colwidth.MeasureCacheLen(); got != cacheBaseline {
		t.Fatalf("shorter log changed measureCache len: got %d, want %d", got, cacheBaseline)
	}

	// Language switch updates cached levelW/timeW metrics.
	i18n.SetLang(i18n.EN)
	tt.Frame()
	if p.colMetrics.lang != i18n.EN || p.vis.msgLang != i18n.EN {
		t.Fatalf("language change did not refresh caches: colMetrics.lang=%q vis.msgLang=%q", p.colMetrics.lang, p.vis.msgLang)
	}
}

func TestCopyFilteredAndLevelCounts(t *testing.T) {
	base := time.Date(2026, 11, 8, 10, 21, 0, 0, time.Local)
	all := append([]model.LogEntry{{Time: base.Add(-time.Second), Level: "debug", Payload: "verbose debug msg"}}, entries(20)...)
	api := &logAPI{Fake: fake.NewInstant(), logs: all}
	e, r := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1100, 700)

	// Counts per level are cached in p.vis without extra allocations:
	// 1 debug, 16 info, 2 warning (i=3,13), 2 error (i=7,17).
	wantCounts := [4]int{1, 16, 2, 2}
	if p.vis.counts != wantCounts {
		t.Fatalf("vis.counts = %v, want %v", p.vis.counts, wantCounts)
	}
	if !tt.HasText("警告 4") || !tt.HasText("错误 2") {
		t.Fatalf("level counts missing: %q", tt.Texts())
	}
	if err := tt.Click("错误 2"); err != nil {
		t.Fatal(err)
	}
	if p.level != levelRank["error"] {
		t.Fatalf("错误 set level=%d, want %d", p.level, levelRank["error"])
	}
	if tt.HasText("DomainSuffix") || tt.HasText("resolve api") || !tt.HasText("health check failed #17") {
		t.Fatalf("错误 filter not applied: %q", tt.Texts())
	}

	// Narrow further with search, then copy filtered results only.
	p.query = "#17"
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制筛选结果"); err != nil {
		t.Fatal(err)
	}
	clip := tt.Clipboard()
	if n := strings.Count(clip, "\n"); n != 1 {
		t.Fatalf("copied %d filtered lines, want 1:\n%s", n, clip)
	}
	if !strings.Contains(clip, "health check failed #17") || strings.Contains(clip, "#7") || strings.Contains(clip, "[TCP]") {
		t.Fatalf("unexpected filtered clipboard:\n%s", clip)
	}
	if len(r.toasts) == 0 || r.toasts[len(r.toasts)-1] != "已复制 1 条日志" {
		t.Fatalf("unexpected toasts: %q", r.toasts)
	}

	// Copy All still copies every entry (all 21 lines, ignoring filter).
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("复制全部"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(tt.Clipboard(), "\n"); n != len(all) {
		t.Fatalf("copy all copied %d lines, want %d", n, len(all))
	}

}

func TestPausedHighlightUnreadAndPhoneAtom(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(5)}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1100, 700)

	if !p.Wants(app.TopicLogs) {
		t.Fatal("unpaused page should want TopicLogs")
	}
	if err := tt.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !p.paused || !p.pausedAtom.Load() {
		t.Fatalf("paused=%v pausedAtom=%v, want true/true", p.paused, p.pausedAtom.Load())
	}
	if p.pausedAtSeq != 5 {
		t.Fatalf("pausedAtSeq=%d, want 5", p.pausedAtSeq)
	}
	if !tt.HasText("已暂停") || tt.HasText("恢复接收") {
		t.Fatalf("paused banner wrong: %q", tt.Texts())
	}

	// Simulate 3 TopicLogs ticks arriving while paused, with two lines: it
	// is the lines that count.
	for i := 0; i < 3; i++ {
		if p.Wants(app.TopicLogs) {
			t.Fatal("paused page must drop TopicLogs")
		}
	}
	api.logs = append(api.logs, model.LogEntry{Time: time.Now(), Level: "error", Payload: "UNREAD LINE"},
		model.LogEntry{Time: time.Now(), Level: "info", Payload: "ANOTHER"})
	tt.Frame()
	if !tt.HasText("+2 条新日志") {
		t.Fatalf("unread counter missing: %q", tt.Texts())
	}
	if tt.HasText("UNREAD LINE") {
		t.Fatal("paused view must not show unread lines")
	}

	// Clicking 继续 immediately unpauses and catches up.
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if p.paused || p.pausedAtom.Load() || !p.Wants(app.TopicLogs) || p.pausedUnread != 0 {
		t.Fatalf("not resumed cleanly: paused=%v atom=%v unread=%d", p.paused, p.pausedAtom.Load(), p.pausedUnread)
	}
	if !tt.HasText("UNREAD LINE") || tt.HasText("已暂停") {
		t.Fatalf("resumed view did not catch up: %q", tt.Texts())
	}

	// PhoneActions pause toggle must keep pausedAtom in sync.
	e.SetForm(env.FormPhone)
	phoneTester := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Gap(8).Children(func() { p.PhoneActions(c) })
	}, 400, 120)
	if err := phoneTester.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !p.paused || !p.pausedAtom.Load() || p.Wants(app.TopicLogs) {
		t.Fatalf("phone pause did not sync pausedAtom: paused=%v atom=%v", p.paused, p.pausedAtom.Load())
	}
	if err := phoneTester.Click("继续"); err != nil {
		t.Fatal(err)
	}
	if p.paused || p.pausedAtom.Load() || !p.Wants(app.TopicLogs) {
		t.Fatalf("phone resume did not sync pausedAtom: paused=%v atom=%v", p.paused, p.pausedAtom.Load())
	}
}

// TestLastLineClearsSidewaysBar: at the end of the log the last line keeps
// clear of the sideways scroll bar, which lies over the list's bottom.
func TestLastLineClearsSidewaysBar(t *testing.T) {
	logs := entries(100)
	last := "LAST " + strings.Repeat("wide ", 80)
	logs = append(logs, model.LogEntry{Time: time.Now(), Level: "info", Payload: last})
	e, _ := testEnv(&logAPI{Fake: fake.NewInstant(), logs: logs})
	p := New(e)
	const h = 600
	tt := ui.NewTester(p.View, 1000, h)
	tt.Frame()
	r, ok := tt.Find(last)
	if !ok {
		t.Fatalf("last line not shown: %q", tt.Texts())
	}
	if !p.list.AtEnd() {
		t.Error("the list should follow the end")
	}
	if bottom := r.Y + r.H; bottom > h-10 {
		t.Errorf("the last line ends at %.1f of %d, under the scroll bar", bottom, h)
	}
}

// TestPhoneFollowsEndOnReturn: a phone's list left at its end shows its end
// again, though the shell kept the scroll position of an older one.
func TestPhoneFollowsEndOnReturn(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(100)}
	e, _ := testEnv(api)
	e.SetForm(env.FormPhone)
	var st ui.ScrollState
	e.PhoneScroll = func(env.Page) *ui.ScrollState { return &st }
	p := New(e)
	show := true
	tt := ui.NewTester(func(c *ui.Context) {
		if show {
			p.View(c)
		}
	}, 390, 700)
	tt.Frame()
	if !p.list.AtEnd() || st.Y == 0 {
		t.Fatalf("the list starts at its end, tracked: %v, %v", p.list.AtEnd(), st.Y)
	}
	p.Hidden()
	show = false
	tt.Frame()
	for i := range 20 {
		api.logs = append(api.logs, model.LogEntry{Time: time.Now(), Level: "info", Payload: fmt.Sprint("away ", i)})
	}
	show = true
	tt.Frame()
	tt.Frame()
	if !p.list.AtEnd() || !tt.HasText("away 19") {
		t.Fatalf("back at the end: %v, %q", p.list.AtEnd(), tt.Texts())
	}
}

// With a search, each level counts the lines choosing it would show.
func TestLevelCountsFollowSearch(t *testing.T) {
	api := &logAPI{Fake: fake.NewInstant(), logs: entries(20)}
	e, _ := testEnv(api)
	p := New(e)
	tt := ui.NewTester(p.View, 1000, 700)
	p.query = "#7"
	tt.Frame()
	tt.Frame()
	if !tt.HasText("错误 1") || !tt.HasText("警告 1") || tt.HasText("错误 2") {
		t.Fatalf("counts: %q", tt.Texts())
	}
}
