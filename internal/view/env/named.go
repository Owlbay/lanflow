package env

import "fmt"

// ConfirmNamed is Confirm for a question with a name in its title, which
// title has at %s and Alert fits there (AlertOptions.Name).
func (e *Env) ConfirmNamed(title, name, body, okLabel string, onOK func()) {
	if e.AskNamed != nil {
		e.AskNamed(title, name, body, okLabel, onOK)
		return
	}
	e.Confirm(fmt.Sprintf(title, name), body, okLabel, false, onOK)
}
