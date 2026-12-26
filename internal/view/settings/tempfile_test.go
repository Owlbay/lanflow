package settings

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
	"lanflow/internal/view/env/envtest"
)

// readAPI reads the files the fake does not look at.
type readAPI struct{ *fake.Fake }

func (a readAPI) ImportSettings(path string) (string, error) {
	if err := envtest.Read(path); err != nil {
		return "", err
	}
	return a.Fake.ImportSettings(path)
}

func (a readAPI) ImportATrustConfig(path string) (model.ATrustConfig, string, error) {
	if err := envtest.Read(path); err != nil {
		return model.ATrustConfig{}, "", err
	}
	return a.Fake.ImportATrustConfig(path)
}

func (a readAPI) ImportConfigFile(path, pass string) (model.ConfigApplyResult, error) {
	if err := envtest.Read(path); err != nil {
		return model.ConfigApplyResult{}, err
	}
	return a.Fake.ImportConfigFile(path, pass)
}

func (a readAPI) ImportLanflowPackPlan(path, pass string) (model.DataPlan, error) {
	if err := envtest.Read(path); err != nil {
		return model.DataPlan{}, err
	}
	return a.Fake.ImportLanflowPackPlan(path, pass)
}

func (a readAPI) SaveOverrideEntry(o model.Override) (model.Override, error) {
	if o.Text == envtest.Bad {
		return o, envtest.ErrBad
	}
	return a.Fake.SaveOverrideEntry(o)
}

// TestImportsDropCopies: the copy of an imported file that a phone or a tablet
// gives the app goes once it is read.
func TestImportsDropCopies(t *testing.T) {
	for name, x := range map[string]struct {
		file string
		run  func(*Page)
		told string // the title of its failure
	}{
		"settings":         {file: "lanflow.yaml", run: (*Page).importSettings, told: "设置没有导入"},
		"aTrust":           {file: "atrust.yaml", run: (*Page).importATrust, told: "文件没有导入"},
		"override":         {file: "mine.yaml", run: (*Page).importOverrideFile, told: "「mine.yaml」没有生效"},
		"sync file":        {file: "lanflow.yaml", run: (*Page).pickSyncImportFile, told: "文件没有导入"},
		"data pack":        {file: "a.lanflow", run: (*Page).pickLanflowPack, told: "文件没有导入"},
		"data pack, phone": {file: "a.lanflow", run: (*Page).dbpPickImport, told: "文件没有导入"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := testEnv(fake.NewInstant())
			e.API = readAPI{e.API.(*fake.Fake)}
			var said []env.Note
			e.Notify = func(n env.Note) { said = append(said, n) }
			p := New(e)
			envtest.CheckImports(t, e, x.file, func(pick envtest.Pick) {
				said = nil
				x.run(p)
				// The fake may refuse what the good one holds, for another reason.
				if failed := len(said) == 1 && said[0].Title == x.told && said[0].Raw == envtest.ErrBad.Error(); failed != pick.Bad {
					t.Errorf("%s: said %+v", pick.Where, said)
				}
			})
		})
	}
}

// TestSealedImportsKeepCopy: a file that needs a passphrase is read again with
// it, so its copy stays until the import is through or the user leaves it.
func TestSealedImportsKeepCopy(t *testing.T) {
	const right = "secret-pass"
	type flow struct {
		file   string
		start  func(*Page)
		enter  func(p *Page, pass string)
		cancel func(*Page)
	}
	pack := flow{"a.lanflow", (*Page).pickLanflowPack,
		func(p *Page, pass string) { p.planLanflowImport(p.sync.data.pass.path, pass) },
		func(p *Page) { p.sync.data.pass.open = false }}
	phonePack := flow{"a.lanflow", (*Page).dbpPickImport,
		func(p *Page, pass string) { p.sub = nil; p.dbpImportPlan(p.dbp.pack, pass) },
		(*Page).PhonePop}
	enterSync := func(p *Page, pass string) { p.sync.pass.pass = pass; p.submitPass() }
	sync := flow{"lanflow.yaml", (*Page).pickSyncImportFile, enterSync, func(p *Page) { p.sync.pass.open = false }}
	phoneSync := sync
	phoneSync.cancel = (*Page).PhonePop
	for _, x := range []struct {
		name string
		form env.Form
		gone bool
		flow
	}{
		{"data pack, tablet", env.FormTablet, true, pack},
		{"data pack, phone", env.FormPhone, true, phonePack},
		{"data pack, computer", env.FormDesktop, false, pack},
		{"sync file, tablet", env.FormTablet, true, sync},
		{"sync file, phone", env.FormPhone, true, phoneSync},
		{"sync file, computer", env.FormDesktop, false, sync},
	} {
		t.Run(x.name, func(t *testing.T) {
			f := fake.NewInstant()
			f.DataBundle().Passphrase = right
			f.Sync().Passphrase, f.Sync().ImportLocked = right, true
			f.Sync().Status = &model.ConfigSyncStatus{Mode: model.SyncFolder, Dir: "/d", Path: "/d/lanflow.yaml"}
			e, _ := testEnv(f)
			e.API = readAPI{f}
			e.SetForm(x.form)
			p := New(e)
			p.tab = tabSync
			tt := ui.NewTester(p.View, 1000, 1600)
			if x.form == env.FormPhone {
				tt.SetSize(390, 2600)
			}
			temp := envtest.Temp(t)
			path := filepath.Join(temp, "com.lanflow.app-Inbox", x.file)
			e.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{path}, nil }
			frames := func() {
				for range 3 {
					tt.Frame()
				}
			}
			start := func() {
				t.Helper()
				envtest.WriteFile(t, "sealed", path)
				x.start(p)
				frames()
				if !envtest.Exists(path) {
					t.Fatal("gone before the passphrase is in")
				}
			}
			start()
			x.enter(p, "wrong-pass")
			frames()
			if !envtest.Exists(path) {
				t.Fatal("gone after a wrong passphrase, which can be entered again")
			}
			x.enter(p, right)
			if envtest.Exists(path) == x.gone {
				t.Errorf("imported: still there %v", !x.gone)
			}
			frames()
			p.sub, p.sync.data.plan = nil, nil
			start()
			x.cancel(p)
			frames()
			if envtest.Exists(path) == x.gone {
				t.Errorf("canceled: still there %v", !x.gone)
			}

			// Left at its passphrase, then another file is chosen.
			p.sub = nil
			start()
			left := path
			path = filepath.Join(temp, "picked", "7", x.file)
			p.sub = nil
			start()
			if x.form == env.FormPhone && envtest.Exists(left) {
				t.Error("the file of an import left behind is still there")
			}
		})
	}
}

