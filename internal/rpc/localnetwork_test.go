package rpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"lanflow/internal/app"
)

// A failure to reach the local network is one in the window's process too,
// with the host it was about, wrapped or not.
func TestLocalNetworkErrorOverTheWire(t *testing.T) {
	for _, sent := range []error{
		&app.LocalNetworkError{Host: "192.168.1.20"},
		fmt.Errorf("上传备份失败：%w", &app.LocalNetworkError{Host: "192.168.1.20"}),
	} {
		data, err := json.Marshal(toError(sent))
		if err != nil {
			t.Fatal(err)
		}
		var wire Error
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		got := KnownError(&wire)
		host, ok := app.LocalNetworkHost(got)
		if !ok || host != "192.168.1.20" || !errors.Is(got, app.ErrLocalNetwork) || got.Error() != sent.Error() {
			t.Fatalf("%v: got %v (host %q)", sent, got, host)
		}
	}
	if _, ok := app.LocalNetworkHost(KnownError(toError(errors.New("x")))); ok {
		t.Fatal("another error became one")
	}
}
