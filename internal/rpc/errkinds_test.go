package rpc_test

import (
	"errors"
	"fmt"
	"testing"

	"lanflow/internal/app"
	"lanflow/internal/model"
	"lanflow/internal/rpc"
)

// TestKnownErrorsCrossTheWire: the window runs in its own process, so a
// sentinel the settings page tests with errors.Is must survive the call.
// Without it the 合并 choice of 配置同步 showed as an error message and a
// new computer was never asked for the sync passphrase.
func TestKnownErrorsCrossTheWire(t *testing.T) {
	h := start(t, nil)
	h.fake.Sync().NeedChoice = true
	h.fake.Sync().ImportLocked = true
	w := h.dial(t, "ui", false)

	err := w.SetConfigSync(model.SyncICloud, "", "")
	if !errors.Is(err, app.ErrConfigSyncChoice) {
		t.Fatalf("SetConfigSync: %v (%T), want ErrConfigSyncChoice", err, err)
	}
	if _, err := w.ImportConfigFile("", ""); !errors.Is(err, app.ErrSyncPassphraseRequired) {
		t.Fatalf("ImportConfigFile: %v (%T), want ErrSyncPassphraseRequired", err, err)
	}
}

// TestKnownErrorKeepsDetails: a wrapped sentinel keeps the server's text
// and its code, and still matches the sentinel.
func TestKnownErrorKeepsDetails(t *testing.T) {
	msg := fmt.Errorf("%w：第 3 行", app.ErrInvalidConfig).Error()
	err := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: msg, Data: &rpc.ErrorData{Kind: "invalid-config"}})
	if !errors.Is(err, app.ErrInvalidConfig) || err.Error() != msg {
		t.Fatalf("err = %v", err)
	}
	var e *rpc.Error
	if !errors.As(err, &e) || e.Code != rpc.CodeApp {
		t.Fatalf("code lost: %v", err)
	}
	if got := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: "x", Data: &rpc.ErrorData{Kind: "helper-required"}}); !errors.Is(got, app.ErrHelperRequired) {
		t.Fatalf("helper-required: %v", got)
	}
	if got := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: app.ErrHelperRequired.Error(), Data: &rpc.ErrorData{Kind: "helper-required"}}); got != app.ErrHelperRequired {
		t.Fatalf("helper-required not the sentinel itself: %v", got)
	}
}
