package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const seed = "0101010101010101010101010101010101010101010101010101010101010101"

func withRegion(values map[string]string) func(string) string {
	values[EnvAWSRegion] = "ca-central-1"
	return env(values)
}

func TestTokensFromEnv(t *testing.T) {
	cfg, err := FromEnv(withRegion(map[string]string{
		EnvTokenKeys:       "k2:" + seed + ",k1:" + seed,
		EnvAgentdURL:       "https://agentd.agentd.svc:8443",
		EnvSessionTokenTTL: "30m",
	}))
	if err != nil {
		t.Fatalf("FromEnv() error = %v", err)
	}
	if !slices.Equal(cfg.Tokens.Keys.IDs(), []string{"k2", "k1"}) || cfg.Tokens.TTL != 30*time.Minute ||
		cfg.Tokens.AgentdURL.String() != "https://agentd.agentd.svc:8443" {
		t.Errorf("Tokens = %+v", cfg.Tokens)
	}
}

func TestTokensFromEnvRefusals(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		variable string
	}{
		{name: "malformed key entry", variable: EnvTokenKeys,
			env: map[string]string{EnvTokenKeys: "k1" + seed, EnvAgentdURL: "https://agentd"}},
		{name: "short seed", variable: EnvTokenKeys,
			env: map[string]string{EnvTokenKeys: "k1:" + seed[:40], EnvAgentdURL: "https://agentd"}},
		{name: "keys without an agentd URL", variable: EnvAgentdURL,
			env: map[string]string{EnvTokenKeys: "k1:" + seed}},
		{name: "plain http agentd URL", variable: EnvAgentdURL,
			env: map[string]string{EnvTokenKeys: "k1:" + seed, EnvAgentdURL: "http://agentd.agentd.svc"}},
		{name: "plain http agentd URL without keys", variable: EnvAgentdURL,
			env: map[string]string{EnvAgentdURL: "http://agentd.agentd.svc"}},
		{name: "agentd URL with userinfo", variable: EnvAgentdURL,
			env: map[string]string{EnvAgentdURL: "https://user:pass@agentd"}}, //nolint:gosec // G101: a refused test URL, not a credential.
		{name: "agentd URL with no host", variable: EnvAgentdURL, env: map[string]string{EnvAgentdURL: "https:///v1"}},
		{name: "ttl not a duration", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "1 hour"}},
		{name: "ttl over 24 h", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "25h"}},
		{name: "ttl under a minute", variable: EnvSessionTokenTTL, env: map[string]string{EnvSessionTokenTTL: "30s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromEnv(withRegion(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.variable) {
				t.Fatalf("FromEnv() error = %v, want one naming %s", err, tt.variable)
			}
			if strings.Contains(err.Error(), seed[:16]) || strings.Contains(err.Error(), "pass") {
				t.Errorf("error %q quotes a secret", err)
			}
		})
	}
}
