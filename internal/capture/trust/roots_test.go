package trust

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lanflow/internal/capture/ca"
)

// The roots of a Linux distribution are read anew each time: what the user
// adds and takes out counts without a restart.
func TestReadRoots(t *testing.T) {
	r, pemb, err := ca.Generate(&ca.MemKeys{}, "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := ca.Generate(&ca.MemKeys{}, "other", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	missing, bundle := filepath.Join(dir, "missing"), filepath.Join(dir, "bundle")
	files := []string{missing, bundle}
	if readRoots(files) != nil {
		t.Fatal("roots of no file")
	}
	for _, trusted := range []bool{false, true, false} {
		data := other
		if trusted {
			data = append(append([]byte(nil), other...), pemb...)
		}
		if err := os.WriteFile(bundle, data, 0o600); err != nil {
			t.Fatal(err)
		}
		pool := readRoots(files)
		if pool == nil {
			t.Fatal("no roots")
		}
		if _, err := r.Cert.Verify(verifyWith(pool)); (err == nil) != trusted {
			t.Fatalf("trusted %v: %v", trusted, err)
		}
	}
}

func verifyWith(pool *x509.CertPool) x509.VerifyOptions {
	return x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
}
