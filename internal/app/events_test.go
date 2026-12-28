package app

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"lanflow/internal/core"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/profile"
)

// sourcesUnder parses the Go files below dir, tests left out.
func sourcesUnder(t *testing.T, dir string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		files[filepath.ToSlash(p)] = f
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// raisedEvents are the constants handed to NewNotice in f, by name: written
// there, or assigned to the variable that is.
func raisedEvents(t *testing.T, path string, f *ast.File) []string {
	t.Helper()
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		vars := map[string][]string{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
				for i, l := range a.Lhs {
					v, ok1 := l.(*ast.Ident)
					ev, ok2 := a.Rhs[i].(*ast.Ident)
					if ok1 && ok2 && strings.HasPrefix(ev.Name, "Ev") {
						vars[v.Name] = append(vars[v.Name], ev.Name)
					}
				}
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch f := c.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			if name != "NewNotice" {
				return true
			}
			switch a := c.Args[0].(type) {
			case *ast.Ident:
				if strings.HasPrefix(a.Name, "Ev") {
					out = append(out, a.Name)
				} else if evs := vars[a.Name]; len(evs) > 0 {
					out = append(out, evs...)
				} else {
					t.Errorf("%s: %s: which event NewNotice(%s, …) is cannot be read", path, fn.Name.Name, a.Name)
				}
			case *ast.SelectorExpr:
				if strings.HasPrefix(a.Sel.Name, "Ev") {
					out = append(out, a.Sel.Name) // app.EvX
				} else if path != "notices.go" { // a withdrawal of n.Event
					t.Errorf("%s: %s: NewNotice of %s", path, fn.Name.Name, a.Sel.Name)
				}
			}
			return true
		})
	}
	return out
}

