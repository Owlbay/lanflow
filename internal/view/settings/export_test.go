package settings

import (
	"os"
	"testing"

	"lanflow/internal/app/fake"
	"lanflow/internal/view/env/envtest"
)

// packs writes the pack the fake only takes note of.
type packs struct{ *fake.Fake }

func (packs) ExportLanflowPack(path, pass string, _ bool) error {
	return os.WriteFile(path, []byte("pack sealed with "+pass), 0o600)
}

func TestExportsSaved(t *testing.T) {
	f := fake.NewInstant()
	e, _ := testEnv(f)
	e.API = packs{f}
	p := New(e)
	set := f.Settings()
	set.ATrust.CorpDomains = []string{"corp.example"}
	if err := f.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]envtest.ExportCheck{
		"settings":         {Name: "lanflow.yaml", Has: []string{"lanflow", "corp.example"}, Run: func() { p.exportSettings(false) }},
		"aTrust":           {Name: "lanflow-atrust.yaml", Has: []string{"corp.example"}, Run: p.exportATrust},
		"aTrust reference": {Name: "atrust-reference.yaml", Has: []string{f.ATrustReference()}, Run: p.exportATrustReference},
		"data pack": {Name: "lanflow-*.lanflow", Has: []string{"pack sealed with secret-pass"}, Run: func() { p.saveLanflowPack("secret-pass", true) },
			Note: func(path string) string { return "已导出到 " + path }},
		"data pack, phone": {Name: "lanflow.lanflow", Has: []string{"pack sealed with secret-pass"}, Run: func() { p.dbpExport("secret-pass", true) }},
	} {
		t.Run(name, func(t *testing.T) { envtest.CheckExport(t, e, x) })
	}
	if p.sync.data.busy {
		t.Error("the data pack's export is still busy")
	}
}