// TestSharesPhonePackBusy: the export of the data pack on a phone keeps its
// row busy until it is over, whatever comes of it.
func TestSharesPhonePackBusy(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	e.API = packs{e.API.(*fake.Fake)}
	p := New(e)
	envtest.Temp(t)
	for _, failed := range []error{nil, errors.New("no room")} {
		p.dbp.exp.pass, p.dbp.exp.pass2 = "secret-pass", "secret-pass"
		asked := false
		e.SaveCopy = func(string, string) (string, error) {
			asked = p.dbpBusy()
			return "", failed
		}
		p.dbpExport("secret-pass", false)
		if !asked || p.dbpBusy() {
			t.Errorf("%v: busy %v while the system asks, %v after it", failed, asked, p.dbpBusy())
		}
		if p.dbp.exp.pass != "" || p.dbp.exp.pass2 != "" {
			t.Error("the passphrase is kept")
		}
	}
}

// TestPhonePackLeftAtPassphrase: a sealed pack whose passphrase page the user
// left for another page goes with the next plan, whatever comes of it.
func TestPhonePackLeftAtPassphrase(t *testing.T) {
	for name, next := range map[string]func(p *Page, other string){
		"plain":       func(p *Page, other string) { p.dbpImportPlan(other, "") },
		"unreadable":  func(p *Page, other string) { p.dbpImportPlan(other, "") },
		"sync folder": func(p *Page, _ string) { p.dbpSyncPlan() },
	} {
		t.Run(name, func(t *testing.T) {
			f := fake.NewInstant()
			f.DataBundle().Passphrase = "secret-pass"
			e, _ := testEnv(f)
			e.API = readAPI{f}
			e.SetForm(env.FormPhone)
			p := New(e)
			temp := envtest.Temp(t)
			sealed := envtest.WriteFile(t, "sealed", temp, "com.lanflow.app-Inbox", "one.lanflow")
			p.dbpImportPlan(sealed, "")
			if p.dbp.pack != sealed || !envtest.Exists(sealed) {
				t.Fatal("does not wait for the passphrase")
			}
			f.DataBundle().Passphrase = ""
			body := "plain"
			if name == "unreadable" {
				body = envtest.Bad
			}
			other := envtest.WriteFile(t, body, temp, "com.lanflow.app-Inbox", "two.lanflow")
			next(p, other)
			if envtest.Exists(sealed) {
				t.Error("the sealed pack is still there")
			}
			if name != "sync folder" && envtest.Exists(other) {
				t.Error("the pack after it is still there")
			}
		})
	}
}

// TestPhonePackWhileBusy: a pack chosen while another job runs is not read,
// and does not stay.
func TestPhonePackWhileBusy(t *testing.T) {
	e, _ := testEnv(fake.NewInstant())
	e.SetForm(env.FormPhone)
	p := New(e)
	path := envtest.WriteFile(t, "plain", envtest.Temp(t), "com.lanflow.app-Inbox", "a.lanflow")
	p.dbp.busy = true
	p.dbpImportPlan(path, "")
	if envtest.Exists(path) {
		t.Error("the copy is still there")
	}
	if p.dbp.show != "" || !p.dbp.busy {
		t.Errorf("shows %q, busy %v", p.dbp.show, p.dbp.busy)
	}
}

// TestImportsAsk: an import that needs the keychain asks, and reads the file
// then.
func TestImportsAsk(t *testing.T) {
	for name, x := range map[string]struct {
		file string
		run  func(*Page)
	}{
		"override":         {"mine.yaml", (*Page).importOverrideFile},
		"data pack":        {"a.lanflow", (*Page).pickLanflowPack},
		"data pack, phone": {"a.lanflow", (*Page).dbpPickImport},
	} {
		t.Run(name, func(t *testing.T) {
			a := envtest.NewLocked()
			e, _ := testEnv(a.Fake)
			e.API = a
			p := New(e)
			envtest.CheckImportAsks(t, e, a, x.file, func() { x.run(p) })
			switch {
			case name == "data pack" && (p.sync.data.plan == nil || p.sync.data.busy),
				name == "data pack, phone" && (p.dbp.show != "plan" || p.dbp.busy):
				t.Errorf("no plan: %+v, %+v", p.sync.data, &p.dbp.show)
			}
		})
	}
}
