package profile

import (
	"strings"
	"testing"

	"lanflow/internal/model"
)

func TestTUNExcludeProcessRules(t *testing.T) {
	t.Parallel()
	out, err := Compose(Input{
		Subscription: []byte("proxies: []\nrules:\n  - PROCESS-NAME,WeChat.exe,DIRECT\n  - MATCH,DIRECT\n"),
		Managed:      Managed{MixedPort: 7890, Mode: model.ModeRule, TUN: true},
		Advanced: model.AdvancedSettings{
			TUNExcludeProcess: []string{
				"WeChat.exe",
				`C:\Program Files\Steam\steam.exe`,
				"bad,comma.exe",
				"WeChat.exe", // duplicate
			},
		},
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	yaml := string(out.YAML)
	if strings.Count(yaml, "PROCESS-NAME,WeChat.exe,DIRECT") != 1 {
		t.Fatalf("expected deduplicated PROCESS-NAME rule, got:\n%s", yaml)
	}
	if !strings.Contains(yaml, `PROCESS-PATH,C:\Program Files\Steam\steam.exe,DIRECT`) {
		t.Fatalf("expected PROCESS-PATH rule, got:\n%s", yaml)
	}
	if strings.Contains(yaml, "bad,comma.exe") {
		t.Fatalf("comma entry must be ignored, got:\n%s", yaml)
	}
}

// Without TUN the excluded processes add no rules: the option only says
// which processes TUN does not take over.
func TestTUNExcludeProcessNeedsTUN(t *testing.T) {
	t.Parallel()
	out, err := Compose(Input{
		Subscription: []byte("proxies: []\nrules:\n  - MATCH,DIRECT\n"),
		Managed:      Managed{MixedPort: 7890, Mode: model.ModeRule},
		Advanced:     model.AdvancedSettings{TUNExcludeProcess: []string{"WeChat.exe"}},
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if strings.Contains(string(out.YAML), "WeChat.exe") {
		t.Fatalf("rule added with TUN off:\n%s", out.YAML)
	}
}
