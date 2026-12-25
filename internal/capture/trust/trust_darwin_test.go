//go:build !ios

package trust

import (
	"context"
	"crypto/x509"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"lanflow/internal/capture/ca"
)

// security stands in for the tool and the store behind it: the real one is
// never asked. trusted and listed are how the root under test stands.
type fakeSecurity struct {
	trusted, listed   bool
	untrust, add, del error
	silent            bool // says yes and changes nothing
	addsFirst         bool // the certificate is in the keychain though the prompt was closed
	calls             []string
}

func (f *fakeSecurity) replace(t *testing.T, der []byte) {
	t.Helper()
	oldRun, oldFind, oldCheck := run, findCerts, stillTrusted
	t.Cleanup(func() { run, findCerts, stillTrusted = oldRun, oldFind, oldCheck })
	stillTrusted = func(*x509.Certificate) bool { return f.trusted }
	findCerts = func() [][]byte {
		if f.listed {
			return [][]byte{[]byte("other"), der}
		}
		return [][]byte{[]byte("other")}
	}
	run = func(ctx context.Context, name string, args ...string) error {
		if name != "/usr/bin/security" {
			t.Fatalf("ran %s", name)
		}
		f.calls = append(f.calls, args[0])
		switch args[0] {
		case "add-trusted-cert":
			f.listed = f.listed || f.add == nil || f.addsFirst
			f.trusted = f.trusted || f.add == nil && !f.silent
			return f.add
		case "remove-trusted-cert":
			f.trusted = f.trusted && (f.untrust != nil || f.silent)
			return f.untrust
		case "delete-certificate":
			if ctx.Err() != nil {
				t.Error("delete-certificate would not run")
			}
			if !slices.Contains(args, SHA1(der)) {
				t.Errorf("delete-certificate without the hash: %v", args)
			}
			f.listed = f.listed && f.del != nil
			return f.del
		}
		t.Fatalf("unexpected security %s", args[0])
		return nil
	}
}

var (
	errDenied     = errors.New("security remove-trusted-cert: exit status 1: SecTrustSettingsRemoveTrustSettings: The authorization was denied.")
	errClosed     = errors.New("security remove-trusted-cert: exit status 1: SecTrustSettingsRemoveTrustSettings: The authorization was canceled by the user.")
	errGone       = errors.New("security: exit status 1: The specified item could not be found in the keychain.")
	errNoSettings = errors.New("security remove-trusted-cert: exit status 1: SecTrustSettingsRemoveTrustSettings: No Trust Settings were found.")
	errLocked     = errors.New("security delete-certificate: exit status 1: keychain is locked")
)

// The trust goes first, and what the system trusts afterwards decides: only
// when both halves went through is the root removed.
func TestRemoveBothHalves(t *testing.T) {
	leaf := new(x509.Certificate)
	const both, first = "remove-trusted-cert,delete-certificate", "remove-trusted-cert"
	for name, x := range map[string]struct {
		f        fakeSecurity
		leaf     *x509.Certificate
		still    bool // *StillTrustedError
		left     bool // *CertificateLeftError
		canceled bool
		calls    string
	}{
		"both":                     {f: fakeSecurity{trusted: true, listed: true}, leaf: leaf, calls: both},
		"certificate stays":        {f: fakeSecurity{trusted: true, listed: true, del: errLocked}, leaf: leaf, left: true, calls: both},
		"trust refused":            {f: fakeSecurity{trusted: true, listed: true, untrust: errDenied}, leaf: leaf, still: true, calls: first},
		"closed":                   {f: fakeSecurity{trusted: true, listed: true, untrust: errClosed}, leaf: leaf, canceled: true, calls: first},
		"nothing happened":         {f: fakeSecurity{trusted: true, listed: true, silent: true}, leaf: leaf, still: true, calls: first},
		"not trusted":              {f: fakeSecurity{listed: true}, leaf: leaf, calls: "delete-certificate"},
		"never installed":          {f: fakeSecurity{del: errGone}, leaf: leaf, calls: "delete-certificate"},
		"no leaf":                  {f: fakeSecurity{trusted: true, listed: true}, calls: both},
		"no leaf, refused":         {f: fakeSecurity{trusted: true, listed: true, untrust: errDenied}, still: true, calls: first},
		"no leaf, closed":          {f: fakeSecurity{trusted: true, listed: true, untrust: errClosed}, canceled: true, calls: first},
		"no leaf, was not trusted": {f: fakeSecurity{listed: true, untrust: errGone}, calls: both},
		"no leaf, no settings":     {f: fakeSecurity{listed: true, untrust: errNoSettings}, calls: both},
	} {
		t.Run(name, func(t *testing.T) {
			der := []byte("not a real certificate")
			x.f.replace(t, der)
			was := x.f.listed
			err := Remove(context.Background(), der, x.leaf)
			var still *StillTrustedError
			var left *CertificateLeftError
			if errors.As(err, &still) != x.still || errors.As(err, &left) != x.left || (err == ErrCanceled) != x.canceled ||
				(err == nil) != (!x.still && !x.left && !x.canceled) {
				t.Fatalf("err = %v", err)
			}
			if got := strings.Join(x.f.calls, ","); got != x.calls {
				t.Fatalf("ran %s, want %s", got, x.calls)
			}
			if (x.still || x.canceled) && x.f.listed != was {
				t.Error("the certificate of a root that is trusted was deleted")
			}
		})
	}
}

