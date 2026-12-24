package view

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// exportAPI writes the files the fake does not.
type exportAPI struct{ *fake.Fake }

func (exportAPI) ExportHAR(path string, _ bool) error {
	return os.WriteFile(path, []byte("har"), 0o600)
}
func (exportAPI) ExportCACert(path string) error { return os.WriteFile(path, []byte("root"), 0o600) }
func (exportAPI) ExportLanflowPack(path, _ string, _ bool) error {
	return os.WriteFile(path, []byte("pack"), 0o600)
}

// TestMobileExports: every export a phone or a tablet shows, tapped as a user
// does, hands its file to the system and says its name.
func TestMobileExports(t *testing.T) { mobileLooks(t, testMobileExports) }

func testMobileExports(t *testing.T) {
	// Not there: a phone has no 导出 CSV, and a page of its own for the data
	// pack (databundle_phone.go), which a tablet does not have.
	const none = "-"
	more := func(item string) func(*testing.T, *ui.Tester) {
		return func(t *testing.T, tt *ui.Tester) {
			a, ok := tt.Access("更多")
			if !ok {
				t.Fatalf("no ⋯: %q", tt.Texts())
			}
			tapAt(tt, a.Bounds)
			if err := tt.ChooseMenuItem(item); err != nil {
				t.Fatalf("%v: %q", err, tt.Menu())
			}
		}
	}
	for _, x := range []struct {
		name, file string
		page       env.Page
		arg        string
		tap        func(*testing.T, *ui.Tester)
		confirm    string // what a phone taps next, or none
		tablet     string // what a tablet taps next
	}{
		{"settings", "lanflow.yaml", env.Settings, "general", func(t *testing.T, tt *ui.Tester) {
			scrollTo(t, tt, "导出…") // Android has more rows above it
			click(t, tt, "导出…")
		}, "导出…", "选择位置并导出…"},
		{"connections", "lanflow-connections.csv", env.Conns, "", more("导出 CSV…"), none, ""},
		{"HAR", "lanflow-capture.har", env.Capture, "", more("导出 HAR（不含正文）"), "", ""},
		{"root", "lanflow-ca.pem", env.Capture, "", more("导出根证书…"), "", ""},
		{"data pack", "lanflow-*.lanflow", env.Settings, "sync", func(t *testing.T, tt *ui.Tester) {
			for _, b := range []string{"导出 .lanflow…", "不加密（任何拿到文件的人都能读取）", "导出…"} {
				click(t, tt, b)
				settlePhone(tt)
			}
		}, none, "不加密导出"},
		{"data pack, phone's page", "lanflow.lanflow", env.Settings, "sync", func(t *testing.T, tt *ui.Tester) {
			click(t, tt, "导出数据包…")
			settlePhone(tt)
			click(t, tt, "导出…")
		}, "明文导出", none},
		{"probe", "lanflow-probe-report-*.md", env.Probe, "", more("导出完整报告…"), "导出", "导出"},
	} {
		for _, d := range []struct {
			name    string
			w, h    int
			confirm string
		}{{"phone", 390, 844, x.confirm}, {"tablet", 1180, 820, x.tablet}} {
			if d.confirm == none || x.page == env.Capture && mobile.Current() == mobile.Material { // Android has no 抓包
				continue
			}
			t.Run(x.name+" "+d.name, func(t *testing.T) {
				envtest.Temp(t)
				api := fake.NewInstant()
				if err := api.SetCapture(true); err != nil {
					t.Fatal(err)
				}
				if err := api.ProbeAll("东京 03", ""); err != nil {
					t.Fatal(err)
				}
				s := New(exportAPI{api}, Options{Mobile: true})
				t.Cleanup(s.Close)
				handed, said := make(chan string, 1), make(chan string, 1)
				s.env.Toast = func(msg string, _ bool) { said <- msg }
				s.env.SaveCopy = func(path, name string) (string, error) {
					if b, err := os.ReadFile(path); err != nil || len(b) == 0 {
						t.Errorf("handed over %q, %v", b, err)
					}
					handed <- name
					return "content://documents/1", nil
				}
				tt := newSketchTester(t, s.View, d.w, d.h)
				s.navigate(x.page, x.arg)
				settlePhone(tt)
				x.tap(t, tt)
				if d.confirm != "" {
					settlePhone(tt)
					click(t, tt, d.confirm)
				}
				for end := time.Now().Add(10 * time.Second); len(said) == 0; time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("handed over %d files, said nothing: %q", len(handed), tt.Texts())
					}
					tt.Frame()
				}
				if len(handed) == 0 {
					t.Fatalf("handed over nothing, said %q", <-said)
				}
				name := <-handed
				if ok, _ := filepath.Match(x.file, name); !ok {
					t.Errorf("handed over as %q", name)
				}
				if msg := <-said; msg != "已导出到 "+name {
					t.Errorf("said %q of %q", msg, name)
				}
			})
		}
	}
}
