//go:build (!darwin || ios) && !windows

package trust

import (
	"context"
	"crypto/x509"
	"errors"
)

// Supported is false: only the user can have this system trust a root, with
// the exported certificate.
const Supported = false

var errUnsupported = errors.New("the user has to change the trust of this system")

func install(context.Context, []byte) error { return errUnsupported }

func remove(_ context.Context, _ []byte, leaf *x509.Certificate) error {
	if StillTrusted(leaf) {
		return &StillTrustedError{errUnsupported}
	}
	return nil
}

func removeByHash(context.Context, string) error { return nil }
func find() []string                             { return nil }
