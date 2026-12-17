package app

import (
	"path/filepath"
	"strings"
	"testing"

	"lanflow/internal/model"
)

// packWithOverride exports a pack whose local file subscription carries
// an override of type typ with text, and plans its import on another
// device.
func packWithOverride(t *testing.T, typ, text string) (*harness, model.DataPlan) {
	t.Helper()
	a, sa := packDevice(t, false)
	dataFixture(t, sa)
	if err := sa.SetOverride(dataLocalID, typ, text); err != nil {
		t.Fatal(err)
	}
	a.s.refreshStore(TopicSubs)
	path := filepath.Join(t.TempDir(), "o.lanflow")
	if err := a.s.ExportLanflowPack(path, "", false); err != nil {
		t.Fatal(err)
	}
	b, _ := packDevice(t, false)
	p, err := b.s.ImportLanflowPackPlan(path, "")
	if err != nil {
		t.Fatal(err)
	}
	return b, p
}

func localProblems(p model.DataPlan) string {
	for _, it := range p.Items {
		if it.Key == "local/"+dataLocalID {
			return strings.Join(it.Problems, "\n")
		}
	}
	return ""
}

// TestBundleOverrideNotedAndChecked: an override a local file
// subscription brings in a .lanflow pack is named in the plan (a script
// as a script), and checked like SaveOverride after the import: a valid
// one stays on, an invalid one is kept but turned off and reported.
func TestBundleOverrideNotedAndChecked(t *testing.T) {
	t.Parallel()
	const good = "function main(config) { return config }\n"
	b, p := packWithOverride(t, model.OverrideJS, good)
	if note := localProblems(p); !strings.Contains(note, "JavaScript") {
		t.Fatalf("the plan does not say the item brings a script: %q", note)
	}
	res, err := b.s.ImportLanflowPackApply(p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("a valid script was reported: %v", res.Errors)
	}
	if o, ok := b.s.d.store.GetOverride(dataLocalID); !ok || !o.Enabled || o.Type != model.OverrideJS {
		t.Fatalf("the valid script override: %+v, %v", o, ok)
	}

	const bad = "this is not a script with a main function (\n"
	b, p = packWithOverride(t, model.OverrideJS, bad)
	res, err = b.s.ImportLanflowPackApply(p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "本地订阅甲") {
		t.Fatalf("errors for an invalid script: %v", res.Errors)
	}
	o, ok := b.s.d.store.GetOverride(dataLocalID)
	if !ok || o.Enabled || o.Text != bad {
		t.Fatalf("the invalid override should be kept and off: %+v, %v", o, ok)
	}
	if _, ok := b.s.d.store.Get(dataLocalID); !ok {
		t.Fatal("the subscription itself was not imported")
	}

	b, p = packWithOverride(t, "", "dns: [not: a mapping\n")
	if note := localProblems(p); !strings.Contains(note, "YAML") {
		t.Fatalf("the plan does not name a YAML override: %q", note)
	}
	if res, err = b.s.ImportLanflowPackApply(p.ID, nil); err != nil || len(res.Errors) != 1 {
		t.Fatalf("an invalid YAML override: %v, %v", res.Errors, err)
	}
}
