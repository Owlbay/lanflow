package env_test

import (
	"strings"
	"testing"

	"lanflow/internal/view/env"
)

// TestWithoutFlags: a flag the system has no picture of goes, with the space
// it leaves, where the text names its country, and is its code elsewhere; the
// others stay.
func TestWithoutFlags(t *testing.T) {
	draws := func(flag string) bool { return flag != "🇹🇼" }
	for in, want := range map[string]string{
		"":                "",
		"香港 01":           "香港 01",
		"🇭🇰 香港 01":        "🇭🇰 香港 01",
		"🇹🇼 台湾 01":        "台湾 01",
		"🇹🇼台湾 01":         "台湾 01",
		"🇹🇼 Taiwan HiNet": "Taiwan HiNet",
		"🇹🇼 台北 02":        "台北 02",
		"台湾 01 🇹🇼":        "台湾 01",
		"专线 🇹🇼 台湾 01":     "专线 台湾 01",
		"🇹🇼":              "TW",
		"🇹🇼 01":           "TW 01", // else as 🇭🇰 01 without its flag
		"🇹🇼 香港 01":        "TW 香港 01",
		"🇹🇼 台湾 01 → 🇭🇰 香港 02": "台湾 01 → 🇭🇰 香港 02",
		"🇭🇰 香港 02 → 🇹🇼 台湾 01": "🇭🇰 香港 02 → 台湾 01",
		"🇭🇰🇹🇼🇯🇵":              "🇭🇰TW🇯🇵",
		"节点选择：🇹🇼 台湾 01（已固定）":  "节点选择：台湾 01（已固定）",
		"🇹 一个字母":              "🇹 一个字母",
	} {
		if got := env.WithoutFlags(in, draws); got != want {
			t.Errorf("%q shows as %q, want %q", in, got, want)
		}
	}
}

// TestShown: what has no flag is as it was, and what is asked again and again
// with ever new texts is not kept without end.
func TestShown(t *testing.T) {
	for range 3 {
		if got := env.Shown("🇭🇰 香港 01"); got != "🇭🇰 香港 01" {
			t.Fatalf("a flag every system has is gone: %q", got)
		}
	}
	for i := range 3 * env.ShownMost {
		env.Shown("🇭🇰" + strings.Repeat("a", i%5000))
	}
	if n := env.ShownKept(); n > env.ShownMost {
		t.Errorf("%d texts are kept", n)
	}
}
