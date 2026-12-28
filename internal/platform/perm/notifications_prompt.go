//go:build darwin || android

package perm

import "time"

const (
	// notificationsPoll is how often the settings are looked at while the
	// prompt is there: the user may allow it there instead.
	notificationsPoll = time.Second
	// notificationsGiveUp is when no answer means that the user leaves the
	// prompt alone, as macOS's, a banner that goes to the notification center:
	// others wait for this one. What they answer later, the next look sees.
	notificationsGiveUp = 2 * time.Minute
)
