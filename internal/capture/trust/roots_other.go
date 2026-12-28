//go:build !linux

package trust

import "crypto/x509"

// roots: the system itself is asked.
func roots() *x509.CertPool { return nil }
