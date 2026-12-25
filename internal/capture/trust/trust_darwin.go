//go:build !ios

package trust

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"lanflow/internal/capture/ca"
)

func loginKeychain() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db")
}

func withPEM(der []byte, fn func(path string) error) error {
	f, err := os.CreateTemp("", "lanflow-ca-*.pem")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	f.Write(ca.EncodePEM(der))
	f.Close()
	return fn(f.Name())
}

// run runs a command; tests replace it (never the real trust store). Ending
// ctx ends it, and the prompt it shows with it.
var run = func(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// stillTrusted is StillTrusted; tests replace it.
var stillTrusted = StillTrusted

const security = "/usr/bin/security"

// Supported: the system takes a root from a program, and asks the user.
const Supported = true

// canceled reports whether err is that of a prompt the user closed. The tool
// says so in the user's language, and exits as for any other error.
func canceled(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, w := range []string{"canceled", "cancelled", "取消", "取り消", "キャンセル", "취소"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// notThere reports whether err says that there was nothing to remove.
func notThere(err error) bool {
	if err == nil {
		return false
	}
	return slices.ContainsFunc([]string{"could not be found", "Unable to delete", "No Trust Settings were found"},
		func(s string) bool { return strings.Contains(err.Error(), s) })
}

func install(ctx context.Context, der []byte) error {
	had := listed(der)
	err := withPEM(der, func(p string) error {
		// user domain: macOS shows its own authorization dialog
		return run(ctx, security, "add-trusted-cert", "-r", "trustRoot", "-p", "ssl", "-k", loginKeychain(), p)
	})
	if err == nil {
		return nil
	}
	if !had {
		// The certificate is in the keychain before the user is asked to
		// trust it.
		_ = deleteCert(ctx, SHA1(der))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if canceled(err) {
		return ErrCanceled
	}
	return err
}

// deleteCert goes through also when ctx has ended: it asks nobody, and the
// first half is done.
func deleteCert(ctx context.Context, hash string) error {
	err := run(context.WithoutCancel(ctx), security, "delete-certificate", "-Z", hash, loginKeychain())
	if notThere(err) {
		return nil
	}
	return err
}

// remove takes the trust away first, and deletes the certificate only once
// that has worked: the other way round the trust could stay behind with
// nothing left to find it by.
func remove(ctx context.Context, der []byte, leaf *x509.Certificate) error {
	if leaf == nil || stillTrusted(leaf) {
		err := withPEM(der, func(p string) error { return run(ctx, security, "remove-trusted-cert", p) })
		gone := err == nil || notThere(err)
		if leaf != nil {
			gone = !stillTrusted(leaf)
		}
		switch {
		case gone:
		case ctx.Err() != nil:
			return ctx.Err()
		case canceled(err):
			return ErrCanceled
		default:
			return &StillTrustedError{err}
		}
	}
	if err := deleteCert(ctx, SHA1(der)); err != nil {
		return &CertificateLeftError{err}
	}
	return nil
}

func listed(der []byte) bool {
	return slices.ContainsFunc(findCerts(), func(d []byte) bool { return bytes.Equal(d, der) })
}

// findCerts returns DER bytes for Lanflow roots in the login keychain; tests
// replace it.
var findCerts = func() [][]byte {
	out, err := exec.Command(security, "find-certificate", "-a", "-c", "Lanflow Local CA", "-p", loginKeychain()).Output()
	if err != nil {
		return nil
	}
	var ders [][]byte
	for len(out) > 0 {
		var blk *pem.Block
		blk, out = pem.Decode(out)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" && len(blk.Bytes) > 0 {
			ders = append(ders, blk.Bytes)
		}
	}
	return ders
}

func removeByHash(ctx context.Context, hash string) error {
	want := strings.ToUpper(strings.TrimSpace(hash))
	if want == "" {
		return nil
	}
	for _, der := range findCerts() {
		if strings.EqualFold(SHA1(der), want) {
			return remove(ctx, der, nil)
		}
	}
	return deleteCert(ctx, want)
}

func find() []string {
	out, err := exec.Command(security, "find-certificate", "-a", "-c", "Lanflow Local CA", "-Z", loginKeychain()).Output()
	if err != nil {
		return nil
	}
	var hs []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if h, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "SHA-1 hash: "); ok {
			hs = append(hs, strings.ToUpper(h))
		}
	}
	return hs
}