// TestEventTable: every notice Lanflow raises is a row of the table with a
// key, a level, a category, a place and an end, and every row is raised, or
// says which task card will.
func TestEventTable(t *testing.T) {
	levels := []NoticeLevel{NoticeProgress, NoticeRecord, NoticeNews, NoticeAttention, NoticeFailed, NoticeDecide}
	categories := []NoticeCategory{CategoryConn, CategorySubs, CategoryAsks, NoCategory}
	forms := []NoticeForm{FormNone, FormBadge, FormPill, FormCard, FormDialog}
	keeps := []NoticeKeep{RecordNone, RecordRecent, RecordPending}
	seen := map[EventID]bool{}
	for _, r := range eventRows {
		if seen[r.id] {
			t.Errorf("%s is in the table twice", r.id)
		}
		seen[r.id] = true
		if r.key == "" || !slices.Contains(levels, r.level) || !slices.Contains(categories, r.category) ||
			!slices.Contains(forms, r.form) || !slices.Contains(keeps, r.record) || r.place == "" || r.until == "" {
			t.Errorf("%s lacks a column: %+v", r.id, r)
		}
		if r.system {
			if r.category == NoCategory {
				t.Errorf("%s becomes a system notification no switch turns off", r.id)
			}
			if r.place == NoPlace {
				t.Errorf("a click on the system notification of %s leads nowhere", r.id)
			}
			if r.record == RecordNone {
				t.Errorf("%s is told by the system and kept nowhere", r.id)
			}
		}
		if (r.level == NoticeRecord || r.level == NoticeProgress) && r.system {
			t.Errorf("%s asks for nothing and becomes a system notification", r.id)
		}
		if r.record == RecordPending && r.until == UntilNever && r.id != EvSettingsFile { // spec §2.3: it has no end
			t.Errorf("%s waits for the user for ever", r.id)
		}
		if r.actions[0] == NoAction && r.actions[1] != NoAction {
			t.Errorf("%s has a second button without a first", r.id)
		}
		n := NewNotice(r.id, "t", "").About("s")
		for _, a := range r.actions {
			if (a != NoAction) != (n.Label(a) != "") {
				t.Errorf("%s: the button %q reads %q", r.id, a, n.Label(a))
			}
			if a == ActOpen && r.place == NoPlace {
				t.Errorf("%s: its button leads nowhere", r.id)
			}
		}
		if strings.HasSuffix(r.key, ":") && n.Key != r.key+"s" {
			t.Errorf("%s: key %q lacks the subject", r.id, n.Key)
		}
		if p := PlaceOf(n.Key); r.system && r.runsHere() && (p != r.place || p == NoPlace) {
			t.Errorf("PlaceOf(%q) is %q, the row of %s says %q", n.Key, p, r.id, r.place)
		}
	}

	for ev, want := range map[EventID]string{EvServiceOld: "重启", EvServiceSilent: "重新启动"} {
		if got := NewNotice(ev, "t", "").Label(ActRestartServer); got != want {
			t.Errorf("the button of %s reads %q, want %q", ev, got, want)
		}
	}

	// The constants, with their values.
	files := sourcesUnder(t, ".")
	ids := map[string]EventID{}
	ast.Inspect(files["events.go"], func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok {
			if typ, ok := v.Type.(*ast.Ident); ok && typ.Name == "EventID" {
				ids[v.Names[0].Name] = EventID(strings.Trim(v.Values[0].(*ast.BasicLit).Value, `"`))
			}
		}
		return true
	})
	if len(ids) != len(eventRows) {
		t.Errorf("%d events, %d rows", len(ids), len(eventRows))
	}
	for name, id := range ids {
		if eventByID[id] == nil {
			t.Errorf("%s (%s) is not in the table", name, id)
		}
	}

	// Who raises them.
	raised := map[EventID]bool{}
	for path, f := range files {
		if strings.HasPrefix(path, "fake/") {
			continue // stands in for the service
		}
		for _, name := range raisedEvents(t, path, f) {
			raised[ids[name]] = true
		}
	}
	for path, f := range sourcesUnder(t, "../view") { // what the window tells by itself
		for _, name := range raisedEvents(t, path, f) {
			raised[ids[name]] = true
		}
	}
	for _, r := range eventRows {
		switch {
		case r.waits == "" && !raised[r.id]:
			t.Errorf("nothing raises %s; a row that waits for a task card says which", r.id)
		case r.waits != "" && raised[r.id]:
			t.Errorf("%s is raised now: take %q out of its row", r.id, r.waits)
		}
	}

	// And only through the table.
	for _, dir := range []string{".", "../rpc", "../split", "../view"} {
		for path, f := range sourcesUnder(t, dir) {
			if path == "events.go" || path == "notices.go" {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				c, ok := n.(*ast.CompositeLit)
				if !ok || len(c.Elts) == 0 {
					return true
				}
				typ := c.Type
				if s, ok := typ.(*ast.SelectorExpr); ok {
					if x, ok := s.X.(*ast.Ident); !ok || x.Name != "app" {
						return true
					}
					typ = s.Sel
				}
				if id, ok := typ.(*ast.Ident); ok && id.Name == "Notice" {
					t.Errorf("%s/%s makes a Notice without NewNotice", dir, path)
				}
				return true
			})
		}
	}
}

