package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Elmanuel1/agentd-egress-proxy-controller/internal/tenanttoken"
)

const (
	EnvTokenKeys       = "AGENTD_EPC_TOKEN_KEYS" //nolint:gosec // G101: a variable name, not a credential.
	EnvAgentdURL       = "AGENTD_EPC_AGENTD_URL"
	EnvSessionTokenTTL = "AGENTD_EPC_SESSION_TOKEN_TTL" //nolint:gosec // G101: a variable name, not a credential.

	DefaultSessionTokenTTL = time.Hour
)

// Tokens configures the session-token and tenant-config endpoints. Keys is nil when AGENTD_EPC_TOKEN_KEYS is
// unset, and the endpoints are then off.
type Tokens struct {
	Keys      *tenanttoken.KeyRing
	AgentdURL *url.URL
	TTL       time.Duration
}

func tokensFromEnv(getenv func(string) string) (Tokens, error) {
	ttl, err := sessionTokenTTL(strings.TrimSpace(getenv(EnvSessionTokenTTL)))
	if err != nil {
		return Tokens{}, err
	}
	agentdURL, err := agentdURLFrom(strings.TrimSpace(getenv(EnvAgentdURL)))
	if err != nil {
		return Tokens{}, err
	}
	rawKeys := strings.TrimSpace(getenv(EnvTokenKeys))
	if rawKeys == "" {
		return Tokens{AgentdURL: agentdURL, TTL: ttl}, nil
	}
	keys, err := tenanttoken.ParseKeyRing(rawKeys)
	if err != nil {
		return Tokens{}, fmt.Errorf("%s: %w", EnvTokenKeys, err)
	}
	if agentdURL == nil {
		return Tokens{}, fmt.Errorf("%s is required when %s is set", EnvAgentdURL, EnvTokenKeys)
	}
	return Tokens{Keys: keys, AgentdURL: agentdURL, TTL: ttl}, nil
}

func sessionTokenTTL(raw string) (time.Duration, error) {
	if raw == "" {
		return DefaultSessionTokenTTL, nil
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil || ttl < time.Minute || ttl > tenanttoken.MaxTTL {
		return 0, fmt.Errorf("%s must be a duration from 1m to %s", EnvSessionTokenTTL, tenanttoken.MaxTTL)
	}
	return ttl, nil
}

func agentdURLFrom(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s is not a URL", EnvAgentdURL)
	case u.Scheme != "https" || u.Host == "":
		return nil, fmt.Errorf("%s must be an https URL with a host", EnvAgentdURL)
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return nil, errors.New(EnvAgentdURL + " must carry no user, query or fragment")
	}
	return u, nil
}
