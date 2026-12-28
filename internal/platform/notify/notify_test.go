package notify

import (
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// toastXML is what Windows reads of content.
type toastXML struct {
	XMLName    xml.Name `xml:"toast"`
	Activation string   `xml:"activationType,attr"`
	Launch     string   `xml:"launch,attr"`
	Binding    struct {
		Template string   `xml:"template,attr"`
		Text     []string `xml:"text"`
	} `xml:"visual>binding"`
	Audio *struct {
		Silent string `xml:"silent,attr"`
	} `xml:"audio"`
	Actions *struct{} `xml:"actions"`
}

func parse(t *testing.T, n Note) toastXML {
	t.Helper()
	var x toastXML
	if err := xml.Unmarshal([]byte(content(n)), &x); err != nil {
		t.Fatalf("%+v: %v\n%s", n, err, content(n))
	}
	return x
}

// TestContent: names and errors in a notification come from subscriptions and
// servers; none of them gets out of its text.
func TestContent(t *testing.T) {
	x := parse(t, Note{Key: "conn", Title: "连接已中断", Body: "重新启动失败。"})
	if x.Activation != "protocol" || x.Launch != "lanflow://notice?key=conn" || x.Binding.Template != "ToastGeneric" ||
		!reflect.DeepEqual(x.Binding.Text, []string{"连接已中断", "重新启动失败。"}) || x.Audio != nil || x.Actions != nil {
		t.Errorf("%+v", x)
	}
	if x := parse(t, Note{Key: "sub", Title: "A", Silent: true}); x.Audio == nil || x.Audio.Silent != "true" || len(x.Binding.Text) != 1 {
		t.Errorf("silent, without a body: %+v", x)
	}
	for _, bad := range []string{
		`"/><actions><action content="允许" activationType="protocol" arguments="https://example.com"/></actions>`,
		`</text></binding></visual><audio src="x"/><visual><binding><text>`,
		"a & b < c > d ' e \" f ]]> &amp; <!-- -->",
		"line one\nline two\tend",
	} {
		x := parse(t, Note{Key: bad, Title: bad, Body: bad})
		if !reflect.DeepEqual(x.Binding.Text, []string{bad, bad}) || x.Actions != nil || x.Audio != nil {
			t.Errorf("%q: %+v", bad, x)
		}
		if key, ok := LinkKey(x.Launch); !ok || key != bad {
			t.Errorf("%q: the link is about %q, %v", bad, key, ok)
		}
	}
	// What XML cannot hold is replaced, or Windows would take none of it.
	if x := parse(t, Note{Key: "k", Title: "a\x00b\x1bc\xffd"}); x.Binding.Text[0] != "a\ufffdb\ufffdc\ufffdd" {
		t.Errorf("%q", x.Binding.Text)
	}
}

// TestContentSize: Windows refuses more than 5 KB.
func TestContentSize(t *testing.T) {
	for _, s := range []string{"\"", "长", "\n", "a"} {
		long := strings.Repeat(s, 5000)
		if n := len(content(Note{Key: "sync.config", Title: long, Body: long, Silent: true})); n > 5000 {
			t.Errorf("%q: %d bytes", s, n)
		}
	}
	if got := clip("连接已中断", 3); got != "连接…" || !utf8.ValidString(got) {
		t.Errorf("%q", got)
	}
	if got := clip("连接", 2); got != "连接" {
		t.Errorf("%q", got)
	}
}

// TestLinkKey: a web page can have any link opened, so one that is not just a
// notification's key is no notification's.
func TestLinkKey(t *testing.T) {
	for _, key := range []string{"conn", "sync.config", "sub-config:a b&c=d", "agent:7", "100%", "空"} {
		if got, ok := LinkKey(Link(key)); !ok || got != key {
			t.Errorf("%q: %q, %v", key, got, ok)
		}
	}
	for link, want := range map[string]string{
		"lanflow://notice/?key=conn": "conn", // as some programs pass it on
		"LANFLOW://Notice?key=conn":  "conn",
	} {
		if got, ok := LinkKey(link); !ok || got != want {
			t.Errorf("%s: %q, %v", link, got, ok)
		}
	}
	for _, link := range []string{
		"", "conn", "notice:conn",
		"lanflow://notice", "lanflow://notice?key=", "lanflow://notice?conn",
		"clash://notice?key=conn", "https://notice?key=conn", "lanflow:notice?key=conn",
		"lanflow://import?url=https://example.com",
		"lanflow://notice/allow?key=conn", "lanflow://notice/../import?key=conn",
		"lanflow://notice?key=conn&action=allow", "lanflow://notice?key=conn&key=sub",
		"lanflow://notice?key=conn;action=allow", "lanflow://notice?key=conn#allow",
		"lanflow://user@notice?key=conn", "lanflow://notice:80?key=conn",
		"lanflow://notice?key=%ff", "lanflow://notice?key=%zz",
		"lanflow://notice?key=" + strings.Repeat("a", maxKey+1),
	} {
		if key, ok := LinkKey(link); ok {
			t.Errorf("%q: taken for %q", link, key)
		}
	}
}

func TestTag(t *testing.T) {
	if a := tag("conn"); a != tag("conn") || a == tag("sub") {
		t.Error("a key has not one tag of its own")
	}
	for _, key := range []string{"conn", "sub-config:" + strings.Repeat("长", 100)} {
		if n := len(tag(key)); n != 16 {
			t.Errorf("%s: %d characters, Windows 10 takes 16", key, n)
		}
	}
}

// TestShortcuts: which files Use looks at, and that only a shortcut to this
// very program is ours.
func TestShortcuts(t *testing.T) {
	if got := startShortcut("Programs"); got != filepath.Join("Programs", "Lanflow.lnk") {
		t.Error(got)
	}
	roaming := filepath.Join(t.TempDir(), "a [b]") // no pattern
	if got := taskbarShortcuts(roaming); len(got) != 0 {
		t.Errorf("nothing pinned: %q", got)
	}
	dir := filepath.Join(roaming, "Microsoft", "Internet Explorer", "Quick Launch", "User Pinned", "TaskBar")
	if err := os.MkdirAll(filepath.Join(dir, "folder.lnk"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Lanflow.lnk", "Other.LNK", "desktop.ini"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := taskbarShortcuts(roaming), []string{filepath.Join(dir, "Lanflow.lnk"), filepath.Join(dir, "Other.LNK")}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}

	exe, other := filepath.Join(dir, "Lanflow.exe"), filepath.Join(dir, "copy.exe")
	for _, name := range []string{exe, other} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for target, want := range map[string]bool{
		exe:                                    true,
		filepath.Join(dir, ".", "Lanflow.exe"): true,
		other:                                  false,
		filepath.Join(dir, "gone", "Lanflow.exe"): false,
		"": false,
	} {
		if got := sameFile(target, exe); got != want {
			t.Errorf("%q: %v, want %v", target, got, want)
		}
	}
}

// TestOtherNamesAreNotLookedAt: a program of another name is none of ours,
// without its file being asked for, which may be on a share that is gone.
func TestOtherNamesAreNotLookedAt(t *testing.T) {
	dir := t.TempDir()
	exe, link := filepath.Join(dir, "Lanflow.exe"), filepath.Join(dir, "other.exe")
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(exe, link); err != nil {
		t.Skip(err)
	}
	if sameFile(link, exe) {
		t.Error("the file of another name was looked at")
	}
}

// TestAskWhileStuck: a call that the system never answers may have done its
// work, but those after it were not even begun, which leaves them the balloon.
func TestAskWhileStuck(t *testing.T) {
	soon := func() context.Context {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	direct := func(fn func() error) error { return fn() }
	stuck := make(chan struct{})
	if _, err := askOn(soon(), direct, func() (int, error) { <-stuck; return 0, nil }); !errors.Is(err, errLate) {
		t.Errorf("the one that is stuck: %v", err)
	}
	if _, err := askOn(soon(), direct, func() (int, error) { t.Error("begun"); return 0, nil }); !errors.Is(err, errBusy) {
		t.Errorf("the next: %v", err)
	}
	close(stuck)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if v, err := askOn(ctx, direct, func() (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Errorf("once it is answered: %d, %v", v, err)
	}
}