// TestOneFailureOnePlace: an update whose content does not work is told once,
// whoever asked for it: by the notice, and not again by the error returned or
// by the notice of a failed automatic update.
func TestOneFailureOnePlace(t *testing.T) {
	broken := func(t *testing.T) (*harness, model.Subscription) {
		h := newHarness(t, nil)
		must(t, h.s.StartCore())
		cur, _ := h.store.Current()
		cur.AutoUpdateHours = 6
		cur, _ = h.store.Put(cur)
		h.prof.fetched = profile.Fetched{Data: []byte("proxies: [bad]\n")}
		h.core.validateErr = errors.New("proxy 'xx' not found")
		h.s.TakeNotices()
		return h, cur
	}
	one := func(t *testing.T, h *harness, form NoticeForm) {
		t.Helper()
		ns := h.s.TakeNotices()
		if len(ns) != 1 || ns[0].Event != EvSubInvalid || ns[0].Form != form || ns[0].System || !strings.Contains(ns[0].Raw, "proxy 'xx' not found") {
			t.Fatalf("notices %+v, want the one of the content", ns)
		}
	}
	t.Run("automatic", func(t *testing.T) {
		h, _ := broken(t)
		clock := fakeClock(h)
		h.s.runAutoUpdates()
		one(t, h, FormCard)
		// Still broken after a day: one more, that it is out of date.
		clock.pass(staleAfter)
		h.s.runAutoUpdates()
		var stale int
		for _, n := range h.s.TakeNotices() {
			switch n.Event {
			case EvSubStale:
				stale++
			case EvSubInvalid:
				if n.Count != 2 {
					t.Errorf("the same content again: %+v", n)
				}
			default:
				t.Errorf("notice %+v", n)
			}
		}
		if stale != 1 {
			t.Fatalf("%d notices that it is out of date", stale)
		}
	})
	t.Run("by the user", func(t *testing.T) {
		h, cur := broken(t)
		err := h.s.UpdateSubscription(cur.ID)
		if !errors.Is(err, ErrInvalidConfig) || !Told(err) {
			t.Fatalf("error %v, told %v", err, Told(err))
		}
		one(t, h, FormDialog)
	})
	t.Run("all by the user", func(t *testing.T) {
		h, _ := broken(t)
		if err := h.s.UpdateAllSubscriptions(); err == nil || !Told(err) {
			t.Fatalf("error %v, told %v", err, Told(err))
		}
		one(t, h, FormDialog)
	})
	t.Run("two of all", func(t *testing.T) {
		h, cur := broken(t)
		_, _ = h.store.Put(model.Subscription{Name: "乙机场", Source: "url", URL: "https://example.com/b"})
		err := h.s.UpdateAllSubscriptions()
		if err == nil || Told(err) || !strings.Contains(err.Error(), cur.Name) || !strings.Contains(err.Error(), "乙机场") {
			t.Fatalf("error %v, told %v: of two dialogs one is seen", err, Told(err))
		}
	})
	t.Run("one of all not told", func(t *testing.T) {
		h, _ := broken(t)
		_, _ = h.store.Put(model.Subscription{Name: "没有链接", Source: "url", NeedsURL: true})
		if err := h.s.UpdateAllSubscriptions(); err == nil || Told(err) {
			t.Fatalf("error %v, told %v: a failure no notice told would be lost", err, Told(err))
		}
	})
	t.Run("switching", func(t *testing.T) {
		h, _ := broken(t)
		other, _ := h.store.Put(model.Subscription{Name: "备用机场", Source: "url", URL: "https://example.com/b"})
		must(t, h.store.SetContent(other.ID, []byte("proxies: [bad]\n")))
		if err := h.s.UseSubscription(other.ID); err == nil || !Told(err) {
			t.Fatalf("error %v, told %v", err, Told(err))
		}
		one(t, h, FormDialog)
	})
	t.Run("a download that failed", func(t *testing.T) {
		h, cur := broken(t)
		h.prof.fetchErr = errors.New("HTTP 502")
		if err := h.s.UpdateSubscription(cur.ID); err == nil || Told(err) {
			t.Fatalf("error %v, told %v: no notice says it", err, Told(err))
		}
		if ns := h.s.TakeNotices(); len(ns) != 0 {
			t.Fatalf("told twice: %+v", ns)
		}
	})
}

