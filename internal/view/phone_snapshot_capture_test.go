package view

import (
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// phoneCaptureSnapshots are 抓包's frames (phoneSnapshots).
var phoneCaptureSnapshots = []snapshot{
	{name: "capture", page: env.Capture},
	{name: "capture-intro", page: env.Capture, prep: captureIntro},
	{name: "capture-cert-none", page: env.Capture, prep: certAt(model.CANone)},
	{name: "capture-cert-retired", page: env.Capture, prep: certAt(model.CARetired)},
	{name: "capture-cert-off", page: env.Capture, prep: certWhileOff},
	{name: "dialog-capture-cert-delete", page: env.Capture, prep: deleteCert},
}
