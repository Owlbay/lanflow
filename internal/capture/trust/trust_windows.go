package trust

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"lanflow/internal/capture/ca"
)

// Untested on a real Windows machine (docs/capture.md §15).

// Supported: the system takes a root from a program, and asks the user.
const Supported = true

// canceled reports whether the user said no to the system's question.
func canceled(err error) bool {
	return errors.Is(err, windows.ERROR_CANCELLED) || errors.Is(err, windows.Errno(0x800704C7)) // as an HRESULT
}

// asked is the error of a call that asks the user. The question cannot be
// taken back, so ctx counts before it alone.
func asked(ctx context.Context, call func() error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err := call()
	if canceled(err) {
		return ErrCanceled
	}
	return err
}

func openRoot() (windows.Handle, error) {
	name, _ := windows.UTF16PtrFromString("ROOT")
	h, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0,
		windows.CERT_SYSTEM_STORE_CURRENT_USER, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if err != nil {
		return 0, fmt.Errorf("open CurrentUser\\Root: %w", err)
	}
	return h, nil
}

func install(ctx context.Context, der []byte) error {
	if len(der) == 0 {
		return errors.New("empty certificate")
	}
	st, err := openRoot()
	if err != nil {
		return err
	}
	defer windows.CertCloseStore(st, 0)
	// Windows asks the user to confirm adding a root to CurrentUser\Root.
	c, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, &der[0], uint32(len(der)))
	if err != nil {
		return err
	}
	defer windows.CertFreeCertificateContext(c)
	return asked(ctx, func() error {
		return windows.CertAddCertificateContextToStore(st, c, windows.CERT_STORE_ADD_REPLACE_EXISTING, nil)
	})
}

func each(fn func(c *windows.CertContext, der []byte) bool) error {
	st, err := openRoot()
	if err != nil {
		return err
	}
	defer windows.CertCloseStore(st, 0)
	var prev *windows.CertContext
	for {
		c, err := windows.CertEnumCertificatesInStore(st, prev)
		if err != nil || c == nil {
			return nil
		}
		der := unsafe.Slice(c.EncodedCert, c.Length)
		prev = c
		if !fn(c, append([]byte(nil), der...)) {
			windows.CertFreeCertificateContext(c)
			return nil
		}
	}
}

func remove(ctx context.Context, der []byte, leaf *x509.Certificate) error {
	if err := removeByHash(ctx, SHA1(der)); err != nil {
		return err
	}
	if leaf != nil && StillTrusted(leaf) { // by the store of the machine
		return &StillTrustedError{}
	}
	return nil
}

func removeByHash(ctx context.Context, hash string) error {
	want := strings.ToUpper(strings.TrimSpace(hash))
	if want == "" {
		return nil
	}
	var derr error
	if err := each(func(c *windows.CertContext, d []byte) bool {
		if !strings.EqualFold(SHA1(d), want) {
			return true
		}
		derr = asked(ctx, func() error {
			return windows.CertDeleteCertificateFromStore(windows.CertDuplicateCertificateContext(c)) // frees the duplicate
		})
		return false
	}); err != nil {
		return err
	}
	switch {
	case derr == nil || errors.Is(derr, windows.ERROR_NOT_FOUND):
		return nil
	case derr == ErrCanceled || ctx.Err() != nil && derr == ctx.Err():
		return derr
	}
	return &StillTrustedError{derr} // trust and certificate are one here
}

func find() []string {
	var out []string
	each(func(_ *windows.CertContext, d []byte) bool {
		if c, err := x509.ParseCertificate(d); err == nil && ca.IsOurs(c) && strings.HasPrefix(c.Subject.CommonName, "Lanflow Local CA") {
			out = append(out, SHA1(d))
		}
		return true
	})
	return out
}
