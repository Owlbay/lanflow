package trust

import (
	"crypto/x509"
	"os"
)

// bundles are the files a Linux distribution keeps the roots it trusts in, in
// the order of crypto/x509.
var bundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",                // Debian, Ubuntu, Arch
	"/etc/pki/tls/certs/ca-bundle.crt",                  // Fedora
	"/etc/ssl/ca-bundle.pem",                            // openSUSE
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", // RHEL
	"/etc/ssl/cert.pem",                                 // Alpine
}

// roots are those the system trusts now; nil: as crypto/x509 finds them.
func roots() *x509.CertPool {
	if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		return nil // the user's own, which only a restart changes
	}
	return readRoots(bundles)
}
