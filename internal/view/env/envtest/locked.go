package envtest

import (
	"testing"

	"github.com/egoist/mygo"

	"lanflow/internal/app"
	"lanflow/internal/app/fake"
	"lanflow/internal/model"
	"lanflow/internal/platform/perm"
	"lanflow/internal/view/env"
)

// Locked is a service that was started without the keychain: while Held, what
// follows needs it, as the core is to be reloaded or a password stored. Ask is
// the system's answer; nil: it says yes.
type Locked struct {
	*fake.Fake
	Held bool
	Ask  func() error
}

// NewLocked is a Locked, Held.
func NewLocked() *Locked {
	a := &Locked{Fake: fake.NewInstant(), Held: true}
	a.SetPermission(perm.Keychain, perm.NotAsked, false)
	return a
}

// Refuse is the Ask of a user who says no.
func (a *Locked) Refuse() error {
	a.SetPermission(perm.Keychain, perm.Denied, true)
	return &app.AuthError{Permission: perm.Keychain, State: perm.Denied}
}

func (a *Locked) RequestPermissions(ids []app.Permission) error {
	if a.Ask != nil {
		return a.Ask()
	}
	a.Held = false
	return a.Fake.RequestPermissions(ids)
}

func (a *Locked) held() error {
	if a.Held {
		return &app.AuthError{Permission: perm.Keychain, State: perm.NotAsked}
	}
	return nil
}

func (a *Locked) UseSubscription(id string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.UseSubscription(id)
}

func (a *Locked) UpdateSubscription(id string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.UpdateSubscription(id)
}

func (a *Locked) DeleteSubscription(id string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.DeleteSubscription(id)
}

func (a *Locked) ImportSubscriptionFile(path string, use bool) (model.Subscription, error) {
	if err := a.held(); err != nil {
		return model.Subscription{}, err
	}
	return a.Fake.ImportSubscriptionFile(path, use)
}

func (a *Locked) SetCapture(on bool) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.SetCapture(on)
}

func (a *Locked) UpdateSettings(base, s model.Settings) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.UpdateSettings(base, s)
}

func (a *Locked) SaveCustomRule(r model.CustomRule) (model.CustomRule, error) {
	if err := a.held(); err != nil {
		return model.CustomRule{}, err
	}
	return a.Fake.SaveCustomRule(r)
}

func (a *Locked) SaveOverrideEntry(o model.Override) (model.Override, error) {
	if err := a.held(); err != nil {
		return model.Override{}, err
	}
	return a.Fake.SaveOverrideEntry(o)
}

func (a *Locked) DeleteCustomRule(id string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.DeleteCustomRule(id)
}

func (a *Locked) SetFeedbackToken(token string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.SetFeedbackToken(token)
}

func (a *Locked) SendFeedback(id string) (model.FeedbackSent, error) {
	if err := a.held(); err != nil {
		return model.FeedbackSent{}, err
	}
	return a.Fake.SendFeedback(id)
}

func (a *Locked) SetWebDAVPassword(pw string) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.SetWebDAVPassword(pw)
}

func (a *Locked) TestWebDAV() error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.TestWebDAV()
}

func (a *Locked) DataBundlePlan(content bool) (model.DataPlan, error) {
	if err := a.held(); err != nil {
		return model.DataPlan{}, err
	}
	return a.Fake.DataBundlePlan(content)
}

func (a *Locked) ImportLanflowPackPlan(path, pass string) (model.DataPlan, error) {
	if err := a.held(); err != nil {
		return model.DataPlan{}, err
	}
	return a.Fake.ImportLanflowPackPlan(path, pass)
}

func (a *Locked) DataBundleApply(id string, choices map[string]string) (model.DataApplyResult, error) {
	if err := a.held(); err != nil {
		return model.DataApplyResult{}, err
	}
	return a.Fake.DataBundleApply(id, choices)
}

func (a *Locked) ApplyConfigFile(path string, dryRun bool) (model.ConfigApplyResult, error) {
	if err := a.held(); err != nil {
		return model.ConfigApplyResult{}, err
	}
	return a.Fake.ApplyConfigFile(path, dryRun)
}

func (a *Locked) ImportConfigFile(path, pass string) (model.ConfigApplyResult, error) {
	if err := a.held(); err != nil {
		return model.ConfigApplyResult{}, err
	}
	return a.Fake.ImportConfigFile(path, pass)
}

func (a *Locked) ConfirmSyncFile(hash string) (model.ConfigApplyResult, error) {
	if err := a.held(); err != nil {
		return model.ConfigApplyResult{}, err
	}
	return a.Fake.ConfirmSyncFile(hash)
}

func (a *Locked) ResolveConfigConflict(name string, keepCopy bool) error {
	if err := a.held(); err != nil {
		return err
	}
	return a.Fake.ResolveConfigConflict(name, keepCopy)
}

// CheckImportAsks runs an import of a page twice on a phone, whose copy of the
// file has to outlast our question and a no: the import, or its 重试, reads it
// again. The second time the user says yes, and the copy goes. e has a as its
// API.
func CheckImportAsks(t *testing.T, e *env.Env, a *Locked, name string, run func()) {
	t.Helper()
	path := WriteFile(t, "good", Temp(t), "com.lanflow.app-Inbox", name)
	e.SetForm(env.FormPhone)
	e.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{path}, nil }
	asked := 0
	e.Confirm = func(_, _, _ string, _ bool, ok func()) {
		asked++
		if !Exists(path) {
			t.Error("the copy is gone while the user is asked")
		}
		ok()
	}
	a.Ask = a.Refuse
	run()
	if asked != 1 || !Exists(path) {
		t.Fatalf("after a no: asked %d times, the copy there %v", asked, Exists(path))
	}
	a.Ask = nil
	run()
	if asked != 2 || a.Held || Exists(path) {
		t.Errorf("after a yes: asked %d times, held %v, the copy there %v", asked, a.Held, Exists(path))
	}
}
