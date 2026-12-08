package rpc

import (
	"strings"
	"testing"

	"lanflow/internal/model"
)

func TestCaptureFlowsSinceGuardAndRedaction(t *testing.T) {
	t.Parallel()
	if !captureReads["CaptureFlowsSince"] {
		t.Fatal("CaptureFlowsSince must be in captureReads for session isolation")
	}

	g := &guard{}
	ss := &session{}
	if err := g.isolate(ss, "CaptureFlowsSince", LevelSensitive, ""); err != nil {
		t.Fatalf("first CaptureFlowsSince: %v", err)
	}
	if err := g.isolate(ss, "SelectProxy", LevelWrite, ""); err == nil {
		t.Fatal("write after CaptureFlowsSince in same session must be denied")
	}

	got, ok := RedactValue(model.CaptureFlowDelta{
		Full:  true,
		Seq:   5,
		MinID: 1,
		Epoch: 2,
		Changed: []model.CaptureFlow{{
			ID:          1,
			Path:        "/v1/items?token=supersecret&page=2",
			ProcessPath: "/Users/alice/Applications/Secret.app",
		}},
	}).(map[string]any)
	if !ok {
		t.Fatalf("expected redacted envelope map, got %T", got)
	}
	if got["source"] != "lanflow-capture" || got["note"] != captureNote {
		t.Fatalf("missing capture envelope metadata: %+v", got)
	}
	flows, _ := got["flows"].([]any)
	if len(flows) != 1 {
		t.Fatalf("expected 1 redacted flow, got %v", got["flows"])
	}
	f, _ := flows[0].(map[string]any)
	if p, _ := f["Path"].(string); strings.Contains(p, "supersecret") {
		t.Fatalf("query secret leaked in Path: %q", p)
	}
	if pp, _ := f["ProcessPath"].(string); pp != "" {
		t.Fatalf("ProcessPath must be stripped, got %q", pp)
	}
}