// The same event again updates the notice that stands and counts up.
func TestRaiseCounts(t *testing.T) {
	h := newHarness(t, nil)
	clock := fakeClock(h)
	first := clock.now()
	raise := func(ev EventID, title string) Notice {
		t.Helper()
		h.s.Raise(NewNotice(ev, title, ""))
		ns := h.s.TakeNotices()
		if len(ns) != 1 {
			t.Fatalf("notices %+v", ns)
		}
		return ns[0]
	}
	raise(EvBackupFailed, "a")
	clock.pass(5 * time.Hour)
	if n := raise(EvBackupFailed, "a"); n.Count != 2 || !n.Since.Equal(first) || !n.At.Equal(clock.now()) {
		t.Fatalf("again: %+v", n)
	}
	h.s.Settle(UntilBackedUp)
	if ns := h.s.TakeNotices(); len(ns) != 1 || !ns[0].Resolved || ns[0].Title != "" {
		t.Fatalf("withdrawal %+v", ns)
	}
	h.s.Settle(UntilBackedUp)
	if ns := h.s.TakeNotices(); len(ns) != 0 {
		t.Fatalf("withdrawn twice: %+v", ns)
	}
	if n := raise(EvBackupFailed, "a"); n.Count != 1 {
		t.Fatalf("counted across the withdrawal: %+v", n)
	}

	// What nothing ends counts within the hour, one title at a time.
	raise(EvConnRecovered, "a")
	clock.pass(10 * time.Minute)
	if n := raise(EvConnRecovered, "a"); n.Count != 2 {
		t.Fatalf("within the hour: %+v", n)
	}
	if n := raise(EvConnRecovered, "b"); n.Count != 1 {
		t.Fatalf("another title: %+v", n)
	}
	clock.pass(noticeMerge)
	if n := raise(EvConnRecovered, "b"); n.Count != 1 {
		t.Fatalf("an hour later: %+v", n)
	}

	// About two things: each by itself.
	h.s.Raise(NewNotice(EvSubInvalid, "a", "").About("s1"))
	h.s.Raise(NewNotice(EvSubInvalid, "b", "").About("s2"))
	h.s.TakeNotices()
	h.s.SettleAbout(UntilSubValid, "s1")
	if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Key != "sub-config:s1" {
		t.Fatalf("withdrew %+v", ns)
	}
	if n, ok := h.s.standing(EvSubInvalid); !ok || n.Subject != "s2" {
		t.Fatalf("standing %+v", n)
	}
}

// A notice that began anew after its withdrawal does not look like the old one
// going on, though both come at once.
func TestWithdrawnAndRaisedAnew(t *testing.T) {
	h := newHarness(t, nil)
	h.s.Raise(NewNotice(EvSubStale, "a", ""))
	h.s.TakeNotices()
	h.s.Settle(UntilSubsUpdated)
	h.s.Raise(NewNotice(EvSubStale, "b", ""))
	h.s.Raise(NewNotice(EvSubStale, "b", ""))
	if ns := h.s.TakeNotices(); len(ns) != 2 || !ns[0].Resolved || ns[1].Title != "b" || ns[1].Count != 2 {
		t.Fatalf("got %+v", ns)
	}
}

func TestStandingNotices(t *testing.T) {
	down, sub := NewNotice(EvConnDown, "a", ""), NewNotice(EvSubInvalid, "b", "").About("s1")
	over := NewNotice(EvConnDown, "", "")
	over.Resolved = true
	if got := StandingNotices([]Notice{down, sub, over}); len(got) != 1 || got[0].Event != sub.Event {
		t.Fatalf("got %+v", got)
	}
	if got := StandingNotices([]Notice{over, down}); len(got) != 1 || got[0].Event != down.Event || got[0].Resolved {
		t.Fatalf("raised again after its withdrawal: %+v", got)
	}
}

