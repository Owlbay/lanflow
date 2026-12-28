package profile

import (
	"bytes"
	"testing"

	"gopkg.in/yaml.v3"
)

// However doc is written, it says what from does of the keys, and is otherwise
// as it was; where that cannot be, there is no config.
func TestWithKeys(t *testing.T) {
	fields := map[string]string{"allow-lan": "", "port": "", "sniffer": "enable"}
	const from = "allow-lan: false\nsniffer:\n  enable: false\n  other: 1\n"
	for name, tc := range map[string]struct{ doc, want string }{
		"plain":       {"allow-lan: true\nport: 1\nsniffer:\n  enable: true\n  sniff: {}\na: 1\n", "{allow-lan: false, sniffer: {enable: false, sniff: {}}, a: 1}"},
		"quoted":      {"\"allow-lan\": true\n'port': 1\nsniffer: {\"enable\": true}\n", "{allow-lan: false, sniffer: {enable: false}}"},
		"JSON":        {`{"allow-lan": true, "sniffer": {"enable": true}, "a": ["allow-lan: true"]}`, `{allow-lan: false, sniffer: {enable: false}, a: ["allow-lan: true"]}`},
		"not said":    {"sniffer: {}\n", "{allow-lan: false, sniffer: {enable: false}}"},
		"merged":      {"<<: {port: 1}\nsniffer: {}\n", ""}, // port cannot be taken out
		"no switch":   {"sniffer: 1\n", ""},
		"anchor":      {"allow-lan: &a true\nipv6: *a\nsniffer: {}\n", ""},
		"twice":       {"allow-lan: true\nallow-lan: false\nsniffer: {}\n", ""},
		"not a table": {"- 1\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := WithKeys([]byte(tc.doc), []byte(from), fields)
			if tc.want == "" {
				if err == nil {
					t.Errorf("no error, but\n%s", out)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := yaml.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			_ = yaml.Unmarshal([]byte(tc.want), &want)
			a, _ := yaml.Marshal(got)
			b, _ := yaml.Marshal(want)
			if !bytes.Equal(a, b) {
				t.Errorf("got\n%s\nwant\n%s", a, b)
			}
			if again, err := WithKeys(out, []byte(from), fields); err != nil || !bytes.Equal(again, out) {
				t.Errorf("again: %v\n%s", err, again)
			}
		})
	}
}
