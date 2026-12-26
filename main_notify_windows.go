package main

import (
	"log"

	"github.com/egoist/mygo"

	"lanflow/internal/platform/notify"
)

// useNotifications makes Lanflow known to Windows, which else shows only
// balloons for it; before there is a window. Not for development builds, whose
// notifications would open the installed app.
func useNotifications() {
	if devBuild || !mygo.App.IsPackaged() {
		return
	}
	if err := notify.Use(appIdentifier, executable()); err != nil {
		log.Printf("lanflow: notifications: balloons only: %v", err)
	}
}