// The prompt was taken back: that is no answer of the user's. What had gone
// through by then is finished.
func TestRemoveTakenBack(t *testing.T) {
	der, leaf := []byte("not a real certificate"), new(x509.Certificate)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := fakeSecurity{trusted: true, listed: true, untrust: errors.New("signal: killed")}
	f.replace(t, der)
	if err := Remove(ctx, der, leaf); err != context.Canceled || !f.listed {
		t.Fatalf("err = %v", err)
	}
	f.untrust = nil
	if err := Remove(ctx, der, leaf); err != nil || f.listed || f.trusted {
		t.Fatalf("err = %v, %+v", err, f)
	}
}

// Closing the prompt leaves the keychain as it was: the tool puts the
// certificate there before it asks.
func TestInstallCanceled(t *testing.T) {
	for _, had := range []bool{false, true} {
		f := fakeSecurity{listed: had, add: errClosed, addsFirst: true}
		der := []byte("not a real certificate")
		f.replace(t, der)
		if err := Install(context.Background(), der); err != ErrCanceled || f.listed != had || f.trusted {
			t.Fatalf("err = %v, there before %v, after %v", err, had, f.listed)
		}
	}
	f := fakeSecurity{}
	der := []byte("not a real certificate")
	f.replace(t, der)
	if err := Install(context.Background(), der); err != nil || !f.listed || !f.trusted {
		t.Fatalf("err = %v, %+v", err, f)
	}
}

func TestRemoveByHash(t *testing.T) {
	der := []byte("matching-der-cert")
	f := fakeSecurity{trusted: true, listed: true}
	f.replace(t, der)
	if err := RemoveByHash(context.Background(), strings.ToLower(SHA1(der))); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, ","); got != "remove-trusted-cert,delete-certificate" {
		t.Fatalf("found by its hash: ran %s", got)
	}
	f = fakeSecurity{del: errGone}
	if err := RemoveByHash(context.Background(), SHA1(der)); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, ","); got != "delete-certificate" {
		t.Fatalf("not there: ran %s", got)
	}
}

// A root is still trusted after it has expired, for as long as the system
// has it: the leaf is tried as of when it was valid.
func TestTrustPastExpiry(t *testing.T) {
	root, _, err := ca.Generate(&ca.MemKeys{}, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	der, err := root.TrustLeaf()
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root.Cert)
	for _, days := range []int{200, -60} { // expired, and the clock set back
		now := time.Now().AddDate(0, 0, days)
		if at := validAt(leaf, now); ca.TrustCheckAt(leaf, pool, now) == nil || ca.TrustCheckAt(leaf, pool, at) != nil {
			t.Fatalf("%d days: at %v: %v", days, at, ca.TrustCheckAt(leaf, pool, at))
		}
		if ca.TrustCheckAt(leaf, x509.NewCertPool(), validAt(leaf, now)) == nil {
			t.Fatalf("%d days: trusted without the root", days)
		}
	}
}
