package view

import (
	"context"
	"log"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
)

// keepAppearance has the iOS app's native code keep the appearance setting,
// which it gives the window before Go draws and whenever iOS connects the
// window again (LanflowAppearance.swift). It returns at once.
func keepAppearance(appearance string) {
	if runtime.GOOS == "ios" {
		iosAppearance.keep(appearance)
	}
}

var iosAppearance = appearanceKeeper{write: func(appearance string) error {
	// Before App.Run, MyGo takes every goroutine for the main one, on which
	// a plugin call then panics.
	ready := make(chan struct{})
	mygo.App.WhenReady(func() { close(ready) })
	<-ready
	return mygo.Native("lanflowtunnel").Call(context.Background(), "appearance", map[string]string{"value": appearance}, nil)
}}

// appearanceKeeper writes the values it is given one at a time, on a
// goroutine of its own: write waits for the main thread, which may be the
// caller's. Of the values that come while it writes, only the last is
// written, after it.
type appearanceKeeper struct {
	write func(string) error

	mu      sync.Mutex
	last    string
	writing bool
}

func (k *appearanceKeeper) keep(appearance string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.last = appearance
	if k.writing {
		return
	}
	k.writing = true
	go k.run()
}

func (k *appearanceKeeper) run() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for {
		appearance := k.last
		k.mu.Unlock()
		err := k.write(appearance)
		k.mu.Lock()
		if err != nil {
			log.Printf("lanflow: keep the appearance: %v", err)
		}
		if k.last == appearance {
			k.writing = false
			return
		}
	}
}
