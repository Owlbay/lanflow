// Package plugin calls the native code that plugins bring to the phone apps
// (mygo.Native) from any time on. Before App.Run, MyGo takes every goroutine
// on a phone for the main one, on which a plugin call then panics and ends the
// app; the service asks for permissions, the VPN and the Wi-Fi from its first
// moment. So nothing else calls mygo.Native (TestOnlyWay).
package plugin

import (
	"context"

	"github.com/egoist/mygo"
)

// application is what Ready needs of mygo.App.
type application interface {
	IsReady() bool
	WhenReady(fn func())
}

// Ready waits until the app takes plugin calls, or ctx is done. The main
// goroutine must not call it before App.Run: it would wait for itself.
func Ready(ctx context.Context) error { return ready(ctx, mygo.App) }

func ready(ctx context.Context, a application) error {
	if a.IsReady() { // WhenReady would post to the main goroutine, which may be this one
		return nil
	}
	ch := make(chan struct{})
	a.WhenReady(func() { close(ch) })
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Call is mygo.NativePlugin.Call of the plugin id, once the app is ready.
func Call(ctx context.Context, id, method string, args, reply any) error {
	if err := Ready(ctx); err != nil {
		return err
	}
	return mygo.Native(id).Call(ctx, method, args, reply)
}

// On is mygo.NativePlugin.On of the plugin id: it needs no app that is ready.
func On(id, event string, fn func(data []byte)) (off func()) { return mygo.Native(id).On(event, fn) }
