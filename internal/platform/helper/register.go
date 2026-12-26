package helper

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
)

// registerFailed is set while the installed helper is one that could not
// register a core although it should have: Register gives up on it, and the
// next Install replaces it.
var registerFailed atomic.Bool

// commandFailed is of a command that ran as root and failed, unlike one that
// never ran: a wrong password, say.
type commandFailed struct{ error }

func (e commandFailed) Unwrap() error { return e.error }

// register has the installed helper accept o.CoreBin too, beside the core it
// runs. Nothing restarts. The administrator prompt runs the installed helper,
// which only root/SYSTEM can write, so what registers the core is the version
// that will run it.
func register(ctx context.Context, o InstallOptions) error {
	resp, err := identify(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCannotRegister, err)
	}
	if len(resp.Cores) == 0 || !sameWorkDir(resp.DataDir, o.DataDir) {
		return ErrCannotRegister
	}
	if copied, _ := copyOf(resp, o.CoreBin); copied != "" {
		return nil
	}
	if registerFailed.Load() {
		return ErrCannotRegister // it would fail again, after another password
	}
	args, err := coreArgs("register", o)
	if err != nil {
		return err
	}
	if resp.RunningCore != "" {
		args = append(args, "--keep", resp.RunningCore)
	}
	err = runInstalledHelper(ctx, args)
	if err == nil {
		err = checkCore(context.WithoutCancel(ctx), newClient(), o.CoreBin) // it is done, whatever has become of who asked
		if errors.Is(err, ErrNotRunning) {
			err = nil // that is no word on the core
		}
	}
	var failed commandFailed
	registerFailed.Store(errors.As(err, &failed) || errors.Is(err, ErrCoreMismatch))
	return err
}

// installOrRegister makes the helper run o.CoreBin with as little as that
// takes: nothing, one more core, or an installation.
func installOrRegister(ctx context.Context, o InstallOptions) error {
	if !registerFailed.Load() {
		if err := register(ctx, o); !errors.Is(err, ErrCannotRegister) {
			return err
		}
	}
	err := install(ctx, o)
	if err == nil || errors.Is(err, ErrDowngrade) { // no way to replace a newer one: it is asked again
		registerFailed.Store(false)
	}
	return err
}

// coreArgs is the command line of an install or register of o.CoreBin. The
// installer does not follow a link in the last component of --core, so a
// linked core (Homebrew's bin/mihomo) is named by its target; that path is
// also the one the helper records. The digest is taken now, before the
// administrator prompt.
func coreArgs(verb string, o InstallOptions) ([]string, error) {
	core := o.CoreBin
	if real, err := filepath.EvalSymlinks(core); err == nil {
		core = real
	}
	sum, err := coreDigest(core, o.CoreSHA256)
	if err != nil {
		return nil, err
	}
	uid, err := userID()
	if err != nil {
		return nil, err
	}
	return []string{verb, "--core", core, "--core-sha256", sum, "--data-dir", o.DataDir, "--uid", uid}, nil
}