// Notices of the previous run go on where it left them.
func TestResumeNotices(t *testing.T) {
	t.Run("a day of failures across a restart", func(t *testing.T) {
		h, clock := failingSub(t)
		h.s.runAutoUpdates()
		kept := h.s.TakeNotices()
		clock.pass(staleAfter - time.Hour)
		s2, err := newServiceWith(h.s.opt, h.s.d)
		must(t, err)
		defer s2.Shutdown()
		s2.d.now = clock.now
		s2.started = clock.now()
		s2.resumeNotices(kept)
		clock.pass(time.Hour)
		s2.runAutoUpdates()
		if _, ok := s2.standing(EvSubStale); !ok {
			t.Fatalf("the day began again with the restart: %+v", s2.TakeNotices())
		}
	})
	t.Run("over meanwhile", func(t *testing.T) {
		h := newHarness(t, nil)
		h.s.resumeNotices([]Notice{
			NewNotice(EvRecovery, "a", ""),
			NewNotice(EvSubInvalid, "a", "").About("gone"),
			NewNotice(EvSubInvalid, "a", "").About(h.s.Status().CurrentSubscription),
			NewNotice(EvDNSNotRestored, "a", ""),
			NewNotice(EvConnRecovered, "a", ""),
			NewNotice(EvConnDown, "a", ""),
		})
		var over []EventID
		for _, n := range h.s.TakeNotices() {
			if !n.Resolved || n.Event == EvSubInvalid && n.Subject != "gone" {
				t.Errorf("notice %+v", n)
			}
			over = append(over, n.Event)
		}
		slices.Sort(over)
		if want := []EventID{EvDNSNotRestored, EvRecovery, EvSubInvalid}; !slices.Equal(over, want) {
			t.Fatalf("withdrew %v, want %v", over, want)
		}
		must(t, h.s.StartCore())
		withdrawn(t, h, EvConnDown)
	})
	t.Run("an hour without an interruption", func(t *testing.T) {
		h := newHarness(t, nil)
		n := NewNotice(EvConnUnstable, "a", "")
		n.At = time.Now().Add(-unstableWithin)
		h.s.resumeNotices([]Notice{n})
		withdrawn(t, h, EvConnUnstable)
	})
}

// winsock is an error of a connection on Windows: its number, and the system's
// text of it.
type winsock struct {
	errno syscall.Errno
	text  string
}

func (e winsock) Error() string { return "wsarecv: " + e.text }
func (e winsock) Unwrap() error { return e.errno }

