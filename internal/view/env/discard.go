package env

import "lanflow/internal/i18n"

// DiscardAlert is the question before what was typed is lost, titled title
// (放弃修改？ when ""): 继续编辑, which has the focus, or 放弃. Env.Dialog asks it
// by itself (DialogOptions.Unsaved); a page asks it through Env.ConfirmDiscard.
func DiscardAlert(title, body string) AlertOptions {
	if title == "" {
		title = i18n.T("放弃修改？")
	}
	return AlertOptions{Title: title, Body: body, Cancel: i18n.T("继续编辑"), OK: i18n.T("放弃"), Danger: true}
}

// ConfirmDiscard asks DiscardAlert(title, body), for what is edited outside a
// dialog's own Unsaved, and runs onDiscard on the UI thread if the answer is
// 放弃.
func (e *Env) ConfirmDiscard(title, body string, onDiscard func()) {
	o := DiscardAlert(title, body)
	if e.AskDiscard == nil { // Env values without a shell (tests)
		e.Confirm(o.Title, o.Body, o.OK, o.Danger, onDiscard)
		return
	}
	e.AskDiscard(o.Title, o.Body, onDiscard)
}
