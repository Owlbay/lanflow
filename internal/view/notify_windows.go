package view

import (
	"context"
	"log"

	"lanflow/internal/platform/notify"
)

// On Windows MyGo has the balloons of the tray, which cannot be looked up later
// nor taken back once they are gone. They are left for a process that runs as
// administrator, a program without its shortcut (notify.Use), and what only the
// process that shows it can answer (sysNote.Click).

// nativeShow gives n to the system and waits until that has it; done is false
// when it cannot, which leaves n to MyGo.
func nativeShow(n sysNote) (done bool, err error) {
	if n.Key == "" || n.Click != nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), showWait)
	defer cancel()
	return notify.Show(ctx, notify.Note{Key: n.Key, Title: n.Title, Body: n.Body, Silent: n.Silent})
}

// nativeRemove takes away the notification key. It is never done with that: it
// may have been a balloon, which is MyGo's.
func nativeRemove(key string) (done bool) {
	ctx, cancel := context.WithTimeout(context.Background(), showWait)
	defer cancel()
	if err := notify.Remove(ctx, key); err != nil {
		log.Printf("lanflow: remove a notification: %v", err)
	}
	return false
}

// nativeOnClick has nothing to do: a click comes as a link (Shell.OpenLink).
func nativeOnClick(func(id string)) {}
