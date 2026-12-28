package trust

import (
	"crypto/x509"
	"os"
)

// readRoots are the roots of the first of files that has any, nil for none.
// crypto/x509 reads them once in the life of the process, and would not see
// what the user has added or taken out since.
func readRoots(files []string) *x509.CertPool {
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			if p := x509.NewCertPool(); p.AppendCertsFromPEM(b) {
				return p
			}
		}
	}
	return nil
}