func TestReason(t *testing.T) {
	defer i18n.SetLang(i18n.Lang())
	i18n.SetLang(i18n.ZH)
	const (
		noHost  = "找不到服务器，请检查网络和地址。"
		timeout = "连接超时。"
		refused = "服务器拒绝了连接。"
		noNet   = "现在没有可用的网络。"
		cut     = "连接被中断。"
		cert    = "服务器的证书无效。"
	)
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{&net.DNSError{Name: "x.example", IsNotFound: true}, noHost},
		{fmt.Errorf("get: %w", context.DeadlineExceeded), timeout},
		{timeoutErr{}, timeout},
		{fmt.Errorf("dial: %w", syscall.ECONNREFUSED), refused},
		{fmt.Errorf("dial: %w", syscall.ENETUNREACH), noNet},
		{fmt.Errorf("read: %w", syscall.ECONNRESET), cut},
		// Windows, whose text may be in the system's language
		{winsock{10061, "由于目标计算机积极拒绝，无法连接。"}, refused},
		{winsock{10054, "远程主机强迫关闭了一个现有的连接。"}, cut},
		{winsock{10053, "你的主机中的软件中止了一个已建立的连接。"}, cut},
		{errors.New("connectex: No connection could be made because the target machine actively refused it."), refused},
		{errors.New("wsarecv: An existing connection was forcibly closed by the remote host."), cut},
		{errors.New(`Get "https://a.example": dial tcp: lookup a.example: no such host`), noHost},
		{errors.New("dial tcp 203.0.113.1:443: i/o timeout"), timeout},
		{errors.New("read: connection reset by peer"), cut},
		{errors.New("tls: failed to verify certificate: x509: certificate has expired"), cert},
		{errors.New("下载失败：HTTP 502"), "服务器返回了错误（HTTP 502）。"},
		{errors.New("HTTP/1.1 404 Not Found"), "服务器返回了错误（HTTP 404）。"},
		{fmt.Errorf("无法启动系统 VPN：%w", &core.VPNConfigError{Err: errors.New("Config: IPC failed")}), "系统没能读取或保存 VPN 配置，请稍后重试。"},
		{errors.New("Start: IPC failed"), ""}, // by its kind, not by what iOS says
		{errors.New("HTTP 端口 4040 被占用"), ""},
		{errors.New("覆写 YAML 有误"), ""},
		{fmt.Errorf("%w：timeout exceeded", ErrInvalidConfig), ""},
	} {
		if got := Reason(c.err); got != c.want {
			t.Errorf("Reason(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	// The reason is read, the original text is kept.
	n := NewNotice(EvBackupFailed, "t", "").Because(errors.New("dial tcp: i/o timeout"))
	if n.Detail != timeout || n.Raw != "dial tcp: i/o timeout" {
		t.Fatalf("notice %+v", n)
	}
	if n := NewNotice(EvBackupFailed, "t", "d").Because(errors.New("i/o timeout")); n.Detail != "d" {
		t.Fatalf("what holds now was replaced: %+v", n)
	}
}

func TestTold(t *testing.T) {
	err := AsTold(fmt.Errorf("x: %w", ErrInvalidConfig))
	if !Told(err) || !errors.Is(err, ErrInvalidConfig) || err.Error() != "x: "+ErrInvalidConfig.Error() || AsTold(err) != err {
		t.Fatalf("%v", err)
	}
	if AsTold(nil) != nil || Told(nil) || Told(errors.New("x")) {
		t.Fatal("told without a notice")
	}
	if !Told(fmt.Errorf("y: %w", err)) {
		t.Fatal("wrapped: no longer told")
	}
	// Whether the user hears of it without a window goes by the notice.
	if ToldAway(err) || ToldAway(nil) || ToldAway(asToldBy(NewNotice(EvSubInvalid, "a", ""), ErrInvalidConfig)) {
		t.Error("told by the system, which no one was")
	}
	away := asToldBy(NewNotice(EvConnDown, "a", ""), ErrInvalidConfig)
	if !Told(away) || !ToldAway(fmt.Errorf("y: %w", away)) || !errors.Is(away, ErrInvalidConfig) || asToldBy(NewNotice(EvConnDown, "a", ""), nil) != nil {
		t.Errorf("not told by the system: %v", away)
	}
}

// TestWithdraw: what nothing ends by itself can be taken back: whoever has it
// hears so, and another one like it does not go with it. 最近 keeps that it
// happened.
func TestWithdraw(t *testing.T) {
	h := newHarness(t, nil)
	port, mode := NewNotice(EvTrayFailed, "端口被占用", ""), NewNotice(EvTrayFailed, "切换模式失败", "")
	h.s.Raise(port)
	h.s.Raise(mode)
	h.s.Raise(port)
	h.s.TakeNotices()
	h.s.Withdraw(port)
	ns := h.s.TakeNotices()
	if len(ns) != 1 || !ns[0].Resolved || !ns[0].Same(port) || ns[0].Same(mode) || !ns[0].System {
		t.Fatalf("handed out %+v", ns)
	}
	if n := len(h.s.Messages().Recent); n != 2 {
		t.Errorf("%d in 最近, want both", n)
	}
	// Not taken yet, it is there no more for who shows what stands.
	h.s.Raise(port)
	h.s.Withdraw(port)
	if ns := StandingNotices(h.s.TakeNotices()); len(ns) != 0 {
		t.Errorf("still stands: %+v", ns)
	}
	// It counts anew.
	h.s.Raise(port)
	if ns := h.s.TakeNotices(); len(ns) != 1 || ns[0].Count != 1 {
		t.Errorf("raised anew: %+v", ns)
	}
}
