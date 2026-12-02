package config

import (
	"crypto/x509"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

const (
	EnvTokenKeys       = "AGENTD_EPC_TOKEN_KEYS" //nolint:gosec // G101: a variable name, not a credential.
	EnvAgentdURL       = "AGENTD_EPC_AGENTD_URL"
	EnvAgentdCAFile    = "AGENTD_EPC_AGENTD_CA_FILE"
	EnvSessionTokenTTL = "AGENTD_EPC_SESSION_TOKEN_TTL" //nolint:gosec // G101: a variable name, not a credential.

	DefaultSessionTokenTTL = time.Hour
)

// Tokens configures the session-token and tenant-config endpoints. Keys is nil when AGENTD_EPC_TOKEN_KEYS is
// unset; the other fields are then unset too, except TTL.
type Tokens struct {
	Keys      *tenanttoken.KeyRing
	AgentdURL *url.URL
	// AgentdCAs holds only the CA that signs agentd's certificate.
	AgentdCAs *x509.CertPool
	TTL       time.Duration
}

func tokensFromEnv(getenv func(string) string) (Tokens, error) {
	tokens := Tokens{TTL: DefaultSessionTokenTTL}
	if raw := strings.TrimSpace(getenv(EnvSessionTokenTTL)); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl < time.Minute || ttl > tenanttoken.MaxTTL {
			return Tokens{}, fmt.Errorf("%s must be a duration from 1m to %s", EnvSessionTokenTTL, tenanttoken.MaxTTL)
		}
		tokens.TTL = ttl
	}
	rawKeys := strings.TrimSpace(getenv(EnvTokenKeys))
	if rawKeys == "" {
		return tokens, nil
	}
	keys, err := tenanttoken.ParseKeyRing(rawKeys)
	if err != nil {
		return Tokens{}, fmt.Errorf("%s: %w", EnvTokenKeys, err)
	}
	tokens.Keys = keys
	agentdURL, err := url.Parse(strings.TrimSpace(getenv(EnvAgentdURL)))
	switch {
	case err != nil:
		return Tokens{}, fmt.Errorf("%s is not a URL", EnvAgentdURL)
	case agentdURL.Scheme != "https" || agentdURL.Host == "":
		return Tokens{}, fmt.Errorf("%s must be an https URL with a host when %s is set", EnvAgentdURL, EnvTokenKeys)
	case agentdURL.User != nil || agentdURL.RawQuery != "" || agentdURL.Fragment != "":
		return Tokens{}, fmt.Errorf("%s must carry no user, query or fragment", EnvAgentdURL)
	}
	tokens.AgentdURL = agentdURL
	caFile := strings.TrimSpace(getenv(EnvAgentdCAFile))
	pem, err := os.ReadFile(caFile) //nolint:gosec // G304: the path is the operator's setting.
	if err != nil {
		return Tokens{}, fmt.Errorf("%s must name a readable PEM file when %s is set", EnvAgentdCAFile, EnvTokenKeys)
	}
	tokens.AgentdCAs = x509.NewCertPool()
	if !tokens.AgentdCAs.AppendCertsFromPEM(pem) {
		return Tokens{}, fmt.Errorf("%s holds no PEM certificate", EnvAgentdCAFile)
	}
	return tokens, nil
}
