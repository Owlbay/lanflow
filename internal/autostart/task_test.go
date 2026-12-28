package autostart

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

type fakeTaskStore struct {
	def    []byte // as schtasks /Query /XML wrote it
	has    bool
	delErr error
}

func (f *fakeTaskStore) Query() ([]byte, bool) { return f.def, f.has }
func (f *fakeTaskStore) Delete() error {
	if f.delErr != nil {
		return f.delErr
	}
	f.has = false
	return nil
}

func taskXML(exe, trigger string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><LogonTrigger><Enabled>` + trigger + `</Enabled></LogonTrigger></Triggers>
  <Settings><Enabled>true</Enabled></Settings>
  <Actions><Exec><Command>"` + exe + `"</Command></Exec></Actions>
</Task>`
}

// gbkTask is such a definition piped on a system of code page 936, with the
// Chinese of its path (客户端) as that writes it.
var gbkTask = []byte(strings.Replace(taskXML(`C:\Lanflow @\Lanflow.exe`, "true"), "@", "\xbf\xcd\xbb\xa7\xb6\xcb", 1))

// convertOEM has f in place of the system's conversion: Windows converts the
// bytes of any code page to some text, so what is read of gbkTask is up to it.
func convertOEM(t *testing.T, f func([]byte) string) {
	was := oemText
	t.Cleanup(func() { oemText = was })
	oemText = f
}

func asIs(b []byte) string { return string(b) }

func TestParseTaskCommand(t *testing.T) {
	const exe = `C:\Users\Alice\Lanflow 客户端\Lanflow.exe`
	u16 := []byte{0xFF, 0xFE}
	for _, v := range utf16.Encode([]rune(taskXML(exe, "true"))) {
		u16 = append(u16, byte(v), byte(v>>8))
	}
	for _, data := range [][]byte{u16, []byte(taskXML(exe, "true"))} {
		if have, ok := parseTaskCommand(data); !ok || have != exe {
			t.Fatalf("command %q %v", have, ok)
		}
	}
	if have, ok := parseTaskCommand([]byte(taskXML(exe, "false"))); !ok || have != "" {
		t.Fatalf("a disabled trigger starts nothing: %q %v", have, ok)
	}
	convertOEM(t, asIs)
	if _, ok := parseTaskCommand(gbkTask); ok {
		t.Fatal("read bytes of a code page as if they were UTF-8")
	}
	convertOEM(t, func(b []byte) string { return strings.Replace(string(b), "\xbf\xcd\xbb\xa7\xb6\xcb", "客户端", 1) })
	if have, ok := parseTaskCommand(gbkTask); !ok || have != `C:\Lanflow 客户端\Lanflow.exe` {
		t.Fatalf("command %q %v", have, ok)
	}
}

// The task of the versions that started as administrator goes, and the
// login starts Lanflow the ordinary way.
func TestApplyWindowsAutostart(t *testing.T) {
	convertOEM(t, asIs)
	const (
		exe = `C:\Program Files\Lanflow\Lanflow.exe`
		cmd = `"` + exe + `" --service --login`
	)
	denied := errors.New("access denied")
	ours := []byte(taskXML(exe, "true"))
	other := []byte(taskXML(`D:\old\Lanflow.exe`, "true"))
	for _, c := range []struct {
		name     string
		run      fakeRun
		task     fakeTaskStore
		on       bool
		wantErr  error
		wantHas  bool // the Run entry
		wantTask bool
		wantOps  []string
	}{
		{name: "the task becomes a Run entry", task: fakeTaskStore{def: ours, has: true}, on: true,
			wantHas: true, wantOps: []string{"set", "approve"}},
		{name: "off removes both", run: fakeRun{cmd: cmd, has: true}, task: fakeTaskStore{def: ours, has: true},
			wantOps: []string{"delete", "approve"}},
		{name: "no task", on: true, wantHas: true, wantOps: []string{"set", "approve"}},
		{name: "a definition that cannot be read, on", task: fakeTaskStore{def: gbkTask, has: true}, on: true,
			wantHas: true, wantOps: []string{"set", "approve"}},
		{name: "a definition that cannot be read, off", task: fakeTaskStore{def: gbkTask, has: true},
			wantOps: []string{"approve"}},
		{name: "the task cannot be removed: it alone starts Lanflow", task: fakeTaskStore{def: ours, has: true, delErr: denied}, on: true,
			wantErr: denied, wantTask: true},
		{name: "the task cannot be removed nor read: taken to start Lanflow", task: fakeTaskStore{def: gbkTask, has: true, delErr: denied}, on: true,
			wantErr: denied, wantTask: true},
		{name: "the task cannot be removed and starts another copy", task: fakeTaskStore{def: other, has: true, delErr: denied}, on: true,
			wantErr: denied, wantHas: true, wantTask: true, wantOps: []string{"set", "approve"}},
		{name: "the task cannot be removed and is turned off", task: fakeTaskStore{def: []byte(taskXML(exe, "false")), has: true, delErr: denied}, on: true,
			wantErr: denied, wantHas: true, wantTask: true, wantOps: []string{"set", "approve"}},
		{name: "off, the task cannot be removed", run: fakeRun{cmd: cmd, has: true}, task: fakeTaskStore{def: ours, has: true, delErr: denied},
			wantErr: denied, wantTask: true, wantOps: []string{"delete", "approve"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			run, task := c.run, c.task
			_, err := applyWindowsAutostart(&run, &task, exe, cmd, c.on)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v", err)
			}
			if run.has != c.wantHas || task.has != c.wantTask || !slices.Equal(run.ops, c.wantOps) {
				t.Fatalf("run %v task %v ops %v", run.has, task.has, run.ops)
			}
		})
	}
}
