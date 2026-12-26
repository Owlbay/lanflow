package rpc

import (
	"errors"

	"lanflow/internal/app"
	"lanflow/internal/profile"
	"lanflow/internal/syncfile"
)

// errKinds are the well-known errors a window tests with errors.Is after
// a call. Over the wire an error is only its text, so the server names
// them in ErrorData.Kind and the client turns the kind back into an error
// that is the same sentinel (KnownError). A sentinel missing here reaches
// the window as plain text: the 合并 choice of 配置同步 then showed as an
// error message instead of its dialog, and a sealed file never asked for
// the sync passphrase.
var errKinds = []struct {
	kind string
	err  error
}{
	{"tun-changing", app.ErrTUNChanging},
	{"delay-tests-cancelled", app.ErrDelayTestsCancelled},
	{"sync-choice", app.ErrConfigSyncChoice},
	{"sync-passphrase-required", app.ErrSyncPassphraseRequired},
	{"sync-wrong-passphrase", syncfile.ErrWrongPassphrase},
	{"data-needs-passphrase", app.ErrDataNeedsPassphrase},
	{"data-plan-stale", app.ErrDataPlanStale},
	{"invalid-config", app.ErrInvalidConfig},
	{"backup-passphrase-required", syncfile.ErrBackupPassphraseRequired},
	{"backup-wrong-passphrase", syncfile.ErrBackupWrongPassphrase},
	{"capture-key-locked", app.ErrCaptureKeyLocked},
	{"clipboard-empty", profile.ErrClipboardEmpty},
	{"unsupported-node-format", profile.ErrUnsupportedNodeFormat},
	{"auth-needed", app.ErrAuthNeeded},     // an app.AuthError: ErrorData says of which permission
	{"auth-canceled", app.ErrAuthCanceled}, // helper.ErrCanceled too
	{"local-network", app.ErrLocalNetwork}, // an app.LocalNetworkError: ErrorData has its host
	{"new-key", app.ErrNewKey},             // an app.NewKeyError: ErrorData has its count
}

// errKind names err's well-known error ("" for none).
func errKind(err error) string {
	for _, k := range errKinds {
		if errors.Is(err, k.err) {
			return k.kind
		}
	}
	return ""
}

// KnownError turns a server error back into the well-known error its
// kind names: the sentinel itself when the text is just the sentinel's,
// else an error with the server's text (which may carry details) that
// errors.Is matches to the sentinel. Other errors are returned as they are.
// One that a notice told the user of is that here too (app.Told).
func KnownError(e *Error) error {
	if e == nil || e.Data == nil {
		return e
	}
	if e.Data.Told {
		return app.AsTold(knownKind(e))
	}
	return knownKind(e)
}

func knownKind(e *Error) error {
	for _, k := range errKinds {
		if k.kind != e.Data.Kind {
			continue
		}
		if k.err == app.ErrAuthNeeded {
			return &knownError{e: e, err: &app.AuthError{Permission: e.Data.Permission, State: e.Data.State, Op: e.Data.Op}}
		}
		if k.err == app.ErrLocalNetwork {
			return &knownError{e: e, err: &app.LocalNetworkError{Host: e.Data.Host}}
		}
		if k.err == app.ErrNewKey {
			return &knownError{e: e, err: &app.NewKeyError{Backups: e.Data.Backups}}
		}
		if e.Message == k.err.Error() {
			return k.err
		}
		return &knownError{e: e, err: k.err}
	}
	return e
}

// knownError is a server error that is also its sentinel: errors.Is
// matches the sentinel, errors.As still finds the *Error and its Code.
type knownError struct {
	e   *Error
	err error
}

func (k *knownError) Error() string   { return k.e.Message }
func (k *knownError) Unwrap() []error { return []error{k.err, k.e} }
