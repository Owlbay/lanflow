// Package trust installs and removes the capture root in the user's own
// trust store (docs/capture.md §6): the login Keychain on macOS
// (`security add-trusted-cert -r trustRoot -p ssl`), CurrentUser\Root on
// Windows. Both ask the user, so only what the user has just clicked calls
// Install, Remove and RemoveByHash. Whether the root is trusted is decided by
// verifying a leaf it signed against the system roots, never by an exit code
// (MDM / GPO may make a call "succeed" without effect).
package trust

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"lanflow/internal/capture/ca"
)

// ErrCanceled: the user closed the system's prompt. Nothing was changed.
var ErrCanceled = errors.New("canceled by the user")

// StillTrustedError: the system trusts the root as before; nothing was
// removed.
type StillTrustedError struct{ Err error } // nil: the system said it was done

func (e *StillTrustedError) Error() string {
	if e.Err == nil {
		return "the system still trusts the certificate"
	}
	return e.Err.Error()
}

func (e *StillTrustedError) Unwrap() error { return e.Err }

// CertificateLeftError: the system trusts the root no more, but the
// certificate is still in the store.
type CertificateLeftError struct{ Err error }

func (e *CertificateLeftError) Error() string { return e.Err.Error() }
func (e *CertificateLeftError) Unwrap() error { return e.Err }

// Trusted reports whether the system accepts leaf (signed by the root) now.
func Trusted(leaf *x509.Certificate) bool {
	return leaf != nil && ca.TrustCheck(leaf, roots()) == nil
}

// StillTrusted reports whether the root of leaf is in the system's trust,
// also after both have expired: at a time when they had not.
func StillTrusted(leaf *x509.Certificate) bool {
	if leaf == nil {
		return false
	}
	return ca.TrustCheckAt(leaf, roots(), validAt(leaf, time.Now())) == nil
}

// validAt is now, or for a leaf that is not valid now, for it has expired or
// the clock is wrong, a time when it is.
func validAt(leaf *x509.Certificate, now time.Time) time.Time {
	if now.After(leaf.NotAfter) {
		return leaf.NotAfter.Add(-time.Minute)
	}
	if now.Before(leaf.NotBefore) {
		return leaf.NotBefore.Add(time.Minute)
	}
	return now
}

// Install adds the root (DER) to the user's trust store. When the user
// closes the prompt it is ErrCanceled, when ctx takes the prompt back its
// error, and the store is as before.
func Install(ctx context.Context, der []byte) error { return install(ctx, der) }

// Remove takes the root (DER) out of the user's trust store and looks whether
// the system still trusts leaf, which it signed (nil: not known; then the
// answer of the system counts). A root that is not there is not an error. The
// others are ErrCanceled, that of ctx, *StillTrustedError and
// *CertificateLeftError.
func Remove(ctx context.Context, der []byte, leaf *x509.Certificate) error {
	return remove(ctx, der, leaf)
}

// RemoveByHash is Remove for a Lanflow root known by its SHA-1 hex digest.
func RemoveByHash(ctx context.Context, sha1Hex string) error { return removeByHash(ctx, sha1Hex) }

// Leftovers lists the SHA-1 (hex, upper case) of Lanflow roots in the
// user's store other than keep (DER; nil = all).
func Leftovers(keep []byte) []string {
	all := find()
	if keep == nil {
		return all
	}
	k := SHA1(keep)
	var out []string
	for _, h := range all {
		if !strings.EqualFold(h, k) {
			out = append(out, h)
		}
	}
	return out
}

// SHA1 is the certificate hash the stores index by.
func SHA1(der []byte) string {
	s := sha1.Sum(der)
	return strings.ToUpper(hex.EncodeToString(s[:]))
}
