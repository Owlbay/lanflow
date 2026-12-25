package trust

import (
	"crypto/x509"
	"os"
)

// roots are those the system trusts now; nil: as crypto/x509 finds them.
func roots() *x509.CertPool {
	if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		return nil // the user's own, which only a restart changes
	}
	return readRoots(bundles)
}
