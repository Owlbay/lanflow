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
	// 抓包 offers 重试 for this one alone.
	if got := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: app.ErrCaptureKeyLocked.Error(), Data: &rpc.ErrorData{Kind: "capture-key-locked"}}); got != app.ErrCaptureKeyLocked {
		t.Fatalf("%v (%T)", got, got)
	}
	if got := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: app.ErrHelperRequired.Error(), Data: &rpc.ErrorData{Kind: "helper-required"}}); got != app.ErrHelperRequired {
		t.Fatalf("helper-required not the sentinel itself: %v", got)
	}
}

// TestToldCrossesTheWire: an error that a notice told the user of must not be
// shown again by the window, which needs to know that; and what it comes down
// to in a sentence is read where the error's types are still known.
func TestToldCrossesTheWire(t *testing.T) {
	h := start(t, nil)
	w := h.dial(t, "ui", false)
	err := w.UseSubscription("s2") // the fake's content that does not work
	if err == nil || !app.Told(err) {
		t.Fatalf("error %v, told %v", err, app.Told(err))
	}
	if err := w.UseSubscription("nope"); err == nil || app.Told(err) {
		t.Fatalf("error %v, told %v: no notice says it", err, app.Told(err))
	}
	got := rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: "x: 1", Data: &rpc.ErrorData{Kind: "invalid-config", Told: true}})
	if !app.Told(got) || !errors.Is(got, app.ErrInvalidConfig) || got.Error() != "x: 1" {
		t.Fatalf("told and of a known kind: %v", got)
	}
	got = rpc.KnownError(&rpc.Error{Code: rpc.CodeApp, Message: "dial tcp: boom", Data: &rpc.ErrorData{Reason: "连接超时。"}})
	if app.Reason(got) != "连接超时。" || got.Error() != "dial tcp: boom" {
		t.Fatalf("reason %q of %v", app.Reason(got), got)
	}
}

// TestProtocolVersionCoversNotices: a Notice names its event and may withdraw
// an earlier one. A process that expects a Kind would show both as empty
// messages, so the two must not meet.
func TestProtocolVersionCoversNotices(t *testing.T) {
	if rpc.ProtocolVersion < 6 {
		t.Fatalf("protocol version %d (5 had Notice.Kind)", rpc.ProtocolVersion)
	}
}
