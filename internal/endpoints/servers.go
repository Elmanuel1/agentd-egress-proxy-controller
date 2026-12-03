// Package endpoints puts the session-token and tenant-config handlers on their own TLS ports, each serving its
// one route, so a NetworkPolicy can let sandbox pods reach one port and proxy pods the other.
package endpoints

import (
	"crypto/tls"
	"net/http"
	"time"
)

const (
	SessionTokensAddr = ":8443"
	TenantConfigAddr  = ":8444"

	SessionTokensRoute = "POST /v1/session-tokens" //nolint:gosec // G101: a route, not a credential.
	TenantConfigRoute  = "POST /v1/tenant-config"
)

// Server serves handler on route only. getCertificate serves the controller's certificate, so a renewed
// certificate is picked up without a restart.
func Server(addr, route string, handler http.Handler, getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)) *http.Server {
	mux := http.NewServeMux()
	mux.Handle(route, handler)
	return &http.Server{
		Addr:    addr,
		Handler: mux,
		// Both clients are Go (the sandbox relay and iron-proxy), so TLS 1.3 only (NIST SP 800-52r2 3.1).
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: getCertificate},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}
