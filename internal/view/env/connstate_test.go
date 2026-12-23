package env

import (
	"testing"

	"lanflow/internal/i18n"
	"lanflow/internal/model"
)

func TestConnStateOf(t *testing.T) {
	st := func(core model.CoreState, proxy, tun bool) model.Status {
		return model.Status{Core: core, SystemProxy: proxy, TUN: tun}
	}
	for _, tc := range []struct {
		name           string
		st             model.Status
		desktop, phone ConnState // on a computer, and on iOS and Android
	}{
		{"stopped", st(model.CoreStopped, false, false), ConnOff, ConnOff},
		// The switches keep their settings while the core is stopped.
		{"stopped, both set", st(model.CoreStopped, true, true), ConnOff, ConnOff},
		{"starting", st(model.CoreStarting, true, false), ConnStarting, ConnStarting},
		{"running alone", st(model.CoreRunning, false, false), ConnIdle, ConnOn},
		{"running, system proxy", st(model.CoreRunning, true, false), ConnOn, ConnOn},
		{"running, TUN", st(model.CoreRunning, false, true), ConnOn, ConnOn},
		{"error", st(model.CoreError, true, true), ConnError, ConnError},
		{"missing", st(model.CoreMissing, false, false), ConnError, ConnError},
	} {
		if got := ConnStateOf(tc.st, false); got != tc.desktop {
			t.Errorf("%s: %d on a computer, want %d", tc.name, got, tc.desktop)
		}
		if got := ConnStateOf(tc.st, true); got != tc.phone {
			t.Errorf("%s: %d on a phone, want %d", tc.name, got, tc.phone)
		}
	}
}

// Each state has a color and words of its own: the color alone tells nothing.
func TestConnStateLooks(t *testing.T) {
	kinds, labels := map[string]bool{}, map[string]bool{}
	for s := ConnOff; s <= ConnError; s++ {
		kinds[s.Kind()], labels[s.Label()] = true, true
	}
	if len(kinds) != 5 || len(labels) != 5 {
		t.Errorf("kinds %v, labels %v; want 5 of each", kinds, labels)
	}
}

func TestConnReason(t *testing.T) {
	for _, tc := range []struct {
		st   model.Status
		want string
	}{
		{model.Status{Core: model.CoreError, CoreError: "\n端口 7890 被占用 \n详情"}, "端口 7890 被占用"},
		{model.Status{Core: model.CoreError}, i18n.T("内核异常")},
		{model.Status{Core: model.CoreMissing}, i18n.T("未找到内核")},
		{model.Status{Core: model.CoreRunning, CoreError: "old"}, ""},
	} {
		if got := ConnReason(tc.st); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.st, got, tc.want)
		}
	}
}

func TestCanCancelStart(t *testing.T) {
	starting := model.Status{Core: model.CoreStarting}
	for _, tc := range []struct {
		name string
		st   model.Status
		dl   model.CoreDownload
		want bool
	}{
		{"starting", starting, model.CoreDownload{}, true},
		{"switching the version", starting, model.CoreDownload{Active: true, Version: "v1.19.33"}, false},
		{"after a switch", starting, model.CoreDownload{Done: "v1.19.33"}, true},
		{"running", model.Status{Core: model.CoreRunning}, model.CoreDownload{}, false},
		{"stopped", model.Status{Core: model.CoreStopped}, model.CoreDownload{}, false},
	} {
		if got := CanCancelStart(tc.st, tc.dl); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
