package fake

import (
	"maps"
	"slices"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/syncfile"
)

// The data bundle: the fake returns a fixed plan and records the calls;
// no folder or file is touched.

// DataBundleTest lets view tests shape the data bundle answers.
type DataBundleTest struct {
	Plan       *model.DataPlan     // returned by both plans when set (else a sample plan)
	PlanErr    error               // returned by DataBundlePlan when set (e.g. app.ErrDataNeedsPassphrase)
	ApplyErr   error               // returned by both applies when set (e.g. app.ErrDataPlanStale)
	Passphrase string              // the right passphrase of ImportLanflowPackPlan ("" = any)
	Calls      []string            // "plan", "apply", "export", "import-plan", "import-apply"
	Choices    []map[string]string // the choices both applies received
	Exports    []string            // paths passed to ExportLanflowPack
	Include    []bool              // the includeContent each DataBundlePlan received
}

// DataBundle is the fake's DataBundleTest (guarded by the fake's lock:
// set it before use).
func (f *Fake) DataBundle() *DataBundleTest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dataTestLocked()
}

// DataBundleCalls returns a copy of the recorded calls, read under the
// fake's lock: safe while an apply runs on another goroutine.
func (f *Fake) DataBundleCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.dataTestLocked().Calls)
}

// DataBundleChoices returns a copy of the choices the applies received,
// read under the fake's lock.
func (f *Fake) DataBundleChoices() []map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]map[string]string, 0, len(f.dataTestLocked().Choices))
	for _, c := range f.dataTestLocked().Choices {
		out = append(out, maps.Clone(c))
	}
	return out
}

// DataBundleIncludes returns a copy of the includeContent values the
// plans received, read under the fake's lock.
func (f *Fake) DataBundleIncludes() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.dataTestLocked().Include)
}

func (f *Fake) dataTestLocked() *DataBundleTest {
	if f.dataTest == nil {
		f.dataTest = &DataBundleTest{}
	}
	return f.dataTest
}

// samplePlan is a plan with one item of each group.
func samplePlan(target string) model.DataPlan {
	all := []string{"keepLocal", "useRemote", "keepBoth", "skip"}
	return model.DataPlan{ID: "fake-plan", Target: target, Items: []model.DataPlanItem{
		{Key: "local/a1b2c3d4", Kind: "local", ID: "a1b2c3d4", Name: "本地订阅", State: "conflict", Default: "skip", Allowed: all},
		{Key: "aggregate/b2c3d4e5", Kind: "aggregate", ID: "b2c3d4e5", Name: "聚合订阅", State: "remoteOnly", Default: "useRemote", Allowed: []string{"useRemote", "skip"}},
		{Key: "template/c3d4e5f6", Kind: "template", ID: "c3d4e5f6", Name: "我的模板", State: "localOnly", Default: "keepLocal", Allowed: []string{"keepLocal", "skip"}},
		{Key: "local/d4e5f6a7", Kind: "local", ID: "d4e5f6a7", Name: "已一致的订阅", State: "same", Default: "skip", Allowed: []string{"skip"}},
	}}
}

func (f *Fake) plan(target string) model.DataPlan {
	if t := f.dataTestLocked(); t.Plan != nil {
		return *t.Plan
	}
	return samplePlan(target)
}

func (f *Fake) DataBundlePlan(includeContent bool) (model.DataPlan, error) {
	var plan model.DataPlan
	err := f.do(func() error {
		t := f.dataTestLocked()
		t.Calls = append(t.Calls, "plan")
		t.Include = append(t.Include, includeContent)
		if t.PlanErr != nil {
			return t.PlanErr
		}
		target := model.DataTargetFolder
		if f.set.Sync.Mode == model.SyncICloud {
			target = model.DataTargetICloud
		}
		plan = f.plan(target)
		return nil
	})
	return plan, err
}

func (f *Fake) apply(call string, choices map[string]string) (model.DataApplyResult, error) {
	var res model.DataApplyResult
	err := f.do(func() error {
		t := f.dataTestLocked()
		t.Calls = append(t.Calls, call)
		t.Choices = append(t.Choices, maps.Clone(choices))
		if t.ApplyErr != nil {
			return t.ApplyErr
		}
		res = model.DataApplyResult{Applied: len(choices), BackupDir: "/Users/demo/Library/Application Support/Lanflow/sync-backups/20261214-100000.000"}
		return nil
	}, app.TopicSubs, app.TopicSettings)
	return res, err
}

func (f *Fake) DataBundleApply(planID string, choices map[string]string) (model.DataApplyResult, error) {
	return f.apply("apply", choices)
}

func (f *Fake) ExportLanflowPack(path, passphrase string, includeSecrets bool) error {
	return f.do(func() error {
		t := f.dataTestLocked()
		t.Calls = append(t.Calls, "export")
		t.Exports = append(t.Exports, path)
		return nil
	})
}

func (f *Fake) ImportLanflowPackPlan(path, passphrase string) (model.DataPlan, error) {
	var plan model.DataPlan
	err := f.do(func() error {
		t := f.dataTestLocked()
		t.Calls = append(t.Calls, "import-plan")
		if t.Passphrase != "" {
			switch passphrase {
			case "":
				return syncfile.ErrBackupPassphraseRequired
			case t.Passphrase:
			default:
				return syncfile.ErrBackupWrongPassphrase
			}
		}
		plan = f.plan(model.DataTargetPack)
		return nil
	})
	return plan, err
}

func (f *Fake) ImportLanflowPackApply(planID string, choices map[string]string) (model.DataApplyResult, error) {
	return f.apply("import-apply", choices)
}
